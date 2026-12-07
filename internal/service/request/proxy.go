package request

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// configureProxy applies proxyURL and noProxy bypass rules to a cloned *http.Transport.
// Supports http://, https://, socks5://, socks5h://, and "direct"/"none".
func configureProxy(tr *http.Transport, proxyRaw, noProxy string) error {
	proxyRaw = strings.TrimSpace(proxyRaw)
	if proxyRaw == "" || strings.EqualFold(proxyRaw, "direct") || strings.EqualFold(proxyRaw, "none") {
		if strings.EqualFold(proxyRaw, "direct") || strings.EqualFold(proxyRaw, "none") {
			tr.Proxy = nil
		}
		return nil
	}
	u, err := url.Parse(proxyRaw)
	if err != nil {
		return fmt.Errorf("invalid proxy URL %q: %w", proxyRaw, err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https":
		if u.Host == "" {
			return fmt.Errorf("invalid proxy URL %q: missing host", proxyRaw)
		}
		tr.Proxy = func(req *http.Request) (*url.URL, error) {
			if shouldBypassProxy(req.URL.Hostname(), req.URL.Port(), noProxy) {
				return nil, nil
			}
			return u, nil
		}
		return nil
	case "socks5", "socks5h":
		if u.Host == "" {
			return fmt.Errorf("invalid SOCKS5 proxy URL %q: missing host", proxyRaw)
		}
		proxyAddr := u.Host
		if _, _, err := net.SplitHostPort(proxyAddr); err != nil {
			proxyAddr = net.JoinHostPort(u.Hostname(), "1080")
		}
		var username, password string
		if u.User != nil {
			username = u.User.Username()
			password, _ = u.User.Password()
		}
		baseDialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		tr.Proxy = nil
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, _ := net.SplitHostPort(addr)
			if shouldBypassProxy(host, port, noProxy) {
				return baseDialer.DialContext(ctx, network, addr)
			}
			return dialSOCKS5(ctx, baseDialer, proxyAddr, username, password, addr)
		}
		return nil
	default:
		return fmt.Errorf("unsupported proxy scheme %q (use http, https, or socks5)", u.Scheme)
	}
}

// shouldBypassProxy reports whether host[:port] matches any comma-separated rule in noProxy.
func shouldBypassProxy(host, port, noProxy string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "" || strings.TrimSpace(noProxy) == "" {
		return false
	}
	ip := net.ParseIP(host)
	for raw := range strings.SplitSeq(noProxy, ",") {
		rule := strings.TrimSpace(strings.ToLower(raw))
		if rule == "" {
			continue
		}
		if rule == "*" {
			return true
		}
		if ip != nil && strings.Contains(rule, "/") {
			if _, cidr, err := net.ParseCIDR(rule); err == nil && cidr.Contains(ip) {
				return true
			}
		}
		ruleHost, rulePort := rule, ""
		if h, p, err := net.SplitHostPort(rule); err == nil {
			ruleHost, rulePort = h, p
		}
		if rulePort != "" && port != "" && rulePort != port {
			continue
		}
		if ruleHost == host {
			return true
		}
		if strings.HasPrefix(ruleHost, ".") {
			if strings.HasSuffix(host, ruleHost) || host == ruleHost[1:] {
				return true
			}
		} else if strings.HasSuffix(host, "."+ruleHost) {
			return true
		}
	}
	return false
}

// dialSOCKS5 establishes a TCP tunnel through an RFC 1928 SOCKS5 proxy (with
// optional RFC 1929 username/password authentication).
func dialSOCKS5(ctx context.Context, dialer *net.Dialer, proxyAddr, username, password, targetAddr string) (net.Conn, error) {
	conn, err := dialer.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("socks5 dial proxy %s: %w", proxyAddr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
		defer func() { _ = conn.SetDeadline(time.Time{}) }()
	}

	// Greeting: version 5 + supported auth methods.
	methods := []byte{0x00} // no auth
	if username != "" {
		methods = []byte{0x00, 0x02} // no auth or username/password
	}
	greeting := append([]byte{0x05, byte(len(methods))}, methods...)
	if _, err := conn.Write(greeting); err != nil {
		conn.Close()
		return nil, fmt.Errorf("socks5 greeting write: %w", err)
	}
	var resp [2]byte
	if _, err := io.ReadFull(conn, resp[:]); err != nil {
		conn.Close()
		return nil, fmt.Errorf("socks5 greeting read: %w", err)
	}
	if resp[0] != 0x05 {
		conn.Close()
		return nil, fmt.Errorf("socks5 unexpected version %d", resp[0])
	}
	switch resp[1] {
	case 0x00:
		// No authentication required.
	case 0x02:
		if len(username) > 255 || len(password) > 255 {
			conn.Close()
			return nil, errors.New("socks5 credentials too long")
		}
		authBuf := make([]byte, 0, 3+len(username)+len(password))
		authBuf = append(authBuf, 0x01, byte(len(username)))
		authBuf = append(authBuf, username...)
		authBuf = append(authBuf, byte(len(password)))
		authBuf = append(authBuf, password...)
		if _, err := conn.Write(authBuf); err != nil {
			conn.Close()
			return nil, fmt.Errorf("socks5 auth write: %w", err)
		}
		var authResp [2]byte
		if _, err := io.ReadFull(conn, authResp[:]); err != nil {
			conn.Close()
			return nil, fmt.Errorf("socks5 auth read: %w", err)
		}
		if authResp[1] != 0x00 {
			conn.Close()
			return nil, errors.New("socks5 authentication failed")
		}
	default:
		conn.Close()
		return nil, fmt.Errorf("socks5 unsupported auth method 0x%02x", resp[1])
	}

	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("socks5 invalid target %q: %w", targetAddr, err)
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum < 1 || portNum > 65535 {
		conn.Close()
		return nil, fmt.Errorf("socks5 invalid port %q", portStr)
	}

	req := []byte{0x05, 0x01, 0x00} // VER=5, CMD=CONNECT, RSV=0
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append(req, 0x01)
			req = append(req, ip4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			conn.Close()
			return nil, errors.New("socks5 target hostname too long")
		}
		req = append(req, 0x03, byte(len(host)))
		req = append(req, host...)
	}
	var portBytes [2]byte
	binary.BigEndian.PutUint16(portBytes[:], uint16(portNum))
	req = append(req, portBytes[:]...)

	if _, err := conn.Write(req); err != nil {
		conn.Close()
		return nil, fmt.Errorf("socks5 connect write: %w", err)
	}
	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		conn.Close()
		return nil, fmt.Errorf("socks5 connect read: %w", err)
	}
	if hdr[0] != 0x05 || hdr[1] != 0x00 {
		conn.Close()
		return nil, fmt.Errorf("socks5 connect rejected with reply code 0x%02x", hdr[1])
	}
	var discardLen int
	switch hdr[3] {
	case 0x01:
		discardLen = 4 + 2
	case 0x04:
		discardLen = 16 + 2
	case 0x03:
		var dlen [1]byte
		if _, err := io.ReadFull(conn, dlen[:]); err != nil {
			conn.Close()
			return nil, fmt.Errorf("socks5 reply domain len: %w", err)
		}
		discardLen = int(dlen[0]) + 2
	default:
		conn.Close()
		return nil, fmt.Errorf("socks5 unknown address type 0x%02x", hdr[3])
	}
	if _, err := io.CopyN(io.Discard, conn, int64(discardLen)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("socks5 reply read: %w", err)
	}
	return conn, nil
}
