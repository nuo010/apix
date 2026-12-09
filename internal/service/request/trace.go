package request

import (
	"compress/gzip"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptrace"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/apix/apix/internal/model"
)

// sendTrace records redirect responses and the final hop's detailed phases.
// Phase offsets are relative to the entire send's start.
type sendTrace struct {
	base      http.RoundTripper
	start     time.Time
	last      *hopTrace
	capture   bool
	redirects redirectTrace
}

type interval struct {
	kind       model.PhaseKind
	start, end time.Time
}

// httptrace callbacks may run concurrently, including after RoundTrip returns.
type hopTrace struct {
	mu                            sync.Mutex
	dns, connect, tls, send, wait interval
	connects                      map[string]time.Time
	firstByte                     time.Time
	facts                         model.ConnFacts
	request                       model.NetworkRequest
	requestHeaderBytes            int64
	responseHeaderBytes           int64
	gzip                          *gzipResponseBody
}

const networkBodyLimit = 64 << 10

type tracedRequestBody struct {
	io.ReadCloser
	hop     *hopTrace
	capture bool
}

func (body tracedRequestBody) Read(p []byte) (int, error) {
	n, err := body.ReadCloser.Read(p)
	body.hop.mu.Lock()
	r := &body.hop.request
	r.BodyBytes += int64(n)
	if body.capture {
		r.Body = append(r.Body, p[:min(n, networkBodyLimit-len(r.Body))]...)
	}
	body.hop.mu.Unlock()
	return n, err
}

type countedResponseBody struct {
	io.ReadCloser
	bytes int64
}

func (body *countedResponseBody) Read(p []byte) (int, error) {
	n, err := body.ReadCloser.Read(p)
	body.bytes += int64(n)
	return n, err
}

type gzipResponseBody struct {
	*countedResponseBody
	decoder *gzip.Reader
	err     error
}

func (body *gzipResponseBody) Read(p []byte) (int, error) {
	if body.err != nil {
		return 0, body.err
	}
	if body.decoder == nil {
		body.decoder, body.err = gzip.NewReader(body.countedResponseBody)
		if body.err != nil {
			return 0, body.err
		}
	}
	var n int
	n, body.err = body.decoder.Read(p)
	return n, body.err
}

func headerFieldBytes(key, value string) int64 {
	return int64(len(key) + len(value) + len(": \r\n"))
}

func httpHeaderBytes(headers http.Header) int64 {
	var size int64
	for key, values := range headers {
		for _, value := range values {
			size += headerFieldBytes(key, value)
		}
	}
	return size
}

func (s *sendTrace) RoundTrip(req *http.Request) (*http.Response, error) {
	h := &hopTrace{connects: make(map[string]time.Time)}
	s.last = h
	trace := &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.dns = interval{kind: model.PhaseDNS, start: time.Now()}
		},
		DNSDone: func(info httptrace.DNSDoneInfo) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.dns.end = time.Now()
			for _, addr := range info.Addrs {
				h.facts.DNSAddrs = append(h.facts.DNSAddrs, addr.String())
			}
		},
		ConnectStart: func(network, addr string) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.connects[network+"\x00"+addr] = time.Now()
		},
		ConnectDone: func(network, addr string, err error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if err == nil || h.connect.end.IsZero() {
				h.connect = interval{model.PhaseConnect, h.connects[network+"\x00"+addr], time.Now()}
			}
		},
		TLSHandshakeStart: func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.tls = interval{kind: model.PhaseTLS, start: time.Now()}
		},
		TLSHandshakeDone: func(state tls.ConnectionState, _ error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.tls.end = time.Now()
			observeTLS(&h.facts, state)
		},
		GotConn: func(info httptrace.GotConnInfo) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if info.Reused {
				h.dns, h.connect, h.tls = interval{}, interval{}, interval{}
			}
			h.facts.Reused = info.Reused
			if info.Conn != nil {
				h.facts.LocalAddr = info.Conn.LocalAddr().String()
				h.facts.RemoteAddr = info.Conn.RemoteAddr().String()
				// A reused connection skips the handshake callbacks, so read
				// its TLS state from the connection itself.
				if tc, ok := info.Conn.(*tls.Conn); ok {
					observeTLS(&h.facts, tc.ConnectionState())
				}
			}
			h.send = interval{kind: model.PhaseSend, start: time.Now()}
		},
		WroteRequest: func(httptrace.WroteRequestInfo) {
			h.mu.Lock()
			defer h.mu.Unlock()
			now := time.Now()
			h.send.end = now
			h.wait = interval{model.PhaseWait, now, h.firstByte}
		},
		GotFirstResponseByte: func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.firstByte = time.Now()
			h.wait.end = h.firstByte
		},
	}
	method := diagnosticMethod(req.Method)
	s.redirects.lastHadAuth = s.redirects.hasAuth(req.Header)
	if s.capture {
		h.request.Method, h.request.URL = req.Method, req.URL.Redacted()
	}
	trace.WroteHeaderField = func(key string, values []string) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.request.HeadersObserved = true
		for _, value := range values {
			h.requestHeaderBytes += headerFieldBytes(key, value)
			if s.capture {
				h.request.Headers = append(h.request.Headers, model.KV{Key: key, Value: value})
			}
		}
	}
	outbound := req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	if req.Body != nil && req.Body != http.NoBody {
		outbound.Body = tracedRequestBody{ReadCloser: req.Body, hop: h, capture: s.capture}
	}
	transport, standard := s.base.(*http.Transport)
	autoGzip := standard && !transport.DisableCompression && req.Method != http.MethodHead &&
		req.Header.Get("Accept-Encoding") == "" && req.Header.Get("Range") == ""
	if autoGzip {
		// Match the standard transport's negotiation while counting before decompression.
		outbound.Header = req.Header.Clone()
		outbound.Header.Set("Accept-Encoding", "gzip")
	}
	started := time.Now()
	resp, err := s.base.RoundTrip(outbound)
	h.mu.Lock()
	if !h.request.HeadersObserved {
		headers := outbound.Header.Clone()
		headers.Del("Host")
		host := req.Host
		if host == "" {
			host = req.URL.Host
		}
		if resp != nil && resp.ProtoMajor == 2 {
			headers.Del("Connection")
			headers.Del("Transfer-Encoding")
			headers[":authority"] = []string{host}
		} else {
			headers.Set("Host", host)
		}
		if req.ContentLength > 0 && headers.Get("Content-Length") == "" {
			headers.Set("Content-Length", strconv.FormatInt(req.ContentLength, 10))
		}
		h.requestHeaderBytes = httpHeaderBytes(headers)
		if s.capture {
			h.request.Headers = responseHeaders(headers)
		}
	}
	h.mu.Unlock()
	if resp != nil {
		h.responseHeaderBytes = httpHeaderBytes(resp.Header)
		if autoGzip && resp.StatusCode != http.StatusSwitchingProtocols && resp.Body != nil && resp.Body != http.NoBody && strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
			h.gzip = &gzipResponseBody{countedResponseBody: &countedResponseBody{ReadCloser: resp.Body}}
			resp.Body = h.gzip
			resp.Header.Del("Content-Encoding")
			resp.Header.Del("Content-Length")
			resp.ContentLength = -1
			resp.Uncompressed = true
		}
	}
	s.redirects.observe(req, method, resp, err, time.Since(started))
	return resp, err
}

func (s *sendTrace) httpSize() *model.HTTPSize {
	h := s.last
	h.mu.Lock()
	defer h.mu.Unlock()
	size := &model.HTTPSize{RequestHeaders: h.requestHeaderBytes, RequestBody: h.request.BodyBytes, ResponseHeaders: h.responseHeaderBytes}
	if h.gzip != nil && h.gzip.decoder != nil && h.gzip.err == io.EOF {
		size.GzipBody = h.gzip.bytes
	}
	return size
}

func (s *sendTrace) networkRequest() *model.NetworkRequest {
	if !s.capture || s.last == nil {
		return nil
	}
	s.last.mu.Lock()
	defer s.last.mu.Unlock()
	request := s.last.request
	request.Headers = append([]model.KV(nil), request.Headers...)
	request.Body = append([]byte(nil), request.Body...)
	return &request
}

func (s *sendTrace) timeline(downloadStart, end time.Time) []model.Phase {
	h := s.last
	if h == nil {
		return nil
	}
	h.mu.Lock()
	intervals := []interval{h.dns, h.connect, h.tls, h.send, h.wait,
		{model.PhaseDownload, downloadStart, end}}
	if downloadStart.IsZero() && h.connect.start.IsZero() {
		var first time.Time
		for _, started := range h.connects {
			if first.IsZero() || started.Before(first) {
				first = started
			}
		}
		intervals = append(intervals, interval{model.PhaseConnect, first, end})
	}
	h.mu.Unlock()
	sort.SliceStable(intervals, func(i, j int) bool { return intervals[i].start.Before(intervals[j].start) })
	var phases []model.Phase
	previousEnd := time.Duration(0)
	duration := end.Sub(s.start)
	for _, p := range intervals {
		if p.start.IsZero() || (p.end.IsZero() && !downloadStart.IsZero()) {
			continue
		}
		if p.end.IsZero() {
			p.end = end
		}
		// DNS/dials can overlap, and an early response can arrive before the
		// upload finishes. Attribute overlapping time once, in start order.
		phaseStart := min(duration, max(previousEnd, p.start.Sub(s.start)))
		phaseEnd := min(duration, max(phaseStart, p.end.Sub(s.start)))
		phases = append(phases, model.Phase{Kind: p.kind, Start: phaseStart, Duration: phaseEnd - phaseStart})
		previousEnd = phaseEnd
	}
	return phases
}

// observeTLS records the negotiated TLS parameters and the leaf certificate.
func observeTLS(facts *model.ConnFacts, state tls.ConnectionState) {
	if state.Version == 0 {
		return
	}
	facts.TLSVersion = tls.VersionName(state.Version)
	facts.TLSCipher = tls.CipherSuiteName(state.CipherSuite)
	if len(state.PeerCertificates) > 0 {
		leaf := state.PeerCertificates[0]
		facts.CertCN = leaf.Subject.CommonName
		facts.CertIssuer = leaf.Issuer.String()
		facts.CertNotAfter = leaf.NotAfter
	}
}

// conn reports the last hop's connection observations.
func (s *sendTrace) conn() model.ConnFacts {
	h := s.last
	if h == nil {
		return model.ConnFacts{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.facts
}
