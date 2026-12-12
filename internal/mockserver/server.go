package mockserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
)

const maxRequestBodyBytes = 4 << 20 // 4 MiB

type runningServer struct {
	cfg    ServerConfig
	addr   string
	srv    *http.Server
	state  *sessionStore
	logs   *logRing
	cancel context.CancelFunc
}

type logRing struct {
	mu      sync.RWMutex
	entries []CallLogEntry
	limit   int
}

func newLogRing(limit int) *logRing {
	if limit <= 0 {
		limit = DefaultLogLimit
	}
	return &logRing{limit: limit}
}

func (l *logRing) add(e CallLogEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, e)
	if len(l.entries) > l.limit {
		l.entries = l.entries[len(l.entries)-l.limit:]
	}
}

func (l *logRing) list() []CallLogEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]CallLogEntry, len(l.entries))
	// Newest first.
	for i := range l.entries {
		out[i] = l.entries[len(l.entries)-1-i]
	}
	return out
}

func (l *logRing) clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
}

// Manager starts, stops, and inspects live Mock Servers.
type Manager struct {
	mu      sync.RWMutex
	running map[string]*runningServer
	logs    map[string]*logRing
	wake    chan struct{}
}

// NewManager creates an empty Mock Server manager.
func NewManager() *Manager {
	return &Manager{
		running: make(map[string]*runningServer),
		logs:    make(map[string]*logRing),
		wake:    make(chan struct{}, 1),
	}
}

// Start binds and serves cfg (plus fallback routes from linked collections).
// Returns the bound host:port address.
func (m *Manager) Start(cfg ServerConfig, collections []model.Collection) (string, error) {
	m.mu.Lock()
	if _, exists := m.running[cfg.ID]; exists {
		m.mu.Unlock()
		return "", ErrAlreadyRun
	}
	ring := m.logs[cfg.ID]
	if ring == nil {
		ring = newLogRing(DefaultLogLimit)
		m.logs[cfg.ID] = ring
	}
	m.mu.Unlock()

	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	listenAddr := net.JoinHostPort(host, strconv.Itoa(cfg.Port))
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return "", fmt.Errorf("listen %s: %w", listenAddr, err)
	}

	allRoutes := MergeCollectionRoutes(cfg.Routes, routesFromCollections(collections, cfg.CollectionIDs))

	state := newSessionStore()
	handler := &mockHandler{
		cfg:    cfg.Clone(),
		routes: allRoutes,
		state:  state,
		logs:   ring,
		notify: m.ping,
	}

	ctx, cancel := context.WithCancel(context.Background())
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	rs := &runningServer{
		cfg:    cfg.Clone(),
		addr:   ln.Addr().String(),
		srv:    srv,
		state:  state,
		logs:   ring,
		cancel: cancel,
	}

	m.mu.Lock()
	m.running[cfg.ID] = rs
	m.mu.Unlock()

	go func() {
		_ = srv.Serve(ln)
	}()

	return rs.addr, nil
}

// Stop shuts down a running Mock Server.
func (m *Manager) Stop(serverID string) error {
	m.mu.Lock()
	rs, ok := m.running[serverID]
	if !ok {
		m.mu.Unlock()
		return ErrNotRunning
	}
	delete(m.running, serverID)
	m.mu.Unlock()

	rs.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return rs.srv.Shutdown(ctx)
}

// StopAll shuts down all running Mock Servers.
func (m *Manager) StopAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.running))
	for id := range m.running {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		_ = m.Stop(id)
	}
}

// Running reports whether serverID is active and returns its bound address.
func (m *Manager) Running(serverID string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rs, ok := m.running[serverID]
	if !ok {
		return "", false
	}
	return rs.addr, true
}

// Logs returns the bounded call log entries (newest first) for serverID.
func (m *Manager) Logs(serverID string) []CallLogEntry {
	m.mu.RLock()
	ring := m.logs[serverID]
	m.mu.RUnlock()
	if ring == nil {
		return nil
	}
	return ring.list()
}

// ClearLogs clears the recorded call logs for serverID.
func (m *Manager) ClearLogs(serverID string) {
	m.mu.RLock()
	ring := m.logs[serverID]
	m.mu.RUnlock()
	if ring != nil {
		ring.clear()
	}
}

// State returns the script session values for a running server.
func (m *Manager) State(serverID string) []StateEntry {
	m.mu.RLock()
	rs := m.running[serverID]
	m.mu.RUnlock()
	if rs == nil || rs.state == nil {
		return nil
	}
	return rs.state.list()
}

// Wake receives one signal when a call log is recorded.
func (m *Manager) Wake() <-chan struct{} {
	if m == nil || m.wake == nil {
		return nil
	}
	return m.wake
}

func (m *Manager) ping() {
	if m == nil || m.wake == nil {
		return
	}
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

type mockHandler struct {
	cfg    ServerConfig
	routes []Route
	state  *sessionStore
	logs   *logRing
	notify func()
}

func (h *mockHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sessionID := strings.TrimSpace(r.Header.Get(HeaderSessionID))

	if h.cfg.CORSEnabled {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			h.recordLog(r, http.StatusNoContent, start, "CORS preflight", true, sessionID, "")
			return
		}
	}

	if h.cfg.APIKey != "" {
		if r.Header.Get(HeaderAPIKey) != h.cfg.APIKey {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized","message":"invalid or missing x-api-key"}`))
			h.recordLog(r, http.StatusUnauthorized, start, "", false, sessionID, ErrUnauthorized.Error())
			return
		}
	}

	bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes))

	matched, ok := matchRoutes(h.routes, r, bodyBytes)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		payload, _ := json.Marshal(map[string]any{
			"error":  "mock_route_not_found",
			"method": r.Method,
			"path":   r.URL.Path,
		})
		_, _ = w.Write(payload)
		h.recordLog(r, http.StatusNotFound, start, "", false, sessionID, "no matching route")
		return
	}

	ex := selectExample(matched.route.Examples, r.Header)
	resp := mockScriptResponse{
		StatusCode: ex.StatusCode,
		Headers:    make(http.Header),
		Body:       ex.Body,
		DelayMs:    ex.DelayMs,
	}
	for _, kv := range ex.Headers {
		if !kv.Disabled && strings.TrimSpace(kv.Key) != "" {
			resp.Headers.Add(kv.Key, kv.Value)
		}
	}

	scriptIn := mockScriptInput{
		Method:     r.Method,
		Path:       r.URL.Path,
		Body:       string(bodyBytes),
		Headers:    r.Header.Clone(),
		Query:      r.URL.Query(),
		PathParams: matched.pathParams,
		SessionID:  sessionID,
	}

	var scriptErr string
	if err := runCodeMock(h.cfg.GlobalScript, scriptIn, &resp, h.state, DefaultScriptTimeout); err != nil {
		scriptErr = "global script: " + err.Error()
	}
	if scriptErr == "" {
		if err := runCodeMock(matched.route.Script, scriptIn, &resp, h.state, DefaultScriptTimeout); err != nil {
			scriptErr = "route script: " + err.Error()
		}
	}
	if scriptErr != "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		payload, _ := json.Marshal(map[string]string{"error": "mock_script_error", "detail": scriptErr})
		_, _ = w.Write(payload)
		h.recordLog(r, http.StatusInternalServerError, start, matched.route.Name, true, sessionID, scriptErr)
		return
	}

	delayMs := h.resolveDelayMs(r.Header, resp, ex)
	if delayMs > 0 {
		timer := time.NewTimer(time.Duration(delayMs) * time.Millisecond)
		select {
		case <-r.Context().Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}

	for k, vals := range resp.Headers {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	if w.Header().Get("Content-Type") == "" && strings.HasPrefix(strings.TrimSpace(resp.Body), "{") {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(resp.StatusCode)
	resp.Body = applyPathParams(resp.Body, matched.pathParams)
	_, _ = io.WriteString(w, resp.Body)
	h.recordLog(r, resp.StatusCode, start, matched.route.Name, true, sessionID, "")
}

func applyPathParams(body string, params map[string]string) string {
	if len(params) == 0 || !strings.Contains(body, "{{") {
		return body
	}
	for key, value := range params {
		body = strings.ReplaceAll(body, "{{"+key+"}}", value)
	}
	return body
}

func (h *mockHandler) resolveDelayMs(headers http.Header, resp mockScriptResponse, ex ResponseExample) int {
	delayMs := h.cfg.DefaultDelayMs
	if ex.DelayMs > 0 {
		delayMs = ex.DelayMs
	}
	if resp.DelaySet {
		delayMs = resp.DelayMs
	}
	if raw := strings.TrimSpace(headers.Get(HeaderResponseDel)); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			delayMs = v
		}
	}
	if delayMs < 0 {
		return 0
	}
	if delayMs > MaxDelayMs {
		return MaxDelayMs
	}
	return delayMs
}

func (h *mockHandler) recordLog(r *http.Request, status int, start time.Time, routeName string, matched bool, sessionID, errMsg string) {
	if h.logs == nil {
		return
	}
	h.logs.add(CallLogEntry{
		ID:         storage.NewID(),
		Timestamp:  start.UTC(),
		ServerID:   h.cfg.ID,
		Method:     r.Method,
		Path:       r.URL.Path,
		Query:      r.URL.RawQuery,
		StatusCode: status,
		DurationMs: time.Since(start).Milliseconds(),
		RouteName:  routeName,
		Matched:    matched,
		SessionID:  sessionID,
		Error:      errMsg,
	})
	if h.notify != nil {
		h.notify()
	}
}

// HeadlessCommand returns a copyable CLI invocation for starting cfg via apix-mock.
func HeadlessCommand(cfg ServerConfig, dataDir string) string {
	var b strings.Builder
	b.WriteString("apix-mock")
	if strings.TrimSpace(dataDir) != "" {
		b.WriteString(" --data-dir ")
		b.WriteString(strconv.Quote(dataDir))
	}
	b.WriteString(" --server ")
	b.WriteString(strconv.Quote(cfg.ID))
	if strings.TrimSpace(cfg.Host) != "" && cfg.Host != "127.0.0.1" {
		b.WriteString(" --host ")
		b.WriteString(strconv.Quote(cfg.Host))
	}
	if cfg.Port > 0 {
		b.WriteString(" --port ")
		b.WriteString(strconv.Itoa(cfg.Port))
	}
	return b.String()
}
