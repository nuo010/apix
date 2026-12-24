package netproxy

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestResolveProxyRules(t *testing.T) {
	target := &url.URL{Scheme: "wss", Host: "api.example.com:443"}
	cases := []struct {
		raw, noProxy string
		want         string
	}{
		{"", "", ""},
		{"direct", "api.example.com", ""},
		{"none", "", ""},
		{"http://proxy.test:8080", "api.example.com", ""},
		{"http://proxy.test:8080", "other.test", "http://proxy.test:8080"},
		{"socks5://proxy.test", "", "socks5://proxy.test:1080"},
	}
	for _, tc := range cases {
		got, err := Resolve(tc.raw, tc.noProxy, target)
		if err != nil {
			t.Fatalf("%q: %v", tc.raw, err)
		}
		if (got == nil) != (tc.want == "") || (got != nil && got.String() != tc.want) {
			t.Fatalf("Resolve(%q, %q) = %v, want %q", tc.raw, tc.noProxy, got, tc.want)
		}
	}
	if _, err := Resolve("ftp://proxy.test", "", target); err == nil {
		t.Fatal("unsupported proxy scheme accepted")
	}
}

func TestBypassMatchesHostsPortsAndCIDRs(t *testing.T) {
	if !Bypass("api.example.com", "", "*.invalid, .example.com") {
		t.Fatal("dot-domain rule did not match")
	}
	if !Bypass("127.0.0.1", "8080", "127.0.0.0/8, 10.0.0.0/8") {
		t.Fatal("CIDR rule did not match")
	}
	if Bypass("api.example.com", "8443", "api.example.com:9443") {
		t.Fatal("port-specific rule matched the wrong port")
	}
	if !Bypass("anything.test", "", "*") {
		t.Fatal("wildcard rule did not match")
	}
}

func TestDialContextTunnelsThroughConnectProxy(t *testing.T) {
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	go func() {
		conn, err := target.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.Copy(conn, conn)
	}()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT required", http.StatusMethodNotAllowed)
			return
		}
		upstream, err := net.Dial("tcp", r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
		downstream, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			upstream.Close()
			return
		}
		forward := func(dst, src net.Conn, r *bufio.Reader) {
			_, _ = io.Copy(dst, r)
			_ = dst.Close()
		}
		go forward(upstream, downstream, buf.Reader)
		forward(downstream, upstream, bufio.NewReader(upstream))
	}))
	defer proxy.Close()
	proxyURL, _ := url.Parse(proxy.URL)

	conn, err := DialContext(context.Background(), proxyURL, nil, target.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("tunneled echo = %q, %v", buf, err)
	}
}

func TestResolveRejectsEmptyProxyHost(t *testing.T) {
	if _, err := Resolve("http://", "", nil); err == nil || !strings.Contains(err.Error(), "missing host") {
		t.Fatalf("empty proxy host error = %v", err)
	}
}
