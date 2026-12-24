package request

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apix/apix/internal/cookies"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/mtls"
)

func TestHTTPProxyAndNoProxyBypass(t *testing.T) {
	var proxyHits atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("via-proxy:" + r.URL.String()))
	}))
	defer proxy.Close()

	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("direct"))
	}))
	defer direct.Close()

	svc := New()
	req := model.NewRequest("p1")
	req.URL = direct.URL + "/hello"
	req.Options.ProxyURL = proxy.URL
	req.Options.HTTPVersion = model.HTTPVersion11

	resp, err := svc.Send(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if proxyHits.Load() != 1 || !strings.HasPrefix(string(resp.Body), "via-proxy:") {
		t.Fatalf("proxy not used: hits=%d body=%q", proxyHits.Load(), string(resp.Body))
	}

	// Bypass with NoProxy matching loopback.
	req.Options.NoProxy = "127.0.0.1,localhost"
	resp, err = svc.Send(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "direct" || proxyHits.Load() != 1 {
		t.Fatalf("noProxy did not bypass: hits=%d body=%q", proxyHits.Load(), string(resp.Body))
	}
}

func TestSOCKS5ProxyDial(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("socks-ok"))
	}))
	defer target.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var handled atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handleMinimalSOCKS5(c, &handled)
		}
	}()

	svc := New()
	req := model.NewRequest("s5")
	req.URL = target.URL
	req.Options.ProxyURL = "socks5://" + ln.Addr().String()

	resp, err := svc.Send(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "socks-ok" || handled.Load() == 0 {
		t.Fatalf("socks5 failed: body=%q handled=%d", string(resp.Body), handled.Load())
	}
}

func handleMinimalSOCKS5(c net.Conn, counter *atomic.Int32) {
	defer c.Close()
	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return
	}
	_, _ = c.Write([]byte{0x05, 0x00})

	var req [4]byte
	if _, err := io.ReadFull(c, req[:]); err != nil {
		return
	}
	var host string
	switch req[3] {
	case 0x01:
		var ip [4]byte
		if _, err := io.ReadFull(c, ip[:]); err != nil {
			return
		}
		host = net.IP(ip[:]).String()
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return
		}
		buf := make([]byte, l[0])
		if _, err := io.ReadFull(c, buf); err != nil {
			return
		}
		host = string(buf)
	default:
		return
	}
	var pb [2]byte
	if _, err := io.ReadFull(c, pb[:]); err != nil {
		return
	}
	port := binary.BigEndian.Uint16(pb[:])
	dst, err := net.Dial("tcp", net.JoinHostPort(host, strings.TrimSpace(strconvItoa(int(port)))))
	if err != nil {
		return
	}
	defer dst.Close()
	counter.Add(1)
	_, _ = c.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})
	go func() { _, _ = io.Copy(dst, c) }()
	_, _ = io.Copy(c, dst)
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestMTLSClientCertificate(t *testing.T) {
	// Generate a self-signed client cert and require it on httptest.NewTLSServer.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(42),
		Subject:      pkix.Name{CommonName: "apix-mtls-client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))

	clientPool := x509.NewCertPool()
	clientPool.AddCert(cert)

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("mtls:" + r.TLS.PeerCertificates[0].Subject.CommonName))
	}))
	srv.TLS = &tls.Config{
		ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs:  clientPool,
	}
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	svc := New()
	req := model.NewRequest("mtls1")
	req.URL = srv.URL
	req.Options.VerifyTLS = model.ToggleOff
	req.Options.HTTPVersion = model.HTTPVersion2

	// Without client cert -> TLS handshake fails.
	if _, err := svc.Send(context.Background(), req, nil); err == nil {
		t.Fatal("expected mTLS failure without client certificate")
	}

	// With matching client cert -> succeeds and server sees CN.
	certs := []mtls.CertEntry{{
		ID:      "c1",
		Host:    u.Hostname(),
		Port:    u.Port(),
		CertPEM: certPEM,
		KeyPEM:  keyPEM,
		Enabled: true,
	}}
	ctx := WithClientCerts(context.Background(), certs)
	resp, err := svc.Send(ctx, req, nil)
	if err != nil {
		t.Fatalf("mTLS send failed: %v", err)
	}
	if resp.Proto != "HTTP/2.0" || string(resp.Body) != "mtls:apix-mtls-client" {
		t.Fatalf("mTLS protocol = %q, body = %q", resp.Proto, resp.Body)
	}
}

func TestTLSConnFactsCarryCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	svc := New()
	req := model.NewRequest("tlsfacts")
	req.URL = srv.URL
	req.Options.VerifyTLS = model.ToggleOff
	resp, err := svc.Send(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("TLS send failed: %v", err)
	}
	leaf := srv.Certificate()
	conn := resp.Conn
	if conn.TLSVersion == "" || conn.TLSCipher == "" || conn.LocalAddr == "" || conn.RemoteAddr == "" {
		t.Fatalf("missing TLS facts: %+v", conn)
	}
	if conn.CertCN != leaf.Subject.CommonName || conn.CertIssuer != leaf.Issuer.String() || !conn.CertNotAfter.Equal(leaf.NotAfter) {
		t.Fatalf("certificate facts = %+v, want CN %q issuer %q expiry %v", conn, leaf.Subject.CommonName, leaf.Issuer.String(), leaf.NotAfter)
	}
	reused, err := svc.Send(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("reused send failed: %v", err)
	}
	if !reused.Conn.Reused || reused.Conn.TLSVersion == "" || reused.Conn.CertCN != leaf.Subject.CommonName || !reused.Conn.CertNotAfter.Equal(leaf.NotAfter) {
		t.Fatalf("reused connection lost TLS facts: %+v", reused.Conn)
	}
}

func TestPersistentCookieJarTransport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "xyz", Path: "/"})
			w.WriteHeader(http.StatusOK)
			return
		}
		c, err := r.Cookie("session")
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("cookie:" + c.Value))
	}))
	defer srv.Close()

	jar := cookies.NewMemory()
	ctx := WithPersistentCookieJar(context.Background(), jar)
	svc := New()

	loginReq := model.NewRequest("l")
	loginReq.URL = srv.URL + "/login"
	if _, err := svc.Send(ctx, loginReq, nil); err != nil {
		t.Fatal(err)
	}

	checkReq := model.NewRequest("c")
	checkReq.URL = srv.URL + "/profile"
	resp, err := svc.Send(ctx, checkReq, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || string(resp.Body) != "cookie:xyz" {
		t.Fatalf("persistent cookie failed: status=%d body=%q", resp.StatusCode, string(resp.Body))
	}
}

func newTestClientCert(t *testing.T, serial int64, cn string) (certPEM, keyPEM string, parsed *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})), parsed
}

func TestMTLSRedirectPresentsTargetHostCertificate(t *testing.T) {
	certA, keyA, _ := newTestClientCert(t, 101, "client-a")
	certB, keyB, parsedB := newTestClientCert(t, 102, "client-b")
	poolB := x509.NewCertPool()
	poolB.AddCert(parsedB)

	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("b:" + r.TLS.PeerCertificates[0].Subject.CommonName))
	}))
	target.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: poolB}
	target.StartTLS()
	defer target.Close()
	entry := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer entry.Close()

	entryURL, _ := url.Parse(entry.URL)
	targetURL, _ := url.Parse(target.URL)
	certs := []mtls.CertEntry{
		{ID: "a", Host: entryURL.Hostname(), Port: entryURL.Port(), CertPEM: certA, KeyPEM: keyA, Enabled: true},
		{ID: "b", Host: targetURL.Hostname(), Port: targetURL.Port(), CertPEM: certB, KeyPEM: keyB, Enabled: true},
	}
	req := model.NewRequest("mtls-redirect")
	req.URL = entry.URL
	req.Options.VerifyTLS = model.ToggleOff
	resp, err := New().Send(WithClientCerts(context.Background(), certs), req, nil)
	if err != nil {
		t.Fatalf("redirected mTLS send failed: %v", err)
	}
	if string(resp.Body) != "b:client-b" {
		t.Fatalf("redirected host saw certificate %q, want client-b", resp.Body)
	}
}

func TestCaptureNetlogToggleControlsDiagnostics(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	svc := New()
	req := model.NewRequest("capture")
	req.URL = srv.URL
	req.Options.CaptureNetlog = model.ToggleOff
	resp, err := svc.Send(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Timeline) != 0 || len(resp.Redirects) != 0 || resp.Conn.RemoteAddr != "" || resp.Conn.TLSVersion != "" || resp.Conn.CertCN != "" {
		t.Fatalf("capture off kept diagnostics: timeline=%d redirects=%d conn=%+v", len(resp.Timeline), len(resp.Redirects), resp.Conn)
	}
	req.Options.CaptureNetlog = model.ToggleOn
	resp, err = svc.Send(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Timeline) == 0 {
		t.Fatal("capture on omitted the phase timeline")
	}
}

func TestUnmatchedClientCertKeepsTLSVerificationOption(t *testing.T) {
	certPEM, keyPEM, _ := newTestClientCert(t, 201, "client-other")
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	req := model.NewRequest("cert-other-host")
	req.URL = srv.URL
	req.Options.VerifyTLS = model.ToggleOff
	req.Options.HTTPVersion = model.HTTPVersion2
	certs := []mtls.CertEntry{{ID: "other", Host: "other.test", Port: "443", CertPEM: certPEM, KeyPEM: keyPEM, Enabled: true}}
	resp, err := New().Send(WithClientCerts(context.Background(), certs), req, nil)
	if err != nil {
		t.Fatalf("an unrelated stored certificate broke TLS options: %v", err)
	}
	if string(resp.Body) != "ok" || resp.Proto != "HTTP/2.0" {
		t.Fatalf("response = %q proto %q, want ok over HTTP/2", resp.Body, resp.Proto)
	}
}

func newTestCertChain(t *testing.T) (leafPEM, keyPEM string, root *x509.Certificate) {
	t.Helper()
	serial := int64(300)
	issue := func(cn string, parent *x509.Certificate, parentKey *ecdsa.PrivateKey, clientAuth bool) (*x509.Certificate, *ecdsa.PrivateKey, []byte) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{
			SerialNumber:          big.NewInt(serial),
			Subject:               pkix.Name{CommonName: cn},
			NotBefore:             time.Now().Add(-time.Hour),
			NotAfter:              time.Now().Add(time.Hour),
			KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
			BasicConstraintsValid: true,
		}
		serial++
		if !clientAuth {
			tmpl.IsCA = true
		} else {
			tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		}
		parentCert, signer := tmpl, key
		if parent != nil {
			parentCert, signer = parent, parentKey
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, parentCert, &key.PublicKey, signer)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return parsed, key, der
	}
	rootCert, rootKey, _ := issue("apix-root-ca", nil, nil, false)
	interCert, interKey, _ := issue("apix-intermediate-ca", rootCert, rootKey, false)
	_, leafKey, leafDER := issue("client-chain", interCert, interKey, true)
	interDER := interCert.Raw
	keyDER, _ := x509.MarshalECPrivateKey(leafKey)
	leafPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})) +
		string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: interDER}))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return leafPEM, keyPEM, rootCert
}

func TestMTLSRedirectMatchesIntermediateCAChain(t *testing.T) {
	leafPEM, keyPEM, rootCert := newTestCertChain(t)
	unrelatedCert, unrelatedKey, _ := newTestClientCert(t, 301, "client-unrelated")
	rootPool := x509.NewCertPool()
	rootPool.AddCert(rootCert)

	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("chain:" + r.TLS.PeerCertificates[0].Subject.CommonName))
	}))
	target.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: rootPool}
	target.StartTLS()
	defer target.Close()
	entry := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer entry.Close()

	entryURL, _ := url.Parse(entry.URL)
	targetURL, _ := url.Parse(target.URL)
	certs := []mtls.CertEntry{
		{ID: "entry", Host: entryURL.Hostname(), Port: entryURL.Port(), CertPEM: unrelatedCert, KeyPEM: unrelatedKey, Enabled: true},
		{ID: "target", Host: targetURL.Hostname(), Port: targetURL.Port(), CertPEM: leafPEM, KeyPEM: keyPEM, Enabled: true},
	}
	req := model.NewRequest("mtls-chain")
	req.URL = entry.URL
	req.Options.VerifyTLS = model.ToggleOff
	resp, err := New().Send(WithClientCerts(context.Background(), certs), req, nil)
	if err != nil {
		t.Fatalf("intermediate CA redirect failed: %v", err)
	}
	if string(resp.Body) != "chain:client-chain" {
		t.Fatalf("redirected host saw %q, want the chain certificate", resp.Body)
	}
}
