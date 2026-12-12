package websocket

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDialCookiesRespectSchemePathAndStoreResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Cookie"); !strings.Contains(got, "scoped=yes") || strings.Contains(got, "other=") {
			t.Errorf("wrong cookies for plain WS path: %q", got)
		}
		http.SetCookie(w, &http.Cookie{Name: "received", Value: "yes", Path: "/scoped"})
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(server.URL + "/scoped/echo")
	secureURL := *u
	secureURL.Scheme = "https"
	jar.SetCookies(&secureURL, []*http.Cookie{{Name: "scoped", Value: "yes", Path: "/scoped"}, {Name: "secure", Value: "secret", Path: "/", Secure: true}, {Name: "other", Value: "no", Path: "/other"}})
	observed := &websocketTestCookieJar{CookieJar: jar}
	_, err := DialWithOptions(context.Background(), "ws"+strings.TrimPrefix(u.String(), "http"), nil, time.Second, DialOptions{Jar: observed})
	if observed.requestURL != u.String() {
		t.Fatalf("cookie lookup must use the HTTP scheme and actual path: %q", observed.requestURL)
	}
	var rejected *HandshakeError
	if !errors.As(err, &rejected) {
		t.Fatalf("expected HTTP rejection, got %v", err)
	}
	received := false
	for _, cookie := range jar.Cookies(u) {
		received = received || cookie.Name == "received" && cookie.Value == "yes"
	}
	if !received {
		t.Fatal("response cookie not stored at the request path")
	}
}

type websocketTestCookieJar struct {
	http.CookieJar
	requestURL string
}

func (jar *websocketTestCookieJar) Cookies(u *url.URL) []*http.Cookie {
	jar.requestURL = u.String()
	return jar.CookieJar.Cookies(u)
}

func TestDialEchoAndMaskedFrames(t *testing.T) {
	messages := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local" || r.Header.Get("Sec-WebSocket-Version") != "13" {
			t.Errorf("missing handshake headers: %v", r.Header)
		}
		key := r.Header.Get("Sec-WebSocket-Key")
		if _, err := base64.StdEncoding.DecodeString(key); err != nil {
			t.Errorf("invalid nonce: %v", err)
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		hash := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(hash[:]) + "\r\n\r\n")
		_ = rw.Flush()
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		head := make([]byte, 2)
		if _, err := io.ReadFull(rw, head); err != nil {
			t.Error(err)
			return
		}
		if head[0] != 0x81 || head[1]&0x80 == 0 {
			t.Errorf("unmasked or wrong opcode: %x", head)
			return
		}
		n := int(head[1] & 127)
		if n == 126 {
			var size [2]byte
			_, _ = io.ReadFull(rw, size[:])
			n = int(binary.BigEndian.Uint16(size[:]))
		}
		mask := make([]byte, 4)
		_, _ = io.ReadFull(rw, mask)
		data := make([]byte, n)
		_, _ = io.ReadFull(rw, data)
		for i := range data {
			data[i] ^= mask[i%4]
		}
		messages <- string(data)
		// Ping followed by fragmented text tests control frames during reads.
		_, _ = rw.Write([]byte{0x89, 1, 'x', 0x01, 2, 'o', 'k', 0x80, 1, '!'})
		_ = rw.Flush()
		// The client responds to ping with a masked pong.
		if _, err := io.ReadFull(bufio.NewReader(conn), head); err != nil {
			t.Error(err)
		} else if head[0] != 0x8a || head[1]&0x80 == 0 {
			t.Errorf("missing masked pong: %x", head)
		}
	}))
	defer server.Close()
	client, err := Dial(context.Background(), "ws"+strings.TrimPrefix(server.URL, "http")+"/echo", http.Header{"Authorization": {"Bearer local"}}, time.Second, false)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	text := strings.Repeat("a", 130)
	if err := client.WriteText(text); err != nil {
		t.Fatal(err)
	}
	if got := <-messages; got != text {
		t.Fatalf("received %q, want %q", got, text)
	}
	if opcode, data, err := client.ReadMessage(); err != nil || opcode != 1 || string(data) != "ok!" {
		t.Fatalf("fragmented message = %d %q %v", opcode, data, err)
	}
}

func TestDialRejectsInvalidHandshakeAndURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	for _, raw := range []string{"https://example.test", "ws://", "ws" + strings.TrimPrefix(server.URL, "http"), "ws" + strings.TrimPrefix(server.URL, "http") + "/#fragment"} {
		conn, err := Dial(context.Background(), raw, nil, time.Second, false)
		if err == nil {
			conn.Close()
			t.Errorf("accepted %q", raw)
			continue
		}
		var rejected *HandshakeError
		wantRejected := raw == "ws"+strings.TrimPrefix(server.URL, "http")
		if errors.As(err, &rejected) != wantRejected {
			t.Errorf("handshake error for %q = %v, want rejection %v", raw, err, wantRejected)
		}
	}
}

func TestDialHandshakeSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name      string
		userAgent []string
	}{
		{name: "default user agent"},
		{name: "custom user agent", userAgent: []string{"apix-test", "not sent"}},
		{name: "omitted user agent", userAgent: []string{""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := make(chan http.Header, 2)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				headers := r.Header.Clone()
				headers.Set("Host", r.Host)
				requests <- headers
				conn, rw, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Close()
				hash := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
				_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: keep-alive, Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(hash[:]) + "\r\nX-Handshake: first\r\nX-Handshake: second\r\n\r\n")
				// A frame buffered with the upgrade must remain available to ReadMessage.
				_, _ = rw.Write([]byte{0x81, 2, 'o', 'k'})
				_ = rw.Flush()
				_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
				_, _ = io.Copy(io.Discard, rw)
			}))
			defer server.Close()
			rawURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/echo%2Fraw?token=a%2Bb"
			headers := http.Header{
				"Authorization": {"Bearer local"},
				"Cookie":        {"session=local"},
				"X-Request":     {"first", "second"},
			}
			if tc.userAgent != nil {
				headers["User-Agent"] = tc.userAgent
			}
			originalHeaders := headers.Clone()
			started := time.Now()
			client, err := DialWithOptions(context.Background(), rawURL, headers, time.Second, DialOptions{})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			elapsed := time.Since(started)
			handshake := client.Handshake()
			if handshake.URL != rawURL || handshake.StatusCode != 101 || handshake.Status != "101 Switching Protocols" {
				t.Fatalf("unexpected handshake: %+v", handshake)
			}
			if handshake.Duration <= 0 || handshake.Duration > elapsed+time.Millisecond {
				t.Fatalf("handshake duration = %v, elapsed = %v", handshake.Duration, elapsed)
			}
			if got := <-requests; !reflect.DeepEqual(handshake.RequestHeaders, got) {
				t.Fatalf("request snapshot = %v, actual headers = %v", handshake.RequestHeaders, got)
			}
			key := handshake.RequestHeaders.Get("Sec-WebSocket-Key")
			nonce, err := base64.StdEncoding.DecodeString(key)
			if err != nil || len(nonce) != 16 || handshake.RequestHeaders.Get("Upgrade") != "websocket" || handshake.RequestHeaders.Get("Connection") != "Upgrade" || handshake.RequestHeaders.Get("Sec-WebSocket-Version") != "13" {
				t.Fatalf("missing upgrade request headers: %v", handshake.RequestHeaders)
			}
			hash := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
			wantResponse := http.Header{
				"Upgrade":              {"websocket"},
				"Connection":           {"keep-alive, Upgrade"},
				"Sec-Websocket-Accept": {base64.StdEncoding.EncodeToString(hash[:])},
				"X-Handshake":          {"first", "second"},
			}
			if !reflect.DeepEqual(handshake.ResponseHeaders, wantResponse) {
				t.Fatalf("response snapshot = %v, want %v", handshake.ResponseHeaders, wantResponse)
			}
			if !reflect.DeepEqual(headers, originalHeaders) {
				t.Fatalf("Dial mutated input headers: %v", headers)
			}
			original := client.Handshake()
			headers["X-Request"][0] = "input changed"
			handshake.RequestHeaders["X-Request"][0] = "snapshot changed"
			handshake.RequestHeaders.Set("New-Header", "changed")
			delete(handshake.RequestHeaders, "Upgrade")
			handshake.ResponseHeaders["X-Handshake"][0] = "snapshot changed"
			handshake.ResponseHeaders.Set("New-Header", "changed")
			delete(handshake.ResponseHeaders, "Upgrade")
			handshake.URL, handshake.StatusCode, handshake.Status, handshake.Duration = "changed", 0, "changed", 0
			if got := client.Handshake(); !reflect.DeepEqual(got, original) {
				t.Fatalf("snapshot mutation leaked: %+v, want %+v", got, original)
			}
			_ = client.SetReadDeadline(time.Now().Add(time.Second))
			if opcode, data, err := client.ReadMessage(); err != nil || opcode != 1 || string(data) != "ok" {
				t.Fatalf("buffered message = %d %q %v", opcode, data, err)
			}
			if client.LastRead().IsZero() {
				t.Fatal("missing last read timestamp")
			}
			if err := client.Close(); err != nil {
				t.Fatal(err)
			}
			if got := client.Handshake(); !reflect.DeepEqual(got, original) {
				t.Fatal("closing connection changed handshake snapshot")
			}
			select {
			case extra := <-requests:
				t.Fatalf("unexpected extra handshake request: %v", extra)
			default:
			}
		})
	}
}

func TestDialHandshakeRejectedWithoutReadingBody(t *testing.T) {
	requests := make(chan http.Header, 1)
	closed := make(chan error, 1)
	var requestCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount.Add(1)
		headers := r.Header.Clone()
		headers.Set("Host", r.Host)
		requests <- headers
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			closed <- err
			return
		}
		defer conn.Close()
		// Deliberately withhold the declared body: rejection must close immediately.
		_, _ = rw.WriteString("HTTP/1.1 403 Forbidden\r\nContent-Length: 1048576\r\nX-Rejected: first\r\nX-Rejected: second\r\n\r\n")
		_ = rw.Flush()
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, err = io.Copy(io.Discard, rw)
		closed <- err
	}))
	defer server.Close()
	rawURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/denied?token=a%2Bb"
	headers := http.Header{"Authorization": {"Bearer local"}}
	started := time.Now()
	client, err := DialWithOptions(context.Background(), rawURL, headers, 5*time.Second, DialOptions{})
	elapsed := time.Since(started)
	if client != nil || err == nil {
		if client != nil {
			client.Close()
		}
		t.Fatalf("rejection = %v, %v", client, err)
	}
	var rejected *HandshakeError
	if !errors.As(fmt.Errorf("connect: %w", err), &rejected) {
		t.Fatalf("rejection cannot be matched with errors.As: %T %v", err, err)
	}
	if err.Error() != "WebSocket handshake rejected: 403 Forbidden" {
		t.Fatalf("changed rejection text: %v", err)
	}
	handshake := rejected.Handshake
	if handshake.URL != rawURL || handshake.StatusCode != 403 || handshake.Status != "403 Forbidden" || handshake.Duration <= 0 || handshake.Duration > elapsed+time.Millisecond {
		t.Fatalf("unexpected rejection handshake: %+v (elapsed %v)", handshake, elapsed)
	}
	if got := <-requests; !reflect.DeepEqual(handshake.RequestHeaders, got) {
		t.Fatalf("request snapshot = %v, actual headers = %v", handshake.RequestHeaders, got)
	}
	wantResponse := http.Header{"Content-Length": {"1048576"}, "X-Rejected": {"first", "second"}}
	if !reflect.DeepEqual(handshake.ResponseHeaders, wantResponse) {
		t.Fatalf("response snapshot = %v, want %v", handshake.ResponseHeaders, wantResponse)
	}
	headers.Set("Authorization", "changed")
	if handshake.RequestHeaders.Get("Authorization") != "Bearer local" {
		t.Fatal("input headers leaked into rejection snapshot")
	}
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("client did not promptly close the rejected socket: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("client did not close the rejected socket")
	}
	if requestCount.Load() != 1 {
		t.Fatalf("made %d requests, want one", requestCount.Load())
	}
}

func TestDialErrorsWithoutHTTPResponseStayUntyped(t *testing.T) {
	for _, tc := range []struct {
		name     string
		headers  http.Header
		response string
		want     string
	}{
		{name: "reserved header", headers: http.Header{"Upgrade": {"websocket"}}, want: "reserved WebSocket header: Upgrade"},
		{name: "malformed response", response: "not an HTTP response\r\n\r\n"},
		{name: "closed connection"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				conn, rw, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Close()
				_, _ = rw.WriteString(tc.response)
				_ = rw.Flush()
			}))
			defer server.Close()
			client, err := Dial(context.Background(), "ws"+strings.TrimPrefix(server.URL, "http"), tc.headers, time.Second, false)
			if client != nil || err == nil {
				if client != nil {
					client.Close()
				}
				t.Fatalf("unexpected dial result = %v, %v", client, err)
			}
			var rejected *HandshakeError
			if errors.As(err, &rejected) {
				t.Fatalf("non-HTTP failure became a handshake rejection: %v", err)
			}
			if tc.want != "" && err.Error() != tc.want {
				t.Fatalf("error = %q, want %q", err, tc.want)
			}
		})
	}
}

func TestDialRejectsInvalidUpgradeResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Upgrade", "websocket")
		w.Header().Set("Connection", "Upgrade")
		w.Header().Set("Sec-WebSocket-Accept", "invalid")
		w.WriteHeader(http.StatusSwitchingProtocols)
	}))
	defer server.Close()
	client, err := Dial(context.Background(), "ws"+strings.TrimPrefix(server.URL, "http"), nil, time.Second, false)
	if client != nil || err == nil {
		if client != nil {
			client.Close()
		}
		t.Fatalf("invalid upgrade accepted: %v, %v", client, err)
	}
	var rejected *HandshakeError
	if !errors.As(err, &rejected) || rejected.Handshake.StatusCode != 101 || rejected.Handshake.ResponseHeaders.Get("Sec-WebSocket-Accept") != "invalid" {
		t.Fatalf("invalid upgrade missing handshake metadata: %v", err)
	}
	if err.Error() != "WebSocket handshake rejected: 101 Switching Protocols" {
		t.Fatalf("changed invalid-upgrade error: %v", err)
	}
}
