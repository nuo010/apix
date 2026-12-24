package gui

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/websocket"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestWebSocketCreationMenuAndPersistence(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Language = string(lang)
			h.App.ApplySettings(settings)
			collectionsPaint(h)
			col, err := h.Svc.Collections.Create("Streams")
			if err != nil {
				t.Fatal(err)
			}
			collectionsPaint(h)
			_, err = h.Svc.Collections.AddFolder(col.ID, "", "Events")
			if err != nil {
				t.Fatal(err)
			}
			collectionsPaint(h)
			h.pump()
			h.click("Events")
			h.click(h.App.S.Collections.Add)
			collectionsOption(h, h.App.S.Collections.NewWebSocket)
			h.pump()
			tab := h.App.Active()
			if tab.Request.Method != webSocketMethod || tab.CollectionID != col.ID || !h.shows(h.App.S.WebSocket.Disconnected) {
				t.Fatalf("new WebSocket did not open: %+v", tab)
			}
			h.typeInto(h.App.S.WebSocket.URL, "ws://localhost/events")
			h.pump()
			h.click(h.App.S.WebSocket.Save)
			h.pump()
			stored, _ := h.Svc.Collections.Get(col.ID)
			if len(stored.Items) != 1 || len(stored.Items[0].Items) != 1 {
				t.Fatalf("WebSocket not stored in selected folder: %+v", stored.Items)
			}
			r := stored.Items[0].Items[0].Request
			if r == nil || r.Method != webSocketMethod || r.URL != "ws://localhost/events" || tab.Dirty {
				t.Fatalf("saved WebSocket lost edits: %+v", r)
			}
			h.App.CloseTab(len(h.App.Tabs()) - 1)
			collectionsPaint(h)
			h.click(h.App.S.Collections.NewWebSocket)
			if h.App.Active().Request.URL != r.URL || h.App.Active().Request.Method != webSocketMethod {
				t.Fatal("stored WebSocket did not reopen")
			}
		})
	}
}

func TestWebSocketShowsConnectingAndAllowsCancel(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	defer close(release)
	h := newHarness(t)
	r := model.NewRequest("pending-handshake")
	r.Method, r.URL = webSocketMethod, "ws"+strings.TrimPrefix(server.URL, "http")
	h.App.OpenRequest(r, "")
	collectionsPaint(h)
	h.click(h.App.S.WebSocket.Connect)
	h.pump()
	s := h.App.websocketTab(h.App.Active())
	if !s.connecting || !h.shows(h.App.S.WebSocket.ConnectingHint) {
		t.Fatal("pending handshake did not show the connection indicator")
	}
	h.click(h.App.S.Common.Cancel)
	h.pump()
	if s.connecting || s.conn != nil || h.shows(h.App.S.WebSocket.ConnectingHint) {
		t.Fatal("cancel did not clear the connection indicator")
	}
	if len(s.log) != 1 || s.log[0].kind != websocketStatus || !s.log[0].warn || s.log[0].text != h.App.S.WebSocket.StatusCanceled {
		t.Fatalf("cancel did not record a status message: %+v", s.log)
	}
}

func TestWebSocketConnectionErrorsAreLocalized(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")}, "连接被服务器或网络中断。"},
		{errors.New("connect: connection refused"), "服务器拒绝连接，请确认地址端口正确且服务已启动。"},
		{context.DeadlineExceeded, "连接超时，服务器未在限定时间内响应。"},
		{&net.DNSError{Err: "no such host"}, "无法解析服务器域名，请检查地址和网络。"},
		{errors.New("tls: handshake failure"), "TLS 安全连接失败，请检查服务器证书。"},
		{&websocket.HandshakeError{Handshake: websocket.Handshake{StatusCode: http.StatusSwitchingProtocols}}, "WebSocket 握手失败：服务器返回了 HTTP 101，但握手响应头无效。"},
	} {
		if got := h.App.websocketErrorText(tc.err); got != tc.want {
			t.Errorf("error %v produced %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestWebSocketConnectReportsHandshakeError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Rejection", "blocked-by-policy")
		w.Header().Set("X-Token", "rejection-secret")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	h := newHarness(t)
	h.click(h.App.S.Collections.Add)
	collectionsOption(h, h.App.S.Collections.NewWebSocket)
	h.pump()
	h.typeInto(h.App.S.WebSocket.URL, "ws"+strings.TrimPrefix(server.URL, "http"))
	h.click(h.App.S.WebSocket.Connect)
	h.waitFor("handshake failure", func() bool { return h.shows("403") })
	if !h.shows(h.App.S.WebSocket.ConnectFailed) || h.App.Active().Request.Method != model.Method("WS") {
		t.Fatal("failed connection did not show failure status")
	}
	s := h.App.websocketTab(h.App.Active())
	if len(s.log) != 1 || s.log[0].kind != websocketEventError || s.log[0].text != "WebSocket 握手失败（HTTP 403）：服务器拒绝访问此资源。" || !h.shows(s.log[0].text) || s.sentCount != 0 || s.recvCount != 0 {
		t.Fatalf("handshake failure must appear as an error row without changing message counts: %+v", s.log)
	}
	if s.handshake.StatusCode != http.StatusForbidden || s.handshake.Status != "403 Forbidden" || s.handshake.ResponseHeaders.Get("X-Rejection") != "blocked-by-policy" || s.handshake.Duration <= 0 {
		t.Fatalf("rejected handshake details lost: %+v", s.handshake)
	}
	s.response = 1
	collectionsPaint(h)
	if !h.shows("X-Rejection") || !h.shows("blocked-by-policy") || !h.shows("rejection-secret") {
		t.Fatal("Headers tab did not expose real rejected response headers")
	}
	s.response = 2
	collectionsPaint(h)
	if h.shows("rejection-secret") || !h.shows("***") || !h.shows(h.App.S.WebSocket.HandshakeRequest) {
		t.Fatal("rejected handshake network log missing or leaking credentials")
	}
}

func TestWebSocketConnectSendReceiveAndDisconnect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		hash := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(hash[:]) + "\r\n\r\n")
		_ = rw.Flush()
		// Read the masked text frame, then echo a simple unmasked server frame.
		head := make([]byte, 2)
		if _, err := io.ReadFull(rw, head); err != nil {
			return
		}
		mask := make([]byte, 4)
		_, _ = io.ReadFull(rw, mask)
		data := make([]byte, int(head[1]&127))
		_, _ = io.ReadFull(rw, data)
		for i := range data {
			data[i] ^= mask[i%4]
		}
		_, _ = rw.Write(append([]byte{0x81, byte(len(data))}, data...))
		_ = rw.Flush()
		// Wait for disconnect without closing the socket prematurely.
		_, _ = io.Copy(io.Discard, rw)
	}))
	defer server.Close()
	h := newHarness(t)
	h.click(h.App.S.Collections.Add)
	collectionsOption(h, h.App.S.Collections.NewWebSocket)
	h.pump()
	h.typeInto(h.App.S.WebSocket.URL, "ws"+strings.TrimPrefix(server.URL, "http"))
	h.click(h.App.S.WebSocket.Connect)
	tab := h.App.Active()
	h.waitFor("connection", func() bool { return h.App.websocket.tabs[tab.ID].conn != nil })
	h.typeInto(h.App.S.WebSocket.Message, "hello")
	collectionsOption(h, h.App.S.WebSocket.Send)
	h.waitFor("echo", func() bool {
		return len(websocketFrames(h.App.websocket.tabs[tab.ID])) == 2
	})
	s := h.App.websocket.tabs[tab.ID]
	log := websocketFrames(s)
	if log[0].text != "hello" || log[0].kind != websocketSent || log[1].text != "hello" || log[1].kind != websocketReceived {
		t.Fatalf("message directions were lost: %+v", log)
	}
	if len(s.log) != 3 || s.log[0].kind != websocketStatus || s.log[0].warn || s.log[0].text != h.App.S.WebSocket.StatusConnected {
		t.Fatalf("connection status message missing: %+v", s.log)
	}
	h.click(h.App.S.WebSocket.Disconnect)
	if !h.shows(h.App.S.WebSocket.Disconnected) {
		t.Fatal("disconnect did not update status")
	}
	if last := s.log[len(s.log)-1]; last.kind != websocketStatus || !last.warn || last.text != h.App.S.WebSocket.StatusDisconnected {
		t.Fatalf("disconnect status message missing: %+v", s.log)
	}
}

func TestWebSocketHexModeSendsBinaryFrame(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			server := websocketEchoServer(t)
			h, s := websocketConnectedHarness(t, server.URL, lang)
			h.click(h.App.S.WebSocket.ClearAfterSend)
			h.click(h.App.S.WebSocket.Hex)
			h.typeInto(h.App.S.WebSocket.Message, "00 01 AB ff")
			collectionsOption(h, h.App.S.WebSocket.Send)
			h.waitFor("binary echo", func() bool { return len(websocketFrames(s)) == 2 })
			frames := websocketFrames(s)
			if !frames[0].binary || frames[0].kind != websocketSent || !frames[1].binary || frames[1].kind != websocketReceived ||
				frames[0].text != "0001abff" || frames[1].text != "0001abff" {
				t.Fatalf("binary send/receive must use the same hex encoding: %+v", frames)
			}
			if s.message != "" || s.rows[0][0] != "" {
				t.Fatal("successful binary send did not clear draft or label the encoding")
			}
		})
	}
}

func TestWebSocketPingIntervalSendsHeartbeats(t *testing.T) {
	pings := make(chan struct{}, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		hash := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(hash[:]) + "\r\n\r\n")
		_ = rw.Flush()
		for {
			head := make([]byte, 2)
			if _, err := io.ReadFull(rw, head); err != nil {
				return
			}
			mask := make([]byte, 4)
			if _, err := io.ReadFull(rw, mask); err != nil {
				return
			}
			length := int(head[1] & 127)
			if length == 126 || length == 127 {
				return
			}
			if _, err := io.ReadFull(rw, make([]byte, length)); err != nil {
				return
			}
			if head[0]&15 == 9 {
				_, _ = rw.Write([]byte{0x8a, 0x00})
				_ = rw.Flush()
				select {
				case pings <- struct{}{}:
				default:
				}
			}
		}
	}))
	defer server.Close()
	h := newHarness(t)
	h.click(h.App.S.Collections.Add)
	collectionsOption(h, h.App.S.Collections.NewWebSocket)
	h.pump()
	h.typeInto(h.App.S.WebSocket.URL, "ws"+strings.TrimPrefix(server.URL, "http"))
	websocketRequestSection(h, requestSettings)
	collectionsReplace(h, h.App.S.Request.PingInterval, "100")
	h.click(h.App.S.WebSocket.Connect)
	s := h.App.websocket.tabs[h.App.Active().ID]
	h.waitFor("connection", func() bool { return s.conn != nil })
	received := 0
	h.waitFor("two heartbeats", func() bool {
		for {
			select {
			case <-pings:
				received++
			default:
				return received >= 2
			}
		}
	})
	if len(websocketFrames(s)) != 0 {
		t.Fatalf("heartbeats should not be logged: %+v", websocketFrames(s))
	}
	for _, off := range []string{"0", ""} {
		collectionsReplace(h, h.App.S.Request.PingInterval, off)
		collectionsPaint(h)
		if s.pingJob != nil || s.pingValue != 0 || s.conn == nil {
			t.Fatalf("disabling heartbeats with %q did not cancel the job while staying connected", off)
		}
		// Drain already delivered pings, then observe several previous intervals.
		for len(pings) > 0 {
			<-pings
		}
		select {
		case <-pings:
			t.Fatalf("heartbeat sent after disabling with %q", off)
		case <-time.After(350 * time.Millisecond):
		}
		collectionsReplace(h, h.App.S.Request.PingInterval, "100")
		collectionsPaint(h)
		select {
		case <-pings:
		case <-time.After(time.Second):
			t.Fatal("heartbeat did not resume after re-enabling")
		}
	}
	h.click(h.App.S.WebSocket.Disconnect)
	if !h.shows(h.App.S.WebSocket.Disconnected) {
		t.Fatal("disconnect after heartbeats did not update status")
	}
}

func TestWebSocketHeartbeatTimeoutDisconnectsHalfOpenPeer(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) { websocketHeartbeatTimeout(t, lang) })
	}
}

func websocketHeartbeatTimeout(t *testing.T, lang i18n.Lang) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		hash := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(hash[:]) + "\r\n\r\n")
		_ = rw.Flush()
		// A half-open peer accepts frames but never answers pings.
		_, _ = io.Copy(io.Discard, rw)
	}))
	defer server.Close()
	h := newHarness(t)
	h.click(h.App.S.Collections.Add)
	collectionsOption(h, h.App.S.Collections.NewWebSocket)
	h.pump()
	h.typeInto(h.App.S.WebSocket.URL, "ws"+strings.TrimPrefix(server.URL, "http"))
	settings := h.Svc.Settings.Get()
	settings.Language = string(lang)
	h.App.ApplySettings(settings)
	collectionsPaint(h)
	websocketRequestSection(h, requestSettings)
	collectionsReplace(h, h.App.S.Request.PingInterval, "120")
	h.click(h.App.S.WebSocket.Connect)
	tab := func() *websocketTab { return h.App.websocket.tabs[h.App.Active().ID] }
	h.waitFor("connection", func() bool { return tab().conn != nil })
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h.pump()
		if tab().errorText != "" || tab().conn == nil {
			break
		}
		select {
		case <-h.D.Wakes():
		case <-time.After(20 * time.Millisecond):
		}
	}
	if tab().errorText != h.App.S.WebSocket.PingTimeout || !h.shows(h.App.S.WebSocket.PingTimeout) {
		t.Fatalf("heartbeat timeout error = %q, want localized %q", tab().errorText, h.App.S.WebSocket.PingTimeout)
	}
	if tab().conn != nil {
		t.Fatal("half-open connection still shown as connected")
	}
}

func TestWebSocketPingIntervalRejectsOutOfRangeInput(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Language = string(lang)
			h.App.ApplySettings(settings)
			col, err := h.Svc.Collections.Create("Streams")
			if err != nil {
				t.Fatal(err)
			}
			r := model.NewRequest("ws-heartbeat")
			r.Method, r.URL = webSocketMethod, "ws://127.0.0.1:1"
			r.Options.PingIntervalMs = 250
			r, err = h.Svc.Collections.SaveRequest(col.ID, "", r)
			if err != nil {
				t.Fatal(err)
			}
			h.App.OpenRequest(r, col.ID)
			collectionsPaint(h)
			tab := h.App.Active()
			s := h.App.websocketTab(tab)
			websocketRequestSection(h, requestSettings)
			if s.pingText != "250" || websocketShowsHint(h, fmt.Sprintf(h.App.S.WebSocket.PingApplied, 250)) {
				t.Fatal("saved heartbeat value was not restored")
			}
			tab.Request.Name, tab.Dirty = "unsaved edit", true
			for _, text := range []string{"1", "99", "600001", "-1", "abc", "100.5", "999999999999999999999999"} {
				collectionsReplace(h, h.App.S.Request.PingInterval, text)
				collectionsPaint(h)
				if s.pingText != text || tab.Request.Options.PingIntervalMs != 250 || s.pingValue != 250 ||
					!websocketShowsHint(h, h.App.S.WebSocket.PingNotApplied) || !h.shows(fmt.Sprintf(h.App.S.WebSocket.PingApplied, 250)) {
					t.Fatalf("invalid heartbeat %q was applied or lacks an explicit hint", text)
				}
				if !websocketButtonDisabled(h, h.App.S.WebSocket.Connect) || !websocketButtonDisabled(h, h.App.S.WebSocket.Save) {
					t.Fatalf("invalid heartbeat %q must disable connect and save", text)
				}
				h.click(h.App.S.WebSocket.Connect)
				h.click(h.App.S.WebSocket.Save)
				h.App.websocketConnect(tab, s) // Direct callers must not bypass validation.
				stored, _ := h.Svc.Collections.Get(col.ID)
				if s.connecting || s.dialJob != nil || !tab.Dirty || stored.Items[0].Request.Name != r.Name {
					t.Fatalf("invalid heartbeat %q connected or saved the previous configuration", text)
				}
			}
			for _, tc := range []struct {
				text string
				want int
			}{{"100", 100}, {"600000", 600000}, {"0", 0}, {"   ", 0}, {"", 0}} {
				collectionsReplace(h, h.App.S.Request.PingInterval, tc.text)
				collectionsPaint(h)
				if websocketButtonDisabled(h, h.App.S.WebSocket.Connect) || websocketButtonDisabled(h, h.App.S.WebSocket.Save) ||
					websocketShowsHint(h, h.App.S.WebSocket.PingNotApplied) || s.pingValue != tc.want {
					t.Fatalf("valid heartbeat %q was rejected", tc.text)
				}
				h.click(h.App.S.WebSocket.Save)
				h.pump()
				stored, _ := h.Svc.Collections.Get(col.ID)
				if tab.Dirty || stored.Items[0].Request.Options.PingIntervalMs != tc.want {
					t.Fatalf("valid heartbeat %q was not saved", tc.text)
				}
			}
		})
	}
}

func TestWebSocketRestoredInvalidPingRemainsVisible(t *testing.T) {
	for _, value := range []int{-1, 40, 600001} {
		t.Run(fmt.Sprint(value), func(t *testing.T) {
			h := newHarness(t)
			r := model.NewRequest("legacy-ws")
			r.Method, r.URL, r.Options.PingIntervalMs = webSocketMethod, "ws://127.0.0.1:1", value
			h.App.OpenRequest(r, "")
			collectionsPaint(h)
			s := h.App.websocketTab(h.App.Active())
			websocketRequestSection(h, requestSettings)
			if s.pingText != fmt.Sprint(value) || !websocketShowsHint(h, h.App.S.WebSocket.PingNotApplied) ||
				!websocketButtonDisabled(h, h.App.S.WebSocket.Connect) || !websocketButtonDisabled(h, h.App.S.WebSocket.Save) {
				t.Fatal("restored invalid heartbeat was silently treated as valid")
			}
		})
	}
}

func TestWebSocketInvalidPingWhileConnectedKeepsDisconnectAvailable(t *testing.T) {
	server := websocketEchoServer(t)
	h, s := websocketConnectedHarness(t, server.URL, i18n.Zh)
	websocketRequestSection(h, requestSettings)
	collectionsReplace(h, h.App.S.Request.PingInterval, "500")
	collectionsPaint(h)
	job := s.pingJob
	collectionsReplace(h, h.App.S.Request.PingInterval, "bad")
	collectionsPaint(h)
	if job == nil || s.pingJob != job || s.pingValue != 500 || s.conn == nil ||
		!h.shows(fmt.Sprintf(h.App.S.WebSocket.PingApplied, 500)) || !websocketShowsHint(h, h.App.S.WebSocket.PingNotApplied) ||
		websocketButtonDisabled(h, h.App.S.WebSocket.Disconnect) || !websocketButtonDisabled(h, h.App.S.WebSocket.Save) {
		t.Fatal("invalid edit changed the running heartbeat or blocked disconnect")
	}
	h.click(h.App.S.WebSocket.Disconnect)
	if s.conn != nil || s.pingJob != nil || !h.shows(h.App.S.WebSocket.Disconnected) {
		t.Fatal("invalid heartbeat prevented disconnect")
	}
}

func TestWebSocketInvalidHexKeepsDraftAndConnection(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			server := websocketEchoServer(t)
			h, s := websocketConnectedHarness(t, server.URL, lang)
			conn := s.conn
			h.click(h.App.S.WebSocket.ClearAfterSend)
			h.click(h.App.S.WebSocket.Hex)
			for _, text := range []string{"0", "zz", "01 2", "0x12"} {
				collectionsReplace(h, h.App.S.WebSocket.Message, text)
				collectionsOption(h, h.App.S.WebSocket.Send)
				envClickField(h, h.App.S.WebSocket.Message)
				if err := h.D.Key(gfx.KeyEnter, ui.Primary); err != nil {
					t.Fatal(err)
				}
				h.App.websocketSend(s)
				collectionsPaint(h)
				if s.message != text || s.writing || s.writeJob != nil || s.conn != conn || s.errorText != "" || len(websocketFrames(s)) != 0 ||
					!h.shows(h.App.S.WebSocket.HexError) || h.shows(h.App.S.WebSocket.Error+":") {
					t.Fatalf("invalid hex %q lost the draft, scheduled a send, or disconnected", text)
				}
			}
			collectionsReplace(h, h.App.S.WebSocket.Message, "01 02 aB")
			if err := h.D.Key(gfx.KeyEnter, ui.Primary); err != nil {
				t.Fatal(err)
			}
			h.waitFor("corrected hex echo", func() bool { return len(websocketFrames(s)) == 2 })
			if s.hexError || s.message != "" || s.conn != conn || websocketFrames(s)[1].text != "0102ab" {
				t.Fatal("correcting hex did not send successfully on the same connection")
			}
		})
	}
}

func TestWebSocketSendDraftLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name     string
		binary   bool
		fail     bool
		newDraft string
	}{
		{name: "text success"},
		{name: "hex success", binary: true},
		{name: "success preserves new input", newDraft: "next draft"},
		{name: "network failure", fail: true},
		{name: "binary network failure", binary: true, fail: true},
		{name: "failure preserves new input", fail: true, newDraft: "next draft"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := websocketEchoServer(t)
			h, s := websocketConnectedHarness(t, server.URL, i18n.Zh)
			h.click(h.App.S.WebSocket.ClearAfterSend)
			release := make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			t.Cleanup(unblock)
			writer := &websocketTestWriteConn{Conn: s.conn.Conn, started: make(chan struct{}), release: release}
			if tc.fail {
				writer.err = errors.New("test network write failure")
			}
			s.conn.Conn = writer
			draft := "first draft"
			if tc.binary {
				h.click(h.App.S.WebSocket.Hex)
				draft = "01 AB"
			}
			h.typeInto(h.App.S.WebSocket.Message, draft)
			collectionsOption(h, h.App.S.WebSocket.Send)
			collectionsPaint(h)
			select {
			case <-writer.started:
			case <-time.After(time.Second):
				t.Fatal("send effect did not start")
			}
			if !s.writing || s.message != draft || len(websocketFrames(s)) != 0 {
				t.Fatal("draft cleared before asynchronous send succeeded")
			}
			job := s.writeJob
			if tc.newDraft != "" {
				collectionsReplace(h, h.App.S.WebSocket.Message, tc.newDraft)
			}
			h.App.websocketSend(s)
			if s.writeJob != job {
				t.Fatal("direct send replaced the pending job")
			}
			unblock()
			h.waitFor("send completion", func() bool { return !s.writing })
			want := tc.newDraft
			if tc.fail {
				if want == "" {
					want = draft
				}
				if s.conn != nil || s.errorText != h.App.S.WebSocket.ErrGeneric+writer.err.Error() || len(websocketFrames(s)) != 1 || websocketFrames(s)[0].kind != websocketEventError {
					t.Fatal("network failure was not reported as a connection error")
				}
			} else {
				h.waitFor("echo", func() bool { return len(websocketFrames(s)) == 2 })
				if s.conn == nil || websocketFrames(s)[0].kind != websocketSent || websocketFrames(s)[1].kind != websocketReceived {
					t.Fatal("successful send lost its connection or message directions")
				}
			}
			if s.message != want || s.hexError {
				t.Fatalf("draft after send = %q, want %q", s.message, want)
			}
		})
	}
}

func TestWebSocketSendCompletionPreservesUnpaintedInput(t *testing.T) {
	server := websocketEchoServer(t)
	h, s := websocketConnectedHarness(t, server.URL, i18n.Zh)
	h.click(h.App.S.WebSocket.ClearAfterSend)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	writer := &websocketTestWriteConn{Conn: s.conn.Conn, started: make(chan struct{}), release: release}
	s.conn.Conn = writer
	h.typeInto(h.App.S.WebSocket.Message, "first")
	collectionsOption(h, h.App.S.WebSocket.Send)
	collectionsPaint(h)
	select {
	case <-writer.started:
	case <-time.After(time.Second):
		t.Fatal("send did not start")
	}
	doc := s.editor.native.Editor
	doc.Paste(" next")
	want := doc.CommittedString()
	if s.message == want {
		t.Fatal("test must change committed input without painting")
	}
	unblock()
	h.waitFor("send completion", func() bool { return !s.writing })
	if s.message != want || h.App.Active().Request.Body.Text != want || doc.CommittedString() != want {
		t.Fatal("send completion overwrote committed input before its paint")
	}
}

func TestWebSocketRepeatIgnoresClearAfterSend(t *testing.T) {
	server := websocketEchoServer(t)
	h, s := websocketConnectedHarness(t, server.URL, i18n.Zh)
	h.click(h.App.S.WebSocket.ClearAfterSend)
	h.typeInto(h.App.S.WebSocket.Message, "repeat retained")
	collectionsReplace(h, h.App.S.WebSocket.SendInterval, "100")
	h.click(h.App.S.WebSocket.StartRepeat)
	h.waitFor("multiple timed echoes", func() bool { return s.sentCount >= 2 && s.recvCount >= 2 })
	h.click(h.App.S.WebSocket.StopRepeat)
	if !s.clearAfter || s.message != "repeat retained" || s.repeating {
		t.Fatal("timed sends must preserve the message and the manual clear preference")
	}
}

func TestWebSocketSendWithoutConnectionDoesNothing(t *testing.T) {
	s := &websocketTab{message: "draft"}
	new(App).websocketSend(s)
	if s.writing || s.writeJob != nil || s.message != "draft" {
		t.Fatal("disconnected direct send must not start a job or clear the draft")
	}
}

func TestWebSocketBinaryPreviewUsesBoundedHex(t *testing.T) {
	data := []byte(strings.Repeat("\xff", (16<<10)+1))
	if got, want := websocketBinaryPreview(data, "..."), strings.Repeat("ff", 16<<10)+"..."; got != want {
		t.Fatal("binary preview must preserve complete hex byte pairs and mark truncation")
	}
}

func TestWebSocketDefaultRetainsDraftAndReopensTextAndHex(t *testing.T) {
	for _, binary := range []bool{false, true} {
		t.Run(fmt.Sprintf("binary=%t", binary), func(t *testing.T) {
			server := websocketEchoServer(t)
			h, s := websocketConnectedHarness(t, server.URL, i18n.Zh)
			if s.clearAfter || s.repeatText != "1000" || s.section != requestBody {
				t.Fatalf("unexpected workbench defaults: clear=%t interval=%q section=%v", s.clearAfter, s.repeatText, s.section)
			}
			col, err := h.Svc.Collections.Create("Drafts")
			if err != nil {
				t.Fatal(err)
			}
			tab := h.App.Active()
			tab.CollectionID = col.ID
			if _, err := h.Svc.Collections.SaveRequest(col.ID, "", tab.Request); err != nil {
				t.Fatal(err)
			}
			draft, payload, mode := "你好\nworld", "你好\nworld", model.BodyRaw
			if binary {
				h.click(h.App.S.WebSocket.Hex)
				draft, payload, mode = "00 AB ff", "00abff", model.BodyBinary
			}
			h.typeInto(h.App.S.WebSocket.Message, draft)
			collectionsOption(h, h.App.S.WebSocket.Send)
			h.waitFor("retained draft echo", func() bool { return len(websocketFrames(s)) == 2 })
			if s.message != draft || tab.Request.Body.Text != draft || tab.Request.Body.Mode != mode || websocketFrames(s)[1].text != payload {
				t.Fatalf("successful send changed the default draft: body=%+v log=%+v", tab.Request.Body, s.log)
			}
			h.click(h.App.S.WebSocket.Save)
			h.pump()
			stored, ok := h.Svc.Collections.Get(col.ID)
			if !ok || len(stored.Items) != 1 || stored.Items[0].Request == nil || tab.Dirty {
				t.Fatal("draft was not saved")
			}
			r := *stored.Items[0].Request
			if r.Body.Text != draft || r.Body.Mode != mode {
				t.Fatalf("saved body = %+v", r.Body)
			}
			h.App.CloseTab(len(h.App.Tabs()) - 1)
			h.App.OpenRequest(r, col.ID)
			collectionsPaint(h)
			reopened := h.App.websocketTab(h.App.Active())
			if reopened.message != draft || reopened.hex != binary || reopened.conn != nil || reopened.repeating || reopened.clearAfter {
				t.Fatal("reopening lost the body/encoding or restored a live connection/timer")
			}
		})
	}
}

func TestWebSocketMultilineEnterAndPrimaryShortcut(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			server := websocketEchoServer(t)
			h, s := websocketConnectedHarness(t, server.URL, lang)
			envClickField(h, h.App.S.WebSocket.Message)
			if err := h.D.Type("first"); err != nil {
				t.Fatal(err)
			}
			if err := h.D.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if err := h.D.Type("second"); err != nil {
				t.Fatal(err)
			}
			if s.message != "first\nsecond" || s.writing || len(websocketFrames(s)) != 0 {
				t.Fatalf("plain Enter must insert a newline, not send: %q", s.message)
			}
			// Viva v0.6.7 maps Primary to ModifierMeta (Command) on macOS,
			// and ModifierControl elsewhere; there is no ModifierSuper constant.
			if err := h.D.Key(gfx.KeyEnter, ui.Primary); err != nil {
				t.Fatal(err)
			}
			h.waitFor("primary shortcut echo", func() bool { return len(websocketFrames(s)) == 2 })
			frames := websocketFrames(s)
			if frames[0].text != "first\nsecond" || frames[1].text != frames[0].text || s.message != frames[0].text {
				t.Fatalf("shortcut changed the multiline payload or sent twice: %+v", s.log)
			}
		})
	}
}

func TestWebSocketRepeatStartStopDisconnectAndBackgroundTab(t *testing.T) {
	server := websocketEchoServer(t)
	h, s := websocketConnectedHarness(t, server.URL, i18n.Zh)
	h.typeInto(h.App.S.WebSocket.Message, "repeat")
	collectionsReplace(h, h.App.S.WebSocket.SendInterval, "100")
	h.click(h.App.S.WebSocket.StartRepeat)
	if !s.repeating || !websocketButtonDisabled(h, h.App.S.WebSocket.Hex) || !websocketButtonDisabled(h, h.App.S.WebSocket.ClearAfterSend) {
		t.Fatal("repeat did not start or allowed changing encoding/clear mode")
	}
	h.waitFor("two timed echoes", func() bool { return s.sentCount >= 2 && s.recvCount >= 2 })
	h.click(h.App.S.WebSocket.StopRepeat)
	h.waitFor("last timed write", func() bool { return !s.writing && s.sentCount == s.recvCount })
	count := len(s.log)
	websocketObserve(h, 250*time.Millisecond)
	if s.repeating || s.repeatJob != nil || len(s.log) != count || s.message != "repeat" {
		t.Fatal("stopped timer kept sending or changed input")
	}
	h.click(h.App.S.WebSocket.StartRepeat)
	wsTab := h.App.Active()
	h.App.NewTab()
	collectionsPaint(h)
	h.waitFor("background tab timed echo", func() bool { return len(s.log) >= count+2 })
	h.App.OpenRequest(wsTab.Request, wsTab.CollectionID)
	collectionsPaint(h)
	h.click(h.App.S.WebSocket.Disconnect)
	if s.conn != nil || s.repeating || s.repeatJob != nil {
		t.Fatal("disconnect did not stop timed sending")
	}
	h.click(h.App.S.WebSocket.Connect)
	h.waitFor("reconnection", func() bool { return s.conn != nil })
	count = len(s.log)
	websocketObserve(h, 250*time.Millisecond)
	if s.repeating || s.repeatJob != nil || len(s.log) != count {
		t.Fatal("reconnect automatically resumed timed sending")
	}
}

func TestWebSocketRepeatNeverOverlapsPendingWrite(t *testing.T) {
	server := websocketEchoServer(t)
	h, s := websocketConnectedHarness(t, server.URL, i18n.En)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	writer := &websocketTestWriteConn{Conn: s.conn.Conn, started: make(chan struct{}), release: release}
	s.conn.Conn = writer
	h.typeInto(h.App.S.WebSocket.Message, "slow")
	collectionsReplace(h, h.App.S.WebSocket.SendInterval, "100")
	h.click(h.App.S.WebSocket.StartRepeat)
	h.waitFor("blocked timed write", func() bool { return writer.writes.Load() == 1 })
	job := s.writeJob
	websocketObserve(h, 350*time.Millisecond)
	if !s.writing || s.writeJob != job || writer.writes.Load() != 1 || len(websocketFrames(s)) != 0 {
		t.Fatal("repeat replaced/overlapped a pending write or logged before confirmation")
	}
	h.click(h.App.S.WebSocket.StopRepeat)
	unblock()
	h.waitFor("single slow echo", func() bool { return len(websocketFrames(s)) == 2 })
	websocketObserve(h, 250*time.Millisecond)
	if writer.writes.Load() != 1 || s.sentCount != 1 || s.recvCount != 1 {
		t.Fatal("skipped timer ticks accumulated duplicate sends")
	}
}

func TestWebSocketRepeatValidationAndStopsOnInvalidPayload(t *testing.T) {
	server := websocketEchoServer(t)
	h, s := websocketConnectedHarness(t, server.URL, i18n.Zh)
	h.typeInto(h.App.S.WebSocket.Message, "payload")
	for _, value := range []string{"", "0", "99", "600001", "-1", "abc", "100.5", "999999999999999999999999"} {
		collectionsReplace(h, h.App.S.WebSocket.SendInterval, value)
		if _, valid := s.repeatInterval(); valid || !websocketButtonDisabled(h, h.App.S.WebSocket.StartRepeat) || !h.shows(h.App.S.WebSocket.SendIntervalError) {
			t.Fatalf("invalid repeat interval %q accepted", value)
		}
		h.click(h.App.S.WebSocket.StartRepeat)
		if s.repeating || s.repeatJob != nil || s.writing {
			t.Fatalf("invalid interval %q started work", value)
		}
	}
	for _, value := range []string{"100", "600000", " 1000 "} {
		collectionsReplace(h, h.App.S.WebSocket.SendInterval, value)
		if _, valid := s.repeatInterval(); !valid || websocketButtonDisabled(h, h.App.S.WebSocket.StartRepeat) || h.shows(h.App.S.WebSocket.SendIntervalError) {
			t.Fatalf("valid repeat interval %q rejected", value)
		}
	}
	collectionsReplace(h, h.App.S.WebSocket.SendInterval, "100")
	envReplaceField(h, h.App.S.WebSocket.Message, "   ")
	if !websocketButtonDisabled(h, h.App.S.WebSocket.StartRepeat) {
		t.Fatal("empty input can start a timer")
	}
	envReplaceField(h, h.App.S.WebSocket.Message, "zz")
	h.click(h.App.S.WebSocket.Hex)
	h.click(h.App.S.WebSocket.StartRepeat)
	h.waitFor("invalid hex stops timer", func() bool { return !s.repeating && s.hexError })
	if s.conn == nil || s.message != "zz" || s.writing || len(websocketFrames(s)) != 0 || !h.shows(h.App.S.WebSocket.HexError) {
		t.Fatal("invalid timed hex sent or lost draft/connection")
	}
	h.click(h.App.S.WebSocket.Hex)
	envReplaceField(h, h.App.S.WebSocket.Message, "text")
	h.click(h.App.S.WebSocket.StartRepeat)
	envReplaceField(h, h.App.S.WebSocket.Message, "")
	h.waitFor("empty message stops timer", func() bool { return !s.repeating })
	if s.repeatJob != nil || s.conn == nil || len(websocketFrames(s)) != 0 {
		t.Fatal("empty timed message wrote or disconnected")
	}
}

func TestWebSocketReceivedWaitsForSendConfirmation(t *testing.T) {
	server := websocketEchoServer(t)
	h, s := websocketConnectedHarness(t, server.URL, i18n.Zh)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	writer := &websocketTestWriteConn{Conn: s.conn.Conn, started: make(chan struct{}), release: release, afterWrite: true}
	s.conn.Conn = writer
	h.typeInto(h.App.S.WebSocket.Message, "早")
	collectionsOption(h, h.App.S.WebSocket.Send)
	h.waitFor("echo pending confirmation", func() bool { return len(s.pending) == 1 })
	if !s.writing || len(websocketFrames(s)) != 0 || s.sentCount != 0 || s.recvCount != 0 {
		t.Fatal("receive was flushed before send confirmation")
	}
	unblock()
	h.waitFor("ordered confirmed messages", func() bool { return len(websocketFrames(s)) == 2 })
	frames := websocketFrames(s)
	if len(s.pending) != 0 || frames[0].kind != websocketSent || frames[1].kind != websocketReceived || frames[0].size != 3 || frames[1].size != 3 {
		t.Fatalf("confirmation did not flush ordered UTF-8 byte sizes: %+v", s.log)
	}
}

func TestWebSocketMessageLimitSizeAndEventInterval(t *testing.T) {
	s := &websocketTab{}
	start := time.Unix(1700000000, 0)
	for i := 0; i < 502; i++ {
		s.append(websocketMessage{text: "你好", size: 6, at: start.Add(time.Duration(i) * 125 * time.Millisecond), kind: websocketMessageKind(i % 2)})
	}
	if len(s.log) != 500 || s.log[0].id != 3 || s.log[499].id != 502 || s.sentCount != 251 || s.recvCount != 251 {
		t.Fatalf("bounded log/counts = len %d sent %d recv %d", len(s.log), s.sentCount, s.recvCount)
	}
	s.prepareMessages()
	if s.rows[0][2] != "+125 ms" || s.rows[0][3] != "6 B" || s.rowMessages[499].interval != 125*time.Millisecond {
		t.Fatal("interval must use the previous event, size must use bytes")
	}
	s.append(websocketMessage{at: start, text: "late"})
	if s.log[499].interval != 0 {
		t.Fatal("out-of-order receive produced a negative interval")
	}
	binary := &websocketTab{log: []websocketMessage{{text: "00abff", size: 3, binary: true}}}
	binary.prepareMessages()
	if binary.rows[0][0] != "" || binary.rows[0][3] != "3 B" {
		t.Fatal("hex preview length was used instead of binary byte size")
	}
}

func TestWebSocketFiltersIntersectCaseAndWholeWordSearch(t *testing.T) {
	messages := []websocketMessage{
		{id: 1, text: "Hello world"},
		{id: 2, text: "hello", kind: websocketReceived},
		{id: 3, text: "shelloworld", kind: websocketReceived},
		{id: 4, text: "HELLO\nworld", kind: websocketReceived},
		{id: 5, text: "abcd", binary: true},
		{id: 6, text: "00abcd00", binary: true, kind: websocketReceived},
		{id: 7, text: "WebSocket 已连接", kind: websocketStatus},
	}
	for _, tc := range []struct {
		name                 string
		filter               int
		search               string
		matchCase, wholeWord bool
		want                 []int
	}{
		{name: "all", want: []int{1, 2, 3, 4, 5, 6, 7}},
		{name: "sent", filter: 1, want: []int{1, 5}},
		{name: "received", filter: 2, want: []int{2, 3, 4, 6}},
		{name: "binary", filter: 3, want: []int{5, 6}},
		{name: "case insensitive", search: "hello", want: []int{1, 2, 3, 4}},
		{name: "case sensitive", search: "hello", matchCase: true, want: []int{2, 3}},
		{name: "whole word", search: "hello", wholeWord: true, want: []int{1, 2, 4}},
		{name: "received intersection", filter: 2, search: "hello", matchCase: true, wholeWord: true, want: []int{2}},
		{name: "sent intersection", filter: 1, search: "HELLO", wholeWord: true, want: []int{1}},
		{name: "binary intersection", filter: 3, search: "abcd", wholeWord: true, want: []int{5}},
		{name: "status search", search: "已连接", want: []int{7}},
		{name: "no matches", filter: 1, search: "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &websocketTab{log: messages, filter: tc.filter, search: tc.search, matchCase: tc.matchCase, wholeWord: tc.wholeWord}
			s.prepareMessages()
			var got []int
			for i, message := range s.rowMessages {
				got = append(got, message.id)
				if len(s.rows[i]) != 5 || strings.Contains(s.rows[i][4], "\n") {
					t.Fatal("message table row is malformed or contains multiline preview")
				}
				if message.kind == websocketStatus && s.rows[i][3] != "" {
					t.Fatal("status rows must not report a byte size")
				}
			}
			if !slices.Equal(got, tc.want) || len(s.rows) != len(s.rowMessages) {
				t.Fatalf("filtered ids = %v, want %v", got, tc.want)
			}
			// Rebuilding must replace old rows, not append to them.
			s.search = "no-result"
			s.prepareMessages()
			if len(s.rows) != 0 || len(s.rowMessages) != 0 {
				t.Fatal("search retained stale rows")
			}
		})
	}
}

func TestWebSocketClearMessagesPreservesDraftConnectionAndSearch(t *testing.T) {
	server := websocketEchoServer(t)
	h, s := websocketConnectedHarness(t, server.URL, i18n.En)
	h.typeInto(h.App.S.WebSocket.Message, "keep draft")
	collectionsOption(h, h.App.S.WebSocket.Send)
	h.waitFor("echo to clear", func() bool { return len(websocketFrames(s)) == 2 })
	conn, body := s.conn, h.App.Active().Request.Body
	envReplaceField(h, h.App.S.WebSocket.Search, "missing")
	h.click(h.App.S.P3.EditorCase)
	h.click(h.App.S.P3.EditorWord)
	if !s.matchCase || !s.wholeWord || !h.shows(h.App.S.WebSocket.NoMatches) {
		t.Fatal("search toggles or no-matches hint missing")
	}
	s.pending = []websocketMessage{{text: "pending", kind: websocketReceived}}
	collectionsPaint(h)
	h.click(h.App.S.WebSocket.Clear)
	if len(s.log) != 0 || len(s.pending) != 0 || len(s.rows) != 0 || len(s.rowMessages) != 0 || s.sentCount != 0 || s.recvCount != 0 || s.table.Selected() != -1 {
		t.Fatal("clear retained messages, counters or selection")
	}
	if s.message != "keep draft" || s.conn != conn || h.App.Active().Request.Body.Text != body.Text || s.search != "missing" || !h.shows(h.App.S.WebSocket.Empty) {
		t.Fatal("clear changed input, connection or search")
	}
}

func TestWebSocketSuccessfulHandshakeHeadersAndRedactedNetworkLog(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websocketServeEcho(t, w, r, http.Header{
			"X-Handshake": {"accepted"}, "Set-Cookie": {"session=private-cookie"}, "X-Token": {"private-token"},
		})
	}))
	defer server.Close()
	h := newHarness(t)
	h.App.newWebSocket(collectionNode{})
	tab := h.App.Active()
	tab.Request.URL = "ws" + strings.TrimPrefix(server.URL, "http")
	tab.Request.Auth = model.Auth{Type: model.AuthBearer, Token: "private-bearer"}
	tab.Request.Headers = []model.KV{{Key: "X-Api-Key", Value: "private-key"}, {Key: "Cookie", Value: "request=private-cookie"}}
	collectionsPaint(h)
	h.click(h.App.S.WebSocket.Connect)
	s := h.App.websocketTab(tab)
	t.Cleanup(s.disconnect)
	h.waitFor("successful handshake", func() bool { return s.conn != nil })
	if s.handshake.StatusCode != 101 || s.handshake.Status != "101 Switching Protocols" || s.handshake.Duration <= 0 || s.handshake.ResponseHeaders.Get("X-Handshake") != "accepted" || s.handshake.RequestHeaders.Get("Authorization") != "Bearer private-bearer" {
		t.Fatalf("successful handshake data missing: %+v", s.handshake)
	}
	s.response = 1
	collectionsPaint(h)
	if !h.shows("accepted") || !h.shows("private-token") || h.shows(h.App.S.WebSocket.NoHandshake) {
		t.Fatal("Headers tab must show actual unredacted response headers")
	}
	s.response = 2
	collectionsPaint(h)
	for _, secret := range []string{"private-bearer", "private-key", "private-cookie", "private-token"} {
		if h.shows(secret) {
			t.Errorf("network log exposed %q", secret)
		}
	}
	if !h.shows(h.App.S.WebSocket.HandshakeRequest) || !h.shows("Authorization") || !h.shows("***") || !h.shows("101 Switching Protocols") {
		t.Fatal("network log lacks connection event or redacted request headers")
	}
}

func TestWebSocketHeaderRowsRedactSensitiveNames(t *testing.T) {
	headers := http.Header{
		"Authorization": {"Bearer secret"}, "Proxy-Authorization": {"Basic secret"},
		"Cookie": {"session=secret"}, "Set-Cookie": {"a=secret", "b=secret"},
		"X-Access-Token": {"secret"}, "x-api-key": {"secret"}, "Sec-WebSocket-Key": {"nonce"},
		"Content-Type": {"application/json"}, "X-Public": {"visible"},
	}
	rows := websocketHeaderRows(headers, true)
	if len(rows) != 10 {
		t.Fatalf("multi-value headers lost: %v", rows)
	}
	var names []string
	for _, row := range rows {
		names = append(names, row[0])
		want := "***"
		if row[0] == "Content-Type" {
			want = "application/json"
		} else if row[0] == "X-Public" {
			want = "visible"
		}
		if row[1] != want {
			t.Errorf("redacted %s = %q, want %q", row[0], row[1], want)
		}
	}
	if !slices.IsSorted(names) || headers.Get("Authorization") != "Bearer secret" {
		t.Fatal("redaction is nondeterministic or mutated original handshake headers")
	}
	unredacted := websocketHeaderRows(headers, false)
	if unredacted[0][1] != "Bearer secret" {
		t.Fatal("Headers view must retain actual values")
	}
}

func TestWebSocketParameterEditsSyncTheURL(t *testing.T) {
	h := newHarness(t)
	h.App.newWebSocket(collectionNode{})
	tab := h.App.Active()
	tab.Request.URL = "ws://localhost/stream"
	collectionsPaint(h)
	h.click(h.App.S.Request.Params)
	h.pump()
	requestType(h, h.App.S.Common.Key, "SS", false)
	requestType(h, h.App.S.Common.Value, "SS", false)
	h.pump()
	if tab.Request.URL != "ws://localhost/stream?SS=SS" || !tab.Dirty {
		t.Fatalf("parameter row did not reach the URL: %q", tab.Request.URL)
	}
	h.click(h.App.S.Common.Delete)
	h.pump()
	if tab.Request.URL != "ws://localhost/stream" || len(tab.Request.Params) != 0 {
		t.Fatalf("deleting the parameter row left %q / %+v", tab.Request.URL, tab.Request.Params)
	}
}

func TestWebSocketRemoteCloseRecordsStatusMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		hash := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(hash[:]) + "\r\n\r\n")
		_ = rw.Flush()
	}))
	defer server.Close()
	h := newHarness(t)
	h.App.newWebSocket(collectionNode{})
	tab := h.App.Active()
	tab.Request.URL = "ws" + strings.TrimPrefix(server.URL, "http")
	collectionsPaint(h)
	h.click(h.App.S.WebSocket.Connect)
	s := h.App.websocketTab(tab)
	h.waitFor("remote close", func() bool { return s.conn == nil && len(s.log) == 2 })
	if s.log[0].kind != websocketStatus || s.log[0].warn || s.log[0].text != h.App.S.WebSocket.StatusConnected ||
		s.log[1].kind != websocketStatus || !s.log[1].warn || s.log[1].text != h.App.S.WebSocket.RemoteClosed {
		t.Fatalf("connection lifecycle messages = %+v", s.log)
	}
}

func TestWebSocketConnectedClockAdvances(t *testing.T) {
	if got := websocketElapsed(3*time.Hour + 2*time.Minute + time.Second); got != "03:02:01" {
		t.Fatalf("elapsed formatting = %q", got)
	}
	server := websocketEchoServer(t)
	h, s := websocketConnectedHarness(t, server.URL, i18n.Zh)
	if !h.shows("00:00:00") {
		t.Fatal("connected status did not show how long the connection has been up")
	}
	advanced := false
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && !advanced {
		select {
		case <-h.D.Wakes():
		case <-time.After(50 * time.Millisecond):
		}
		h.pump()
		for _, label := range h.D.Snapshot().Labels {
			if label.Value == "00:00:01" || label.Value == "00:00:02" {
				advanced = true
			}
		}
	}
	if !advanced {
		t.Fatal("connected clock did not advance")
	}
	if s.conn == nil {
		t.Fatal("clock repaints must not disturb the connection")
	}
}

func TestWebSocketParametersAndAuthenticationReachHandshake(t *testing.T) {
	for _, tc := range []struct {
		name                                           string
		auth                                           model.Auth
		wantAuthorization, wantKeyHeader, wantKeyQuery string
	}{
		{name: "basic", auth: model.Auth{Type: model.AuthBasic, Username: "user", Password: "pass"}, wantAuthorization: "Basic dXNlcjpwYXNz"},
		{name: "bearer", auth: model.Auth{Type: model.AuthBearer, Token: "token"}, wantAuthorization: "Bearer token"},
		{name: "header api key", auth: model.Auth{Type: model.AuthAPIKey, Key: "X-Api-Key", Value: "header-key", In: model.APIKeyInHeader}, wantKeyHeader: "header-key"},
		{name: "query api key", auth: model.Auth{Type: model.AuthAPIKey, Key: "api_key", Value: "query-key", In: model.APIKeyInQuery}, wantKeyQuery: "query-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APIX_HOME", t.TempDir())
			observed := make(chan *http.Request, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				observed <- r.Clone(r.Context())
				websocketServeEcho(t, w, r, nil)
			}))
			defer server.Close()
			h := newHarness(t)
			h.App.newWebSocket(collectionNode{})
			tab := h.App.Active()
			tab.Request.URL = "ws" + strings.TrimPrefix(server.URL, "http") + "/stream?existing=yes"
			tab.Request.Params = []model.KV{{Key: "q", Value: "a b&c"}, {Key: "disabled", Value: "never", Disabled: true}}
			tab.Request.Headers = []model.KV{{Key: "X-Visible", Value: "custom"}, {Key: "X-Disabled", Value: "never", Disabled: true}}
			tab.Request.Auth = tc.auth
			collectionsPaint(h)
			h.click(h.App.S.WebSocket.Connect)
			s := h.App.websocketTab(tab)
			t.Cleanup(s.disconnect)
			h.waitFor("authenticated handshake", func() bool { return s.conn != nil })
			got := <-observed
			query := got.URL.Query()
			if got.Method != http.MethodGet || got.URL.Path != "/stream" || query.Get("existing") != "yes" || query.Get("q") != "a b&c" || query.Has("disabled") || got.Header.Get("X-Visible") != "custom" || got.Header.Get("X-Disabled") != "" {
				t.Fatalf("handshake parameters/headers = %s %v", got.URL, got.Header)
			}
			if got.Header.Get("Authorization") != tc.wantAuthorization || got.Header.Get("X-Api-Key") != tc.wantKeyHeader || query.Get("api_key") != tc.wantKeyQuery {
				t.Fatalf("auth not applied: headers=%v query=%v", got.Header, query)
			}
		})
	}
}

func TestWebSocketDigestRetriesOnlyOneChallenge(t *testing.T) {
	for _, accept := range []bool{false, true} {
		t.Run(fmt.Sprintf("accept=%t", accept), func(t *testing.T) {
			t.Setenv("APIX_HOME", t.TempDir())
			var attempts atomic.Int32
			observed := make(chan string, 3)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := attempts.Add(1)
				observed <- r.Header.Get("Authorization")
				if n == 2 && accept {
					websocketServeEcho(t, w, r, nil)
					return
				}
				w.Header().Set("WWW-Authenticate", `Digest realm="ws", nonce="test-nonce", qop="auth", algorithm=MD5`)
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer server.Close()
			h := newHarness(t)
			h.App.newWebSocket(collectionNode{})
			tab := h.App.Active()
			tab.Request.URL = "ws" + strings.TrimPrefix(server.URL, "http") + "/stream?q=1"
			tab.Request.Auth = model.Auth{Type: model.AuthDigest, Username: "user", Password: "pass"}
			collectionsPaint(h)
			h.click(h.App.S.WebSocket.Connect)
			s := h.App.websocketTab(tab)
			t.Cleanup(s.disconnect)
			h.waitFor("digest outcome", func() bool { return !s.connecting && s.handshake.StatusCode != 0 })
			if attempts.Load() != 2 {
				t.Fatalf("digest attempted %d handshakes, want exactly 2", attempts.Load())
			}
			first, second := <-observed, <-observed
			if first != "" || !strings.HasPrefix(second, "Digest ") || !strings.Contains(second, `uri="/stream?q=1"`) || !strings.Contains(second, "nc=00000001") || !strings.Contains(second, `username="user"`) {
				t.Fatalf("digest headers = %q then %q", first, second)
			}
			if accept && (s.conn == nil || s.handshake.StatusCode != 101) || !accept && (s.conn != nil || s.handshake.StatusCode != 401 || s.errorText == "") {
				t.Fatalf("digest outcome inconsistent: conn=%v handshake=%+v error=%q", s.conn != nil, s.handshake, s.errorText)
			}
		})
	}
}

func TestWebSocketScriptsAndVariablesExpandOnce(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	observed := make(chan *http.Request, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed <- r.Clone(r.Context())
		websocketServeEcho(t, w, r, http.Header{"X-Handshake": {"scripted"}})
	}))
	defer server.Close()
	h := newHarness(t)
	col, err := h.Svc.Collections.Create("Script variables")
	if err != nil {
		t.Fatal(err)
	}
	// The replacement and trailing braces form a new placeholder only after
	// expansion. A second adapter-side pass would incorrectly resolve inner.
	col.Variables = []model.KV{{Key: "outer", Value: "{{inner"}, {Key: "inner", Value: "must-not-expand"}, {Key: "who", Value: "world"}}
	if err := h.Svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	h.App.newWebSocket(collectionNode{collectionID: col.ID})
	tab := h.App.Active()
	tab.Request.URL = "ws" + strings.TrimPrefix(server.URL, "http") + "/{{path}}"
	tab.Request.Auth = model.Auth{Type: model.AuthBearer, Token: "{{token}}"}
	tab.Request.Params = []model.KV{{Key: "literal", Value: "{{outer}}}}"}}
	tab.Request.Headers = []model.KV{{Key: "X-Literal", Value: "{{outer}}}}"}}
	tab.Request.PreScript = `console.log("pre ran"); pm.variables.set("path", "stream"); pm.variables.set("token", "fresh-token"); pm.request.headers.upsert({key:"X-Pre", value:"ready"});`
	tab.Request.TestScript = `pm.test("handshake", function() {
		pm.response.to.have.status(101);
		pm.expect(pm.response.headers.get("X-Handshake")).to.equal("scripted");
		pm.expect(pm.variables.get("token")).to.equal("fresh-token");
	}); console.log("test ran");`
	collectionsPaint(h)
	h.click(h.App.S.WebSocket.Connect)
	s := h.App.websocketTab(tab)
	t.Cleanup(s.disconnect)
	h.waitFor("scripted connection", func() bool { return s.conn != nil })
	got := <-observed
	if got.URL.Path != "/stream" || got.URL.Query().Get("literal") != "{{inner}}" || got.Header.Get("X-Literal") != "{{inner}}" || got.Header.Get("X-Pre") != "ready" || got.Header.Get("Authorization") != "Bearer fresh-token" {
		t.Fatalf("pre-script/one-pass expansion failed: url=%s headers=%v", got.URL, got.Header)
	}
	if len(tab.Tests) != 1 || !tab.Tests[0].Passed || tab.Tests[0].Name != "handshake" || !slices.Equal(h.App.scriptTab(tab).logs, []string{"pre ran", "test ran"}) {
		t.Fatalf("handshake scripts failed: tests=%+v logs=%v", tab.Tests, h.App.scriptTab(tab).logs)
	}
	if !strings.HasSuffix(tab.Request.URL, "/{{path}}") || tab.Request.Auth.Token != "{{token}}" || len(tab.Request.Headers) != 1 {
		t.Fatal("runtime script edits leaked into request draft")
	}
	h.typeInto(h.App.S.WebSocket.Message, "{{outer}}}} / {{who}}")
	collectionsOption(h, h.App.S.WebSocket.Send)
	h.waitFor("expanded message", func() bool { return len(websocketFrames(s)) == 2 })
	frames := websocketFrames(s)
	if frames[0].text != "{{inner}} / world" || frames[1].text != frames[0].text || s.message != "{{outer}}}} / {{who}}" || len(tab.Tests) != 1 || len(h.App.scriptTab(tab).logs) != 2 {
		t.Fatal("message expansion recursed, changed draft or reran handshake scripts")
	}
	s.response = 3
	collectionsPaint(h)
	if !h.shows("handshake") || !h.shows("1/1") {
		t.Fatal("WS lower Tests tab did not display handshake assertions")
	}
}

func TestWebSocketPreScriptFailurePreventsHandshake(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	h := newHarness(t)
	h.App.newWebSocket(collectionNode{})
	tab := h.App.Active()
	tab.Request.URL = "ws" + strings.TrimPrefix(server.URL, "http")
	tab.Request.PreScript = `console.log("before failure"); throw new Error("pre aborted");`
	tab.Request.TestScript = `console.log("must not run");`
	collectionsPaint(h)
	h.click(h.App.S.WebSocket.Connect)
	s := h.App.websocketTab(tab)
	h.waitFor("pre-script rejection", func() bool { return !s.connecting && s.errorText != "" })
	if attempts.Load() != 0 || s.conn != nil || s.handshake.StatusCode != 0 || s.errorText != h.App.S.Scripts.PreScriptError || len(tab.Tests) != 1 || tab.Tests[0].Passed || tab.Tests[0].Name != h.App.S.Scripts.PreScriptError || !strings.Contains(tab.Tests[0].Error, "pre aborted") {
		t.Fatalf("pre-script failure did not abort handshake: error=%q tests=%+v attempts=%d", s.errorText, tab.Tests, attempts.Load())
	}
	if !slices.Equal(h.App.scriptTab(tab).logs, []string{"before failure"}) {
		t.Fatal("pre-script logs lost or test script ran after failure")
	}
}

func TestWebSocketScriptSendRequestUsesHTTPService(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	server := websocketEchoServer(t)
	h := newHarness(t)
	requests := make(chan model.Request, 1)
	h.Svc.Requests.(*fake.Requests).Fn = func(_ context.Context, req model.Request) (model.Response, error) {
		requests <- req
		return model.Response{StatusCode: 200, Status: "200 OK", Body: []byte(`{"token":"subrequest-token"}`)}, nil
	}
	h.App.newWebSocket(collectionNode{})
	tab := h.App.Active()
	tab.Request.URL = "ws" + strings.TrimPrefix(server.URL, "http")
	tab.Request.Auth = model.Auth{Type: model.AuthBearer, Token: "{{token}}"}
	tab.Request.PreScript = fmt.Sprintf(`pm.sendRequest(%q, function(err, response) { if (err) { throw err; } pm.variables.set("token", response.json().token); });`, server.URL+"/bootstrap")
	collectionsPaint(h)
	h.click(h.App.S.WebSocket.Connect)
	s := h.App.websocketTab(tab)
	t.Cleanup(s.disconnect)
	h.waitFor("HTTP subrequest then WS", func() bool { return s.conn != nil || s.errorText != "" })
	if s.conn == nil {
		t.Fatalf("pm.sendRequest failed: %s", s.errorText)
	}
	select {
	case req := <-requests:
		if req.Method != model.MethodGet || req.URL != server.URL+"/bootstrap" {
			t.Fatalf("HTTP subrequest routed as WS: %+v", req)
		}
	default:
		t.Fatal("script HTTP subrequest bypassed RequestService")
	}
	if s.handshake.RequestHeaders.Get("Authorization") != "Bearer subrequest-token" {
		t.Fatal("HTTP subrequest result not available to WS handshake")
	}
}

func TestWebSocketLanguagesThemesAndNarrowWorkbenchHits(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, mode := range []string{"light", "dark"} {
			for _, size := range [][2]int{{1280, 800}, {960, 600}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", lang, mode, size[0], size[1]), func(t *testing.T) {
					h := newHarness(t)
					settings := h.Svc.Settings.Get()
					settings.Language, settings.Theme = lang, mode
					h.App.ApplySettings(settings)
					h.App.newWebSocket(collectionNode{})
					collectionsPaint(h)
					s := h.App.websocketTab(h.App.Active())
					if s.section != requestBody || s.clearAfter || h.App.Dark() != (mode == "dark") {
						t.Fatal("WS initial section/default/theme incorrect")
					}
					for _, section := range []requestSection{requestBody, requestSettings, requestScripts} {
						s.section = section
						if err := h.D.Resize(size[0], size[1]); err != nil {
							t.Fatal(err)
						}
						labels := []string{h.App.S.WebSocket.URL, h.App.S.WebSocket.Connect, h.App.S.WebSocket.Save, h.App.S.WebSocket.Messages}
						if section == requestBody {
							labels = append(labels, h.App.S.WebSocket.Message, h.App.S.WebSocket.Hex, h.App.S.WebSocket.Send, h.App.S.WebSocket.StartRepeat, h.App.S.WebSocket.ClearAfterSend)
						} else if section == requestSettings {
							labels = append(labels, h.App.S.Request.PingInterval)
						} else {
							labels = append(labels, h.App.S.Scripts.PreRequest, h.App.S.Scripts.Tests)
						}
						for _, label := range labels {
							var found bool
							for _, hit := range h.D.Snapshot().Hits {
								if hit.Label != label || hit.Container {
									continue
								}
								b := hit.Bounds
								if b.Width <= 0 || b.Height <= 0 || b.X < RailWidth || b.Y < TitlebarHeight || b.X+b.Width > float32(size[0])+1 || b.Y+b.Height > float32(size[1])+1 {
									t.Errorf("section %v hit %q outside workbench: %+v", section, label, b)
								}
								if label == h.App.S.WebSocket.Message && !hit.Multiline {
									t.Error("message editor hit is not multiline")
								}
								found = true
								break
							}
							if !found {
								t.Errorf("section %v missing hit %q", section, label)
							}
						}
					}
				})
			}
		}
	}
}

func websocketShowsHint(h *harness, text string) bool {
	// Wrap can paint a long localized hint as several lines. Its opening
	// clause remains visible without depending on the wrapping width.
	prefix := strings.Split(strings.Split(text, ":")[0], "：")[0]
	return h.shows(prefix)
}

func websocketRequestSection(h *harness, section requestSection) {
	h.t.Helper()
	label := h.App.requestSectionLabel(section)
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role == gfx.RoleTab && strings.HasPrefix(hit.Label, label) && hit.Bounds.Y < 300 {
			b := hit.Bounds
			if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				h.t.Fatal(err)
			}
			if h.App.websocketTab(h.App.Active()).section != section {
				h.t.Fatalf("request section click did not select %v", section)
			}
			return
		}
	}
	h.t.Fatalf("request section %q missing", label)
}

// Observe effects on the Driver's UI thread over several timer intervals.
func websocketObserve(h *harness, duration time.Duration) {
	h.t.Helper()
	deadline := time.NewTimer(duration)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			h.pump()
			return
		case <-h.D.Wakes():
			h.pump()
		case <-time.After(10 * time.Millisecond):
			h.pump()
		}
	}
}

func websocketButtonDisabled(h *harness, label string) bool {
	h.t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label {
			return hit.Disabled
		}
	}
	h.t.Fatalf("button %q missing", label)
	return false
}

// websocketFrames returns the message log without the connection status rows.
func websocketFrames(s *websocketTab) []websocketMessage {
	return slices.DeleteFunc(slices.Clone(s.log), func(message websocketMessage) bool { return message.kind == websocketStatus })
}

func websocketConnectedHarness(t *testing.T, serverURL string, lang i18n.Lang) (*harness, *websocketTab) {
	t.Helper()
	h := newHarness(t)
	settings := h.Svc.Settings.Get()
	settings.Language = string(lang)
	h.App.ApplySettings(settings)
	h.App.newWebSocket(collectionNode{})
	collectionsPaint(h)
	h.typeInto(h.App.S.WebSocket.URL, "ws"+strings.TrimPrefix(serverURL, "http"))
	h.click(h.App.S.WebSocket.Connect)
	s := h.App.websocketTab(h.App.Active())
	h.waitFor("connection", func() bool { return s.conn != nil })
	t.Cleanup(s.disconnect)
	return h, s
}

// Echo small data frames with their original opcode and answer heartbeat pings.
func websocketEchoServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websocketServeEcho(t, w, r, nil)
	}))
	t.Cleanup(server.Close)
	return server
}

func websocketServeEcho(t *testing.T, w http.ResponseWriter, r *http.Request, headers http.Header) {
	t.Helper()
	conn, rw, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Error(err)
		return
	}
	defer conn.Close()
	hash := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(hash[:]) + "\r\n")
	_ = headers.Write(rw)
	_, _ = rw.WriteString("\r\n")
	_ = rw.Flush()
	for {
		var head [2]byte
		if _, err := io.ReadFull(rw, head[:]); err != nil {
			return
		}
		opcode, length := head[0]&15, int(head[1]&127)
		if opcode == 8 {
			return
		}
		if length >= 126 || head[1]&128 == 0 {
			t.Error("test peer expects a small masked frame")
			return
		}
		var mask [4]byte
		if _, err := io.ReadFull(rw, mask[:]); err != nil {
			return
		}
		data := make([]byte, length)
		if _, err := io.ReadFull(rw, data); err != nil {
			return
		}
		for i := range data {
			data[i] ^= mask[i%4]
		}
		if opcode == 9 {
			opcode = 10
		}
		_, _ = rw.Write(append([]byte{0x80 | opcode, byte(length)}, data...))
		_ = rw.Flush()
	}
}

type websocketTestWriteConn struct {
	net.Conn
	started    chan struct{}
	release    <-chan struct{}
	err        error
	once       sync.Once
	writes     atomic.Int32
	afterWrite bool
}

func (c *websocketTestWriteConn) Write(data []byte) (int, error) {
	c.writes.Add(1)
	if c.afterWrite {
		n, err := c.Conn.Write(data)
		c.once.Do(func() { close(c.started) })
		<-c.release
		return n, err
	}
	c.once.Do(func() { close(c.started) })
	<-c.release
	if c.err != nil {
		return 0, c.err
	}
	return c.Conn.Write(data)
}
