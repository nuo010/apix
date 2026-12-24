// Package netproxy resolves proxy settings and dials TCP targets through HTTP,
// HTTPS (CONNECT) or SOCKS5 proxies for clients that do not use net/http.
package netproxy

import (
	"bufio"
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

// Resolve returns the proxy to use for target, or nil for a direct connection.
// "direct" and "none" disable the proxy. Only http, https and socks5 schemes
// are accepted; an empty raw value means no proxy.
func Resolve(raw, noProxy string, target *url.URL) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "direct") || strings.EqualFold(raw, "none") {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy URL %q: %w", raw, err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return nil, fmt.Errorf("invalid proxy URL %q: missing host", raw)
		}
	case "socks5", "socks5h":
		if u.Host == "" {
			return nil, fmt.Errorf("invalid SOCKS5 proxy URL %q: missing host", raw)
		}
		if _, _, err := net.SplitHostPort(u.Host); err != nil {
			u.Host = net.JoinHostPort(u.Hostname(), "1080")
		}
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q (use http, https, or socks5)", u.Scheme)
	}
	if target != nil && Bypass(target.Hostname(), target.Port(), noProxy) {
		return nil, nil
	}
	return u, nil
}

// Bypass reports whether host[:port] matches any comma-separated noProxy rule.
func Bypass(host, port, noProxy string) bool {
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

// DialContext connects to target ("host:port"), tunnelling through proxy when
// it is not nil.
func DialContext(ctx context.Context, proxy *url.URL, dialer *net.Dialer, target string) (net.Conn, error) {
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	}
	if proxy == nil {
		return dialer.DialContext(ctx, "tcp", target)
	}
	switch strings.ToLower(proxy.Scheme) {
	case "socks5", "socks5h":
		var username, password string
		if proxy.User != nil {
			username = proxy.User.Username()
			password, _ = proxy.User.Password()
		}
		return dialSOCKS5(ctx, dialer, proxy.Host, username, password, target)
	default:
		return dialConnect(ctx, dialer, proxy, target)
	}
}

func dialConnect(ctx context.Context, dialer *net.Dialer, proxy *url.URL, target string) (net.Conn, error) {
	proxyAddr := proxy.Host
	if _, _, err := net.SplitHostPort(proxyAddr); err != nil {
		port := "80"
		if strings.EqualFold(proxy.Scheme, "https") {
			port = "443"
		}
		proxyAddr = net.JoinHostPort(proxy.Hostname(), port)
	}
	conn, err := dialer.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("dial proxy %s: %w", proxyAddr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
		defer func() { _ = conn.SetDeadline(time.Time{}) }()
	}
	req := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Opaque: target},
		Host:   target,
		Header: make(http.Header),
	}
	if proxy.User != nil {
		password, _ := proxy.User.Password()
		req.SetBasicAuth(proxy.User.Username(), password)
	}
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("proxy CONNECT write: %w", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("proxy CONNECT read: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		conn.Close()
		return nil, fmt.Errorf("proxy CONNECT rejected: %s", resp.Status)
	}
	return conn, nil
}

func dialSOCKS5(ctx context.Context, dialer *net.Dialer, proxyAddr, username, password, targetAddr string) (net.Conn, error) {
	conn, err := dialer.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("socks5 dial proxy %s: %w", proxyAddr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
		defer func() { _ = conn.SetDeadline(time.Time{}) }()
	}

	methods := []byte{0x00}
	if username != "" {
		methods = []byte{0x00, 0x02}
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

	req := []byte{0x05, 0x01, 0x00}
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
