package gui

import (
	"context"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/apix/apix/internal/auth"
	"github.com/apix/apix/internal/execution"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/mtls"
	"github.com/apix/apix/internal/service"
	requestservice "github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/storage"
	"github.com/apix/apix/internal/vars"
	"github.com/apix/apix/internal/websocket"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const webSocketMethod model.Method = "WS"

// pingTimeoutFloor keeps fast test/interval values from declaring a healthy
// but slightly slow peer dead before any round trip can complete.
const pingTimeoutFloor = 2 * time.Second

var errPingTimeout = errors.New("WebSocket heartbeat timeout: no frames from the server")

func isWebSocket(r model.Request) bool { return r.Method == webSocketMethod }

type websocketState struct {
	tabs map[int]*websocketTab
}

type websocketTab struct {
	requestID   string
	headers     kvTableState
	conn        *websocket.Conn
	connect     *ui.EffectState[*websocketConnection, *websocketDial]
	read        *ui.EffectState[websocketMessage, *websocketRead]
	write       *ui.EffectState[time.Time, *websocketWrite]
	ping        *ui.EffectState[struct{}, *websocketPing]
	tick        *ui.EffectState[struct{}, *websocketTick]
	dialJob     *websocketDial
	readJob     *websocketRead
	writeJob    *websocketWrite
	pingJob     *websocketPing
	tickJob     *websocketTick
	pingValue   int
	pingText    string
	connecting  bool
	reading     bool
	writing     bool
	sequence    int
	log         []websocketMessage
	pending     []websocketMessage
	message     string
	hexError    bool
	errorText   string
	hex         bool
	editor      requestJSONEditor
	split       ui.SplitterState
	section     requestSection
	response    int
	clearAfter  bool
	repeating   bool
	repeatText  string
	repeat      *ui.EffectState[struct{}, *websocketRepeat]
	repeatJob   *websocketRepeat
	repeatSeq   int
	handshake   websocket.Handshake
	events      []websocketEvent
	filter      int
	search      string
	matchCase   bool
	wholeWord   bool
	rows        ui.TableRows
	rowMessages []websocketMessage
	table       ui.TableState
	headerRows  ui.TableRows
	headerTable ui.TableState

	netlogRequest, netlogResponse ui.TableState
	detail                        string
	detailOpen                    bool
	variables                     []model.KV
	messageSeq                    int
	sentCount                     int
	recvCount                     int
	connectedAt                   time.Time
}

type websocketRepeat struct {
	conn     *websocket.Conn
	interval time.Duration
	sequence int
}

type websocketEvent struct {
	at   time.Time
	text string
}

type websocketConnection struct {
	conn   *websocket.Conn
	result execution.Result
}

type websocketDial struct {
	plan     *execution.Plan
	requests service.RequestService
	certs    []mtls.CertEntry
	jar      http.CookieJar
	adopted  atomic.Bool
	scripts  *sendJob
}

type websocketTransport struct {
	job  *websocketDial
	conn *websocket.Conn
}

func (transport *websocketTransport) Send(ctx context.Context, r model.Request, values []model.KV) (model.Response, error) {
	if !isWebSocket(r) {
		ctx = requestservice.WithPersistentCookieJar(ctx, transport.job.jar)
		ctx = requestservice.WithClientCerts(ctx, transport.job.certs)
		return transport.job.requests.Send(ctx, r, values)
	}
	u, err := url.Parse(r.URL)
	if err != nil {
		return model.Response{}, err
	}
	if err = requestservice.MergeQuery(u, r.Params, r.Auth); err != nil {
		return model.Response{}, err
	}
	headers := make(http.Header)
	for _, row := range r.Headers {
		if !row.Disabled && strings.TrimSpace(row.Key) != "" {
			headers.Add(row.Key, row.Value)
		}
	}
	if err = auth.ApplyHeaders(headers, r.Auth); err != nil {
		return model.Response{}, err
	}
	timeout := time.Duration(r.Options.TimeoutMs) * time.Millisecond
	if r.Options.TimeoutMs == model.NoTimeout {
		timeout = websocket.NoTimeout
	}
	if timeout != websocket.NoTimeout {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	opts := websocket.DialOptions{InsecureTLS: r.Options.VerifyTLS == model.ToggleOff,
		ProxyURL: r.Options.ProxyURL, NoProxy: r.Options.NoProxy, Certs: transport.job.certs, Jar: transport.job.jar}
	transport.conn, err = websocket.DialWithOptions(ctx, u.String(), headers, websocket.NoTimeout, opts)
	var rejected *websocket.HandshakeError
	if r.Auth.Type == model.AuthDigest && headers.Get("Authorization") == "" && errors.As(err, &rejected) && rejected.Handshake.StatusCode == http.StatusUnauthorized {
		for _, value := range rejected.Handshake.ResponseHeaders.Values("WWW-Authenticate") {
			challenge, ok := auth.ParseDigestChallenge(value)
			if !ok {
				continue
			}
			authorization, digestErr := auth.DigestAuthorization(r.Auth, challenge, http.MethodGet, u.RequestURI(), auth.DigestCNonce(), 1)
			if digestErr != nil {
				return model.Response{}, digestErr
			}
			headers.Set("Authorization", authorization)
			transport.conn, err = websocket.DialWithOptions(ctx, u.String(), headers, websocket.NoTimeout, opts)
			break
		}
	}
	if err != nil {
		return model.Response{}, err
	}
	handshake := transport.conn.Handshake()
	response := model.Response{StatusCode: handshake.StatusCode, Status: handshake.Status, Duration: handshake.Duration}
	for name, values := range handshake.ResponseHeaders {
		for _, value := range values {
			response.Headers = append(response.Headers, model.KV{Key: name, Value: value})
		}
	}
	return response, nil
}

type websocketRead struct {
	conn      *websocket.Conn
	sequence  int
	truncated string
}

type websocketWrite struct {
	conn    *websocket.Conn
	text    string // Original draft; only clear it after a successful, matching send.
	data    []byte // Binary payload decoded on the UI thread before starting the effect.
	binary  bool
	clear   bool
	payload string
}

type websocketPing struct {
	conn     *websocket.Conn
	interval time.Duration
}

// websocketTick names one second of the connected clock; a finished run is
// replaced by a new key, so the effect keeps waking the window once a second.
type websocketTick struct {
	conn *websocket.Conn
}

type websocketMessageKind uint8

const (
	websocketSent websocketMessageKind = iota
	websocketReceived
	websocketEventError
	websocketStatus
)

type websocketMessage struct {
	text     string
	at       time.Time
	kind     websocketMessageKind
	binary   bool
	id       int
	size     int
	interval time.Duration
	warn     bool
}

func (a *App) newWebSocket(n collectionNode) {
	r := model.NewRequest(storage.NewID())
	r.Method, r.Name = webSocketMethod, a.S.Collections.NewWebSocket
	if n.collectionID != "" {
		stored, err := a.Svc.Collections.SaveRequest(n.collectionID, n.id, r)
		if a.collectionError(err) {
			return
		}
		a.collections.closed[a.collections.nodeKey(n)] = false
		a.refreshCollections()
		a.OpenRequest(stored, n.collectionID)
	} else {
		t := a.NewTab()
		t.Request = r
	}
	a.Main, a.Section = PageWorkbench, SectionAPIs
}

func (a *App) websocketTab(t *Tab) *websocketTab {
	if a.websocket.tabs == nil {
		a.websocket.tabs = make(map[int]*websocketTab)
	}
	s := a.websocket.tabs[t.ID]
	if s == nil || s.requestID != t.Request.ID {
		if s != nil && s.conn != nil {
			s.conn.Close()
		}
		s = &websocketTab{requestID: t.Request.ID, message: t.Request.Body.Text, section: requestBody,
			hex: t.Request.Body.Mode == model.BodyBinary, repeatText: "1000", split: ui.SplitterState{Ratio: 0.52}}
		s.headers.headers, s.headers.zebra, s.headers.highlightVars = true, true, true
		s.connect = ui.NewEffectKeyed(func(ctx context.Context, job *websocketDial) (*websocketConnection, error) {
			transport := &websocketTransport{job: job}
			result := job.plan.Run(ctx, transport)
			conn := transport.conn
			if conn != nil {
				context.AfterFunc(ctx, func() {
					if !job.adopted.Load() {
						conn.Close()
					}
				})
			}
			err := result.Err
			if err == nil {
				err = result.Pre.Err
			}
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			if err != nil && conn != nil {
				conn.Close()
				conn = nil
			}
			return &websocketConnection{conn: conn, result: result}, err
		})
		s.repeat = ui.NewEffectKeyed(func(ctx context.Context, job *websocketRepeat) (struct{}, error) {
			timer := time.NewTimer(job.interval)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return struct{}{}, ctx.Err()
			case <-timer.C:
				return struct{}{}, nil
			}
		})
		s.read = ui.NewEffectKeyed(func(ctx context.Context, job *websocketRead) (websocketMessage, error) {
			stop := context.AfterFunc(ctx, func() { job.conn.Close() })
			defer stop()
			kind, data, err := job.conn.ReadMessage()
			if err != nil {
				return websocketMessage{}, err
			}
			message := websocketMessage{at: time.Now(), kind: websocketReceived, binary: kind == 2, size: len(data), text: websocketPreview(string(data), job.truncated)}
			if message.binary {
				message.text = websocketBinaryPreview(data, job.truncated)
			}
			return message, nil
		})
		s.ping = ui.NewEffectKeyed(func(ctx context.Context, job *websocketPing) (struct{}, error) {
			ticker := time.NewTicker(job.interval)
			defer ticker.Stop()
			stale := max(job.interval*3, pingTimeoutFloor)
			for {
				select {
				case <-ctx.Done():
					return struct{}{}, ctx.Err()
				case <-ticker.C:
					if time.Since(job.conn.LastRead()) > stale {
						return struct{}{}, errPingTimeout
					}
					if err := job.conn.Ping(); err != nil {
						return struct{}{}, err
					}
				}
			}
		})
		s.write = ui.NewEffectKeyed(func(_ context.Context, job *websocketWrite) (time.Time, error) {
			started := time.Now()
			if !job.binary {
				return started, job.conn.WriteText(job.payload)
			}
			return started, job.conn.WriteBinary(job.data)
		})
		s.tick = ui.NewEffectKeyed(func(ctx context.Context, _ *websocketTick) (struct{}, error) {
			timer := time.NewTimer(time.Second)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return struct{}{}, ctx.Err()
			case <-timer.C:
				return struct{}{}, nil
			}
		})
		a.websocket.tabs[t.ID] = s
	}
	return s
}

func (s *websocketTab) pingInterval() time.Duration {
	ms := min(max(s.pingValue, model.MinPingIntervalMs), model.MaxPingIntervalMs)
	if s.pingValue <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func (s *websocketTab) pingInput() (int, bool) {
	text := strings.TrimSpace(s.pingText)
	if text == "" {
		return 0, true
	}
	value, err := strconv.Atoi(text)
	return value, err == nil && (value == 0 || value >= model.MinPingIntervalMs && value <= model.MaxPingIntervalMs)
}

func (s *websocketTab) pingIntervalValid() bool {
	_, valid := s.pingInput()
	return valid
}

func (s *websocketTab) disconnect() {
	if s.conn != nil {
		s.conn.Close()
		s.conn = nil
	}
	s.connecting, s.reading, s.writing = false, false, false
	s.pingJob = nil
	s.tickJob, s.connectedAt = nil, time.Time{}
	s.repeating, s.repeatJob = false, nil
	s.flushReceived()
}

func (s *websocketTab) flushReceived() {
	for _, message := range s.pending {
		s.append(message)
	}
	s.pending = nil
}

func (s *websocketTab) appendError() {
	s.append(websocketMessage{at: time.Now(), kind: websocketEventError, text: s.errorText})
}

// appendStatus records a connection lifecycle message in the message log, so
// the session reads as one timeline next to the frames it exchanged.
func (s *websocketTab) appendStatus(text string, warn bool) {
	s.append(websocketMessage{at: time.Now(), kind: websocketStatus, text: text, warn: warn})
}

func (s *websocketTab) append(message websocketMessage) {
	s.messageSeq++
	message.id = s.messageSeq
	if len(s.log) > 0 {
		message.interval = max(0, message.at.Sub(s.log[len(s.log)-1].at))
	}
	switch message.kind {
	case websocketSent:
		s.sentCount++
	case websocketReceived:
		s.recvCount++
	}
	if len(s.log) >= 500 {
		copy(s.log, s.log[1:])
		s.log = s.log[:499]
	}
	s.log = append(s.log, message)
}

// websocketElapsed renders how long a connection has been up as HH:MM:SS.
func websocketElapsed(d time.Duration) string {
	seconds := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds%3600/60, seconds%60)
}

func websocketPreview(text, truncated string) string {
	if len(text) <= 16<<10 {
		return text
	}
	return strings.ToValidUTF8(text[:16<<10], "") + truncated
}

func websocketBinaryPreview(data []byte, truncated string) string {
	text := hex.EncodeToString(data[:min(len(data), 16<<10)])
	if len(data) > 16<<10 {
		text += truncated
	}
	return text
}

// Effects are declared for all open tabs, including ones outside the active view.
func (a *App) declareWebSockets(c ui.C) {
	for id, s := range a.websocket.tabs {
		var tab *Tab
		for _, t := range a.tabs {
			if t.ID == id && t.Request.ID == s.requestID && isWebSocket(t.Request) {
				tab = t
				break
			}
		}
		if tab == nil {
			s.disconnect()
			delete(a.websocket.tabs, id)
			continue
		}
		if doc := s.editor.native.Editor; doc != nil && doc.CommittedString() != s.editor.committed {
			s.message = doc.CommittedString()
			s.editor.synced, s.editor.committed = s.message, s.message
			s.hexError = false
			a.websocketDraftChanged(tab, s)
		}
		if s.connecting {
			ui.Effect(c.KeyInt(id), s.connect, s.dialJob)
		}
		if connected, err, ok := s.connect.Take(); ok {
			wasConnecting := s.connecting
			s.connecting = false
			if wasConnecting && connected != nil {
				a.applyScripts(tab, connected.result)
				a.applyScriptVarWriteBack(s.dialJob.scripts, connected.result)
				s.variables = nil
				for _, value := range connected.result.Variables {
					if !slices.Contains(s.dialJob.plan.Variables(), value) {
						s.variables = append(s.variables, value)
					}
				}
			}
			if err != nil {
				if wasConnecting {
					s.errorText = a.websocketErrorText(err)
					if connected != nil && connected.result.Pre.Err != nil {
						s.errorText = a.S.Scripts.PreScriptError
					} else if connected != nil && connected.result.Stage == execution.StageValidation {
						s.errorText = a.S.Request.AuthInvalid
					}
					var rejected *websocket.HandshakeError
					if errors.As(err, &rejected) {
						s.handshake = rejected.Handshake
					}
					s.appendError()
					s.event(a.S.WebSocket.Error)
				}
			} else if wasConnecting && s.conn == nil && connected != nil && connected.conn != nil {
				s.dialJob.adopted.Store(true)
				s.conn, s.errorText = connected.conn, ""
				s.handshake = s.conn.Handshake()
				s.connectedAt = time.Now()
				s.event(a.S.WebSocket.Connected + " · " + s.handshake.Status)
				s.appendStatus(a.S.WebSocket.StatusConnected, false)
			} else if connected != nil && connected.conn != nil {
				connected.conn.Close()
			}
		}
		if s.repeating && s.conn != nil {
			interval, valid := s.repeatInterval()
			if !valid || strings.TrimSpace(s.message) == "" {
				s.repeating, s.repeatJob = false, nil
			} else {
				if s.repeatJob == nil {
					s.repeatSeq++
					s.repeatJob = &websocketRepeat{conn: s.conn, interval: interval, sequence: s.repeatSeq}
				}
				ui.Effect(c.KeyInt(id), s.repeat, s.repeatJob)
				if _, err, ok := s.repeat.Take(); ok {
					if err == nil && s.repeatJob.conn == s.conn && !s.writing {
						a.websocketSend(s)
						if s.hexError {
							s.repeating = false
						}
					}
					s.repeatJob = nil
				}
			}
		} else {
			s.repeatJob = nil
		}
		if s.writing {
			ui.Effect(c.KeyInt(id), s.write, s.writeJob)
			if sentAt, err, ok := s.write.Take(); ok {
				s.writing = false
				if err != nil {
					s.errorText = a.websocketErrorText(err)
					s.disconnect()
					s.appendError()
					s.event(a.S.WebSocket.Error)
				} else {
					job := s.writeJob
					text, size := websocketPreview(job.payload, a.S.WebSocket.Truncated), len(job.payload)
					if job.binary {
						text, size = websocketBinaryPreview(job.data, a.S.WebSocket.Truncated), len(job.data)
					}
					s.append(websocketMessage{text: text, at: sentAt, binary: job.binary, size: size})
					if job.clear && s.message == job.text && s.hex == job.binary {
						s.message = ""
						a.websocketDraftChanged(tab, s)
					}
				}
				s.flushReceived()
			}
		}
		if interval := s.pingInterval(); s.conn == nil || interval == 0 {
			// Omitting the effect cancels heartbeats without closing the connection.
			s.pingJob = nil
		} else if s.pingJob == nil || s.pingJob.conn != s.conn || s.pingJob.interval != interval {
			s.pingJob = &websocketPing{conn: s.conn, interval: interval}
		}
		if s.pingJob != nil && s.pingJob.conn == s.conn {
			ui.Effect(c.KeyInt(id), s.ping, s.pingJob)
			if _, err, ok := s.ping.Take(); ok {
				if err != nil && s.conn == s.pingJob.conn {
					s.errorText = a.websocketErrorText(err)
					if errors.Is(err, errPingTimeout) {
						s.errorText = a.S.WebSocket.PingTimeout
					}
					s.disconnect()
					s.appendError()
					s.event(a.S.WebSocket.Error)
				}
			}
		}
		if s.conn != nil && !s.reading {
			s.sequence++
			s.readJob = &websocketRead{conn: s.conn, sequence: s.sequence, truncated: a.S.WebSocket.Truncated}
			s.reading = true
		}
		if s.reading {
			ui.Effect(c.KeyInt(id), s.read, s.readJob)
			if message, err, ok := s.read.Take(); ok {
				s.reading = false
				if err != nil {
					if !errors.Is(err, io.EOF) {
						s.errorText = a.websocketErrorText(err)
						s.disconnect()
						s.appendError()
						s.event(a.S.WebSocket.Error)
					} else {
						s.event(a.S.WebSocket.RemoteClosed)
						s.appendStatus(a.S.WebSocket.RemoteClosed, true)
						s.disconnect()
					}
				} else if s.writing {
					s.pending = append(s.pending, message)
				} else {
					s.append(message)
				}
			}
		}
		// The connected clock repaints only the tab the user is looking at.
		if s.conn != nil && tab == a.Active() {
			if _, _, ok := s.tick.Take(); ok {
				s.tickJob = nil
			}
			if s.tickJob == nil || s.tickJob.conn != s.conn {
				s.tickJob = &websocketTick{conn: s.conn}
			}
			ui.Effect(c.KeyInt(id), s.tick, s.tickJob)
		} else {
			s.tickJob = nil
		}
	}
}

// websocketErrorText turns the transport's English errors into a localized
// hint; an error it does not recognize keeps its original text.
func (a *App) websocketErrorText(err error) string {
	labels := a.S.WebSocket
	var rejected *websocket.HandshakeError
	if errors.As(err, &rejected) {
		code := rejected.Handshake.StatusCode
		if code == http.StatusSwitchingProtocols {
			return labels.HandshakeInvalid
		}
		return fmt.Sprintf(labels.HandshakeRejected, code, i18n.HTTPStatusDescription(a.S.Lang, code))
	}
	var timeout net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return labels.ErrCanceled
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return labels.ErrTimeout
	}
	lower := strings.ToLower(err.Error())
	var dnsErr *net.DNSError
	var tlsCert x509.UnknownAuthorityError
	var urlErr *url.Error
	switch {
	case strings.HasPrefix(lower, "proxy "), strings.HasPrefix(lower, "dial proxy "), strings.HasPrefix(lower, "socks5 "),
		strings.HasPrefix(lower, "invalid proxy "), strings.HasPrefix(lower, "invalid socks5 "), strings.HasPrefix(lower, "unsupported proxy "):
		return labels.ErrProxy
	case errors.As(err, &dnsErr), strings.Contains(lower, "no such host"):
		return labels.ErrDNS
	case errors.As(err, &tlsCert), strings.Contains(lower, "tls:"), strings.Contains(lower, "x509:"):
		return labels.ErrTLS
	case strings.Contains(lower, "connection refused"):
		return labels.ErrRefused
	case strings.Contains(lower, "connection reset"), strings.Contains(lower, "unexpected eof"), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return labels.ErrReset
	case strings.Contains(lower, "network is unreachable"), strings.Contains(lower, "no route to host"):
		return labels.ErrNetwork
	case lower == "invalid websocket url", errors.As(err, &urlErr) && urlErr.Op == "parse":
		return labels.ErrURL
	case strings.Contains(lower, "reserved websocket header"):
		return labels.ErrReservedHeader
	}
	return labels.ErrGeneric + err.Error()
}

func (a *App) websocketConnect(t *Tab, s *websocketTab) {
	if !s.pingIntervalValid() || s.conn != nil || s.connecting {
		return
	}
	p1 := a.ensureP1()
	col, _ := a.Svc.Collections.Get(t.CollectionID)
	plan, err := execution.New(execution.Input{Request: t.Request, Collection: col, Variables: a.VarsFor(t),
		Globals: p1.globals.Enabled(), CookieJar: p1.cookies, ModuleDir: a.p1ModuleDir(), Settings: a.Svc.Settings.Get()})
	if err != nil {
		s.errorText = a.S.Request.AuthMissingContext
		s.appendError()
		return
	}
	options := plan.Request().Options
	var jar http.CookieJar
	if options.CookieJar == model.ToggleOn {
		jar = p1.cookies
	}
	env, _ := a.activeEnvironment(col)
	var localOwner string
	if _, local := col.EnvironmentScope.FindLocal(env.ID); local {
		localOwner = col.ID
	}
	s.dialJob = &websocketDial{plan: plan, requests: a.Svc.Requests, certs: p1.certs.List(), jar: jar,
		scripts: &sendJob{writeBack: a.Svc.Settings.Get().PersistScriptVars, environmentID: env.ID, localEnvOwner: localOwner}}
	s.variables = nil
	s.pingValue = options.PingIntervalMs
	s.handshake = websocket.Handshake{}
	a.resetScripts(t)
	t.Tests = nil
	s.event(a.S.WebSocket.Connecting)
	s.errorText, s.connecting = "", true
}

func (a *App) websocketPane(c ui.C, t *Tab) {
	s, labels, theme := a.websocketTab(t), a.S.WebSocket, c.Theme()
	request := a.requestTab(t)
	if t.Request.Options.PingIntervalMs != s.pingValue {
		s.pingValue = t.Request.Options.PingIntervalMs
		s.pingText = ""
		if s.pingValue != 0 {
			s.pingText = strconv.Itoa(s.pingValue)
		}
	}
	ui.Column(c).Fill().MinHeight(0).Background(theme.Card).Children(func() {
		ui.Column(c).FillWidth().Height(s.split.Pos).MinHeight(0).Clip().Pad(Space3).Gap(Space1).Children(func() {
			ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				field := ui.TextField(c, &t.Request.URL, labels.URL, labels.URLHint).Grow(1).MinWidth(0).Height(theme.Metrics.ControlHeight + Space1)
				if field.Changed() {
					requestParamsFromURL(&t.Request)
					t.Dirty = true
				}
				if field.Submitted() {
					a.websocketConnect(t, s)
				}
				if s.conn != nil || s.connecting {
					caption := labels.Disconnect
					if s.connecting {
						caption = a.S.Common.Cancel
					}
					stop := ui.Button(c, caption).Icon(icons.X).Height(theme.Metrics.ControlHeight + Space1)
					if !s.connecting {
						stop.Destructive()
					}
					if stop.Clicked() {
						status, event := labels.StatusDisconnected, labels.Disconnected
						if s.connecting {
							status, event = labels.StatusCanceled, labels.StatusCanceled
						}
						s.event(event)
						s.appendStatus(status, true)
						s.disconnect()
					}
				} else if ui.Button(c, labels.Connect).Icon(icons.Activity).Height(theme.Metrics.ControlHeight + Space1).
					Disabled(!s.pingIntervalValid() || strings.TrimSpace(t.Request.URL) == "").Clicked() {
					a.websocketConnect(t, s)
				}
				if ui.Button(c, labels.Save).Icon(icons.Save).Outline().Height(theme.Metrics.ControlHeight + Space1).Disabled(!s.pingIntervalValid()).Clicked() {
					c.After(func() { a.RequestSave(t) })
				}
			})
			request.section = s.section
			ui.Scroll(c).FillWidth().Height(theme.Metrics.ControlHeight + Space1).Shrink(0).Sideways().Children(func() {
				a.requestSectionTabList(c, t, request)
			})
			s.section = request.section
			if s.section == requestBody {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(Space1).Children(func() {
					ui.Text(c, labels.Message).Muted().FontSize(theme.Metrics.FontSizeS)
					ui.Spacer(c)
					a.editorEnhanceButtons(c, &request.editorEnhance)
				})
				ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
					if s.editor.declare(c, a, t, &s.message, labels.Message, a.palette) {
						s.hexError = false
						a.websocketDraftChanged(t, s)
					}
					a.editorEnhanceFindPanel(c, &request.editorEnhance, &s.message, func() { a.websocketDraftChanged(t, s) }, true)
				})
				a.websocketSendBar(c, t, s)
			} else if s.section == requestScripts {
				ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
					ui.Text(c, labels.ScriptsHelp).Muted().FontSize(theme.Metrics.FontSizeS)
					a.scriptsSection(c, t)
				})
			} else {
				ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).AlwaysScrollbars().Children(func() {
					ui.Column(c).FillWidth().Gap(Space2).Children(func() {
						switch s.section {
						case requestParams:
							if a.kvTable(c, &request.params, &t.Request.Params) {
								t.Dirty = true
								requestURLFromParams(&t.Request)
								c.After(func() {
									t.Dirty = true
									requestURLFromParams(&t.Request)
								})
							}
						case requestHeaders:
							if a.kvTable(c, &s.headers, &t.Request.Headers) {
								t.Dirty = true
							}
						case requestAuth:
							a.requestAuthSection(c, t)
						case requestSettings:
							a.websocketSettings(c, t, s, request)
						case requestNotes:
							a.requestNotesSection(c, t)
						}
					})
				})
			}
		})
		ui.Splitter(c, &s.split).Mins(230, 170).Label(a.S.Shell.SplitLabel).Tooltip(a.S.Shell.SplitLabel)
		ui.Column(c).FillWidth().Basis(0).Grow(1).MinHeight(0).Clip().Children(func() { a.websocketResponse(c, t, s) })
	})
	if s.detailOpen {
		ui.ModalWith(c, &s.detailOpen, labels.MessageDetail, ui.ModalSpec{Width: 640}, func() {
			ui.Scroll(c).FillWidth().MaxHeight(Space6 * 16).Children(func() { ui.Wrap(c, s.detail).Mono() })
		}, func() {
			if ui.Button(c, labels.Copy).Icon(icons.Copy).Outline().Clicked() {
				a.responseCopy(c, s.detail)
			}
			if ui.Button(c, labels.Close).Clicked() {
				s.detailOpen = false
			}
		})
	}
	if ui.Shortcut(c, ui.Primary, "enter") {
		if s.conn == nil {
			a.websocketConnect(t, s)
		} else {
			a.websocketSend(s)
		}
	}
	if ui.Shortcut(c, ui.Primary, "s") && s.pingIntervalValid() {
		c.After(func() { a.RequestSave(t) })
	}
}

func (a *App) websocketDraftChanged(t *Tab, s *websocketTab) {
	t.Request.Body.Text, t.Dirty = s.message, true
	t.Request.Body.Mode = model.BodyRaw
	if s.hex {
		t.Request.Body.Mode = model.BodyBinary
	}
}

func (s *websocketTab) event(message string) {
	if len(s.events) >= 200 {
		copy(s.events, s.events[1:])
		s.events = s.events[:199]
	}
	s.events = append(s.events, websocketEvent{at: time.Now(), text: message})
}

func (s *websocketTab) repeatInterval() (time.Duration, bool) {
	ms, err := strconv.Atoi(strings.TrimSpace(s.repeatText))
	return time.Duration(ms) * time.Millisecond, err == nil && ms >= 100 && ms <= 600000
}

func (a *App) websocketSendBar(c ui.C, t *Tab, s *websocketTab) {
	labels, theme := a.S.WebSocket, c.Theme()
	ui.Row(c).FillWidth().Shrink(0).Gap(Space2).Items(ui.Center).Children(func() {
		ui.Checkbox(c, &s.clearAfter, labels.ClearAfterSend).Disabled(s.repeating)
		if ui.Checkbox(c, &s.hex, labels.Hex).Tooltip(labels.HexHint).Disabled(s.repeating).Changed() {
			s.hexError = false
			a.websocketDraftChanged(t, s)
		}
		ui.Spacer(c)
		ui.Text(c, labels.SendInterval).Muted().FontSize(theme.Metrics.FontSizeS)
		ui.TextField(c, &s.repeatText, labels.SendInterval, "1000").Width(Space6 * 3).Shrink(0).Disabled(s.repeating)
		_, valid := s.repeatInterval()
		timerLabel := labels.StartRepeat
		if s.repeating {
			timerLabel = labels.StopRepeat
		}
		timer := ui.Button(c, timerLabel).Icon(icons.Clock).Ghost().IconOnly().Tooltip(timerLabel).
			Disabled(!s.repeating && (s.conn == nil || !valid || strings.TrimSpace(s.message) == ""))
		if s.repeating {
			timer.Background(a.palette.RailActive).Color(theme.Primary)
		}
		if timer.Clicked() {
			s.repeating, s.repeatJob = !s.repeating, nil
		}
		if ui.Button(c, labels.Send).Icon(icons.Send).Small().Disabled(s.conn == nil || s.writing || strings.TrimSpace(s.message) == "").Clicked() {
			a.websocketSend(s)
		}
	})
	if _, valid := s.repeatInterval(); !valid {
		ui.Text(c, labels.SendIntervalError).Color(theme.Danger).FontSize(theme.Metrics.FontSizeS)
	}
	if s.hexError {
		ui.Wrap(c, labels.HexError).Color(theme.Danger).FontSize(theme.Metrics.FontSizeS)
	}
}

func (a *App) websocketSettings(c ui.C, t *Tab, s *websocketTab, request *requestTabState) {
	labels := a.S.WebSocket
	ui.Column(c).FillWidth().MaxWidth(Space6 * 25).Gap(Space3).Children(func() {
		ui.Text(c, a.S.Request.ConnectionGroup).Bold()
		inherited := (model.RequestOptions{}).Resolve(a.Svc.Settings.Get())
		a.requestNumberField(c, t, a.S.Request.Timeout, strconv.Itoa(inherited.TimeoutMs), &request.timeout, &t.Request.Options.TimeoutMs, 9223372036854, true)
		a.requestSettingToggle(c, t, a.S.Request.VerifyTLS, &t.Request.Options.VerifyTLS)
		ui.Divider(c)
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ui.Text(c, a.S.Request.PingInterval).Grow(1)
			if ui.TextField(c, &s.pingText, a.S.Request.PingInterval, "0").Width(Space6 * 4).Shrink(0).Changed() {
				if value, valid := s.pingInput(); valid {
					t.Request.Options.PingIntervalMs, s.pingValue, t.Dirty = value, value, true
				}
			}
		})
		if !s.pingIntervalValid() {
			ui.Wrap(c, labels.PingNotApplied).Color(c.Theme().Danger).FontSize(c.Theme().Metrics.FontSizeS)
			ui.Textf(c, labels.PingApplied, s.pingInterval().Milliseconds()).Muted().FontSize(c.Theme().Metrics.FontSizeS)
		}
		ui.Wrap(c, a.S.Request.PingIntervalHelp).FillWidth().Muted().FontSize(c.Theme().Metrics.FontSizeS)
		ui.Divider(c)
		a.requestSettingToggle(c, t, a.S.P1.CookiesPersistent, &t.Request.Options.CookieJar)
		a.cookieManagerButton(c)
		a.requestProxyControls(c, t)
	})
}

func (a *App) websocketResponse(c ui.C, t *Tab, s *websocketTab) {
	labels, theme := a.S.WebSocket, c.Theme()
	ui.Row(c).FillWidth().Shrink(0).Height(TabBarHeight).PadX(Space3).Gap(Space1).Items(ui.Center).Children(func() {
		ui.Scroll(c).Grow(1).MinWidth(0).FillHeight().Sideways().Children(func() {
			ui.Row(c).FillHeight().Gap(Space1).Items(ui.Center).Children(func() {
				for i, caption := range []string{labels.Messages, a.S.Response.Headers, a.S.Response.Netlog.Title, a.S.Response.Tests} {
					button := ui.TabBase(c.KeyInt(i), &s.response, i, caption).Height(TabBarHeight).PadX(Space2).
						Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
					button.Children(func() {
						color := theme.MutedForeground
						if s.response == i {
							color = theme.Primary
							ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Height(2).Background(theme.Primary)
						}
						ui.Text(c, caption).Color(color)
					})
				}
			})
		})
		status, color := labels.Disconnected, theme.MutedForeground
		if s.connecting {
			status, color = labels.Connecting, a.palette.Warning
		} else if s.conn != nil {
			status, color = labels.Connected, theme.Success
		} else if s.errorText != "" {
			status, color = labels.ConnectFailed, a.palette.Warning
		}
		statusDot(c, color)
		ui.Text(c, status).Color(color).FontSize(theme.Metrics.FontSizeS)
		if s.conn != nil {
			ui.Text(c, websocketElapsed(time.Since(s.connectedAt))).Muted().Mono().FontSize(theme.Metrics.FontSizeS)
		}
		if s.handshake.StatusCode > 0 {
			ui.Text(c, strconv.Itoa(s.handshake.StatusCode)+" · "+strconv.FormatInt(s.handshake.Duration.Milliseconds(), 10)+" ms").Muted().FontSize(theme.Metrics.FontSizeS)
		}
	})
	ui.Column(c).FillWidth().Basis(0).Grow(1).MinHeight(0).Pad(Space3).Gap(Space2).Children(func() {
		switch s.response {
		case 0:
			a.websocketMessages(c, s)
		case 1:
			s.headerRows = websocketHeaderRows(s.handshake.ResponseHeaders, false)
			table := ui.Table(c, &s.headerTable, ui.TableSpec{Rows: ui.ID(c.Part("ws-headers")).Scope(),
				Headers: []string{a.S.Response.HeaderName, a.S.Response.HeaderValue}, Columns: []components.TableColumn{{Width: Space6 * 10}, {}},
				Source: &s.headerRows, RowHeight: theme.Metrics.ControlHeight, FontSize: theme.Metrics.FontSizeS, CellPadding: Space2}).
				FillWidth().Basis(0).Grow(1).MinHeight(0).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Clip()
			if row, ok := table.RowClicked(); ok {
				s.headerTable.Select(row)
			}
			a.responseTableCopyMenu(c, table, &s.headerTable, s.headerRows)
			if len(s.headerRows) == 0 {
				ui.Text(c, labels.NoHandshake).Muted()
			}
		case 2:
			a.websocketNetworkLog(c, s)
		case 3:
			a.testsSection(c, t)
		}
	})
}

func (s *websocketTab) prepareMessages() {
	selectedID := -1
	if row := s.table.Selected(); row >= 0 && row < len(s.rowMessages) {
		selectedID = s.rowMessages[row].id
	}
	s.rows, s.rowMessages = s.rows[:0], s.rowMessages[:0]
	for _, message := range s.log {
		if s.filter == 1 && message.kind != websocketSent || s.filter == 2 && message.kind != websocketReceived ||
			s.filter == 3 && !message.binary {
			continue
		}
		if query := strings.TrimSpace(s.search); query != "" && len(editorMatchBytes(message.text, query, s.matchCase, s.wholeWord)) == 0 {
			continue
		}
		interval := "—"
		size := ""
		if message.kind == websocketSent || message.kind == websocketReceived {
			size = strconv.Itoa(message.size) + " B"
		}
		if message.interval > 0 {
			interval = "+" + strconv.FormatInt(message.interval.Milliseconds(), 10) + " ms"
		}
		preview := strings.ReplaceAll(strings.ReplaceAll(message.text, "\r", ""), "\n", " ")
		if len(preview) > 240 {
			preview = strings.ToValidUTF8(preview[:240], "") + "…"
		}
		s.rows = append(s.rows, []string{"", message.at.Format("15:04:05.000"), interval, size, preview})
		s.rowMessages = append(s.rowMessages, message)
	}
	s.table.Select(slices.IndexFunc(s.rowMessages, func(message websocketMessage) bool { return message.id == selectedID }))
}

func followMessageTable(table *ui.TableState, rows int, rowHeight float32) {
	scroll := &table.Scroll
	// Viva tables clamp an explicit offset after layout but do not honor ScrollToEnd.
	if content := float32(rows) * rowHeight; scroll.AtEnd() && !scroll.Dragging() && content > scroll.Content {
		scroll.ScrollTo(content)
	}
}

func (a *App) websocketMessages(c ui.C, s *websocketTab) {
	labels, theme := a.S.WebSocket, c.Theme()
	ui.Row(c).FillWidth().Shrink(0).Gap(Space2).Items(ui.Center).Children(func() {
		filters := []int{0, 1, 2, 3}
		names := []string{labels.All, labels.Sent, labels.Received, labels.BinaryFilter}
		if ui.Select(c, &s.filter, filters, func(i int) string { return names[i] }).Label(labels.Filter).Width(Space6 * 4).Changed() {
			s.table.Select(-1)
		}
		if ui.TextField(c, &s.search, labels.Search, labels.Search).Grow(1).MinWidth(Space6 * 4).Changed() {
			s.table.Select(-1)
		}
		a.editorFindToggle(c, "Cc", a.S.P3.EditorCase, s.matchCase, func() {
			s.matchCase = !s.matchCase
			s.table.Select(-1)
		})
		a.editorFindToggle(c, "W", a.S.P3.EditorWord, s.wholeWord, func() {
			s.wholeWord = !s.wholeWord
			s.table.Select(-1)
		})
		if ui.Button(c, labels.Clear).Icon(icons.Trash2).Ghost().IconOnly().Tooltip(labels.Clear).Disabled(len(s.log) == 0 && len(s.pending) == 0).Clicked() {
			s.log, s.pending = nil, nil
			s.sentCount, s.recvCount = 0, 0
			s.table.Select(-1)
		}
	})
	s.prepareMessages()
	followMessageTable(&s.table, len(s.rows), theme.Metrics.ControlHeight)
	table := ui.Table(c, &s.table, ui.TableSpec{Rows: ui.ID(c.Part("ws-messages")).Scope(), Headers: []string{labels.Type, labels.Time, labels.Interval, labels.Size, labels.Content},
		Columns: []components.TableColumn{{Width: Space6 * 3}, {Width: Space6 * 5}, {Width: Space6 * 4}, {Width: Space6 * 3}, {}},
		Source:  &s.rows, RowHeight: theme.Metrics.ControlHeight, FontSize: theme.Metrics.FontSizeS, CellPadding: Space2,
		Scrollbar: ui.ID(c.Part("ws-message-scroll")), ScrollbarLabel: labels.Messages,
		HorizontalScrollbar: ui.ID(c.Part("ws-message-columns")), HorizontalScrollbarLabel: labels.Content}).
		FillWidth().Basis(0).Grow(1).MinHeight(0).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Clip()
	if row, ok := table.RowClicked(); ok && row >= 0 && row < len(s.rowMessages) {
		s.table.Select(row)
		s.detail, s.detailOpen = s.rowMessages[row].text, true
	}
	table = table.Hit(ui.ID(c.Part("ws-message-menu")), labels.MessageDetail).DrawOver(func(d *ui.DrawContext) {
		body := d.Rect
		body.Y += theme.Metrics.ControlHeight
		body.Height -= theme.Metrics.ControlHeight
		d.Canvas.Clip(body)
		defer d.Canvas.Unclip()
		for row, message := range s.rowMessages {
			rect, ok := s.table.CellRect(row, 0)
			if !ok {
				continue
			}
			icon, color := icons.Upload, theme.Primary
			switch message.kind {
			case websocketReceived:
				icon, color = icons.Download, theme.Success
			case websocketEventError:
				icon, color = icons.TriangleAlert, a.palette.Warning
			case websocketStatus:
				icon, color = icons.CircleCheck, theme.Success
				if message.warn {
					icon, color = icons.TriangleAlert, a.palette.Warning
				}
			}
			size := float32(compactIconSize)
			bounds := gfx.Rect{X: rect.X + (rect.Width-size)/2, Y: rect.Y + (rect.Height-size)/2, Width: size, Height: size}
			if message.binary {
				bounds.X -= (size + Space1) / 2
			}
			d.Canvas.DrawIcon(icon, bounds, d.Fade(color))
			if message.binary {
				bounds.X += size + Space1
				d.Canvas.DrawIcon(icons.Binary, bounds, d.Fade(theme.MutedForeground))
			}
		}
	})
	ui.ContextMenu(c, table, func(menu *ui.MenuItems) {
		row := s.table.Selected()
		valid := row >= 0 && row < len(s.rowMessages)
		if menu.Item(labels.Copy).Disabled(!valid).Clicked() {
			a.responseCopy(c, s.rowMessages[row].text)
		}
		if menu.Item(labels.MessageDetail).Disabled(!valid).Clicked() {
			s.detail, s.detailOpen = s.rowMessages[row].text, true
		}
	})
	ui.Row(c).FillWidth().Shrink(0).Gap(Space2).Items(ui.Center).Children(func() {
		if s.connecting {
			ui.Spinner(c).Size(compactIconSize, compactIconSize)
			ui.Text(c, labels.ConnectingHint).Muted().FontSize(theme.Metrics.FontSizeS)
		} else if len(s.rows) == 0 {
			empty := labels.Empty
			if len(s.log) > 0 {
				empty = labels.NoMatches
			}
			ui.Text(c, empty).Muted().FontSize(theme.Metrics.FontSizeS)
		}
		ui.Spacer(c)
		ui.Textf(c, labels.MessageCount, len(s.rows), len(s.log), s.sentCount, s.recvCount).Muted().FontSize(theme.Metrics.FontSizeS)
	})
}

func websocketHeaderRows(headers http.Header, redact bool) ui.TableRows {
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	slices.Sort(names)
	var rows ui.TableRows
	for _, name := range names {
		for _, value := range headers[name] {
			lower := strings.ToLower(name)
			if redact && (strings.Contains(lower, "authorization") || strings.Contains(lower, "cookie") || strings.Contains(lower, "token") || strings.Contains(lower, "key")) {
				value = "***"
			}
			rows = append(rows, []string{name, value})
		}
	}
	return rows
}

func (a *App) websocketNetworkLog(c ui.C, s *websocketTab) {
	theme := c.Theme()
	ui.Scroll(c).FillWidth().Basis(0).Grow(1).MinHeight(0).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			ui.Column(c).FillWidth().Gap(Space1).Children(func() {
				for i, event := range s.events {
					ui.Row(c.KeyInt(i)).FillWidth().Gap(Space3).Items(ui.Center).Children(func() {
						ui.Text(c, event.at.Format("15:04:05.000")).Mono().Muted().FontSize(theme.Metrics.FontSizeS).Shrink(0)
						ui.Wrap(c, event.text).Grow(1).MinWidth(0).FontSize(theme.Metrics.FontSizeS)
					})
				}
			})
			if s.handshake.StatusCode > 0 {
				ui.Text(c, a.S.WebSocket.HandshakeRequest).Bold().FontSize(theme.Metrics.FontSizeS)
				a.netlogHeaderTable(c, &s.netlogRequest, websocketHeaderRows(s.handshake.RequestHeaders, true), "ws-netlog-request")
				ui.Text(c, a.S.WebSocket.HandshakeResponse).Bold().FontSize(theme.Metrics.FontSizeS)
				a.netlogHeaderTable(c, &s.netlogResponse, websocketHeaderRows(s.handshake.ResponseHeaders, true), "ws-netlog-response")
			} else if len(s.events) == 0 {
				ui.Text(c, a.S.WebSocket.NoHandshake).Muted()
			}
		})
	})
}

func (a *App) websocketSend(s *websocketTab) {
	if s.conn == nil || s.writing || strings.TrimSpace(s.message) == "" {
		return
	}
	payload := s.message
	for _, tab := range a.tabs {
		if tab.Request.ID == s.requestID {
			payload = vars.Expand(payload, append(a.VarsFor(tab), s.variables...))
			break
		}
	}
	if strings.TrimSpace(payload) == "" {
		s.repeating = false
		return
	}
	var data []byte
	if s.hex {
		var err error
		data, err = hex.DecodeString(strings.Join(strings.Fields(payload), ""))
		if err != nil {
			s.hexError = true
			return
		}
	}
	s.hexError = false
	s.writeJob = &websocketWrite{conn: s.conn, text: s.message, payload: payload, data: data, binary: s.hex, clear: s.clearAfter && !s.repeating}
	s.writing = true
}
