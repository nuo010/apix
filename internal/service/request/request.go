// Package request sends HTTP requests using the standard HTTP transport.
package request

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/apix/apix/internal/auth"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/mtls"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/update"
	"github.com/apix/apix/internal/vars"
)

const (
	DefaultTimeout      = 60 * time.Second
	DefaultMaxBodyBytes = 10 << 20
)

// Service implements service.RequestService. Configure its fields before use;
// Send may then be called concurrently. Nonpositive limits use the defaults.
// A nil Transport clones http.DefaultTransport (including gzip decompression).
// A supplied *http.Transport is a template; other RoundTrippers manage TLS
// and protocol selection themselves. At most six transports (TLS and HTTP version)
// and twelve clients (also including redirect policy) are cached. Timeouts apply
// to each send's context.
type Service struct {
	Timeout      time.Duration
	MaxBodyBytes int64
	Transport    http.RoundTripper
	mu           sync.Mutex
	clients      map[clientOptions]*http.Client
	transports   map[transportOptions]http.RoundTripper
}

var _ service.RequestService = (*Service)(nil)

// New returns a service with a 60-second timeout and a 10 MiB response body cap.
func New() *Service {
	return &Service{Timeout: DefaultTimeout, MaxBodyBytes: DefaultMaxBodyBytes}
}

// Send resolves variables, sends req, and reads the complete response while
// retaining at most MaxBodyBytes bytes. Size includes bytes beyond that cap.
func (s *Service) Send(ctx context.Context, req model.Request, variables []model.KV) (model.Response, error) {
	return s.send(ctx, req, variables, SSEObserver{})
}

func (s *Service) send(ctx context.Context, req model.Request, variables []model.KV, observer SSEObserver) (model.Response, error) {
	if err := ctx.Err(); err != nil {
		return model.Response{}, err
	}
	if timeout := s.timeout(req.Options); timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	req = vars.Apply(req, variables)
	if err := auth.Validate(req.Auth); err != nil {
		return model.Response{}, err
	}
	u, err := requestURL(req.URL)
	if err != nil {
		return model.Response{}, err
	}
	if err := MergeQuery(u, req.Params, req.Auth); err != nil {
		return model.Response{}, err
	}

	// Use the same boundary when a 307/308 redirect replays a multipart upload.
	factory := newBodyFactory(req.Body)
	body, contentType, err := factory()
	if err != nil {
		return model.Response{}, err
	}
	if body != nil {
		defer body.Close()
	}
	httpReq, err := http.NewRequestWithContext(ctx, string(req.Method), u.String(), body)
	if err != nil {
		return model.Response{}, fmt.Errorf("build request: %w", err)
	}
	if body != nil {
		httpReq.GetBody = func() (io.ReadCloser, error) {
			r, _, err := factory()
			return r, err
		}
	}
	for _, row := range req.Headers {
		if !row.Disabled {
			httpReq.Header.Add(row.Key, row.Value)
		}
	}
	if err := auth.ApplyHeaders(httpReq.Header, req.Auth); err != nil {
		return model.Response{}, err
	}
	if req.OmitsHeader("User-Agent") {
		// Present-but-empty tells net/http not to inject its default UA.
		httpReq.Header.Set("User-Agent", "")
	} else {
		setDefaultHeader(httpReq.Header, "User-Agent", "apix/"+update.Current)
	}
	if contentType != "" && !req.OmitsHeader("Content-Type") {
		setDefaultHeader(httpReq.Header, "Content-Type", contentType)
	}
	// Host is special in net/http: it lives on Request, not in Header.
	if values, ok := httpReq.Header["Host"]; ok && len(values) > 0 {
		httpReq.Host = values[0]
	}

	limit := s.MaxBodyBytes
	if limit <= 0 {
		limit = DefaultMaxBodyBytes
	}
	// Copy only the client value to attach this send's tracing wrapper. The
	// cached underlying transport and its connection pool are always reused
	// unless proxy or mTLS overrides require a per-send transport clone.
	client := *s.client(req.Options)
	certs, _ := ctx.Value(clientCertsKey{}).([]mtls.CertEntry)
	transport, err := transportForSend(client.Transport, req.Options, httpReq.URL, certs, req.OmitsHeader("Accept-Encoding"))
	if err != nil {
		return model.Response{}, err
	}
	client.Transport = transport
	_, explicitCookie := httpReq.Header["Cookie"]
	_, explicitHost := httpReq.Header["Host"]
	session, cookieSessionEnabled := ctx.Value(cookieSessionKey{}).(*CookieSession)
	if cookieSessionEnabled && !explicitCookie && !explicitHost {
		client.Jar = session.jarFor(httpReq.URL)
	} else if !cookieSessionEnabled && !explicitCookie && !explicitHost {
		if persistentJar, ok := ctx.Value(persistentCookieJarKey{}).(http.CookieJar); ok && persistentJar != nil {
			client.Jar = persistentJar
		}
	}
	trace := &sendTrace{base: client.Transport, capture: req.Options.CaptureNetlog != model.ToggleOff}
	protectRedirects(&client, req.Auth, cookieSessionEnabled, req.Options.FollowRedirects == model.ToggleOff, req.GlobalParametersApplied, &trace.redirects)
	client.Transport = trace
	start := time.Now()
	trace.start = start
	resp, err := client.Do(httpReq)
	if err == nil && req.Auth.Type == model.AuthDigest && resp.StatusCode == http.StatusUnauthorized {
		if retry, ok := digestRetry(httpReq, resp, req.Auth); ok {
			resp.Body.Close()
			resp, err = client.Do(retry)
		}
	}
	if err != nil {
		end := time.Now()
		failed := model.Response{StartedAt: start, Duration: max(end.Sub(start), time.Nanosecond), Timeline: trace.timeline(time.Time{}, end), Redirects: trace.redirects.hops, Conn: trace.conn(), NetworkRequest: trace.networkRequest()}
		applyCapture(&failed, req.Options)
		return failed, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()
	var reader io.Reader = resp.Body
	downloadMB := req.Options.ResponseDownloadMB
	var downloadCap int64
	if downloadMB > 0 {
		downloadCap = min(int64(downloadMB), (1<<63-1)>>20) << 20
		reader = io.LimitReader(resp.Body, downloadCap)
		limit = downloadCap
	}
	downloadStart := time.Now()
	var kept []byte
	var size int64
	var downloadedFile string
	download, _ := ctx.Value(downloadObserverKey{}).(DownloadObserver)
	if observer.Event != nil && isSSE(resp.Header.Get("Content-Type")) {
		if observer.Opened != nil {
			observer.Opened(resp.StatusCode)
		}
		capture := sseCapture{reader: reader, limit: int(min(limit, maxSSERawBytes))}
		err = readSSE(ctx, &capture, observer.Event)
		kept, size = capture.body, capture.size
	} else if download.Confirm != nil && !isSSE(resp.Header.Get("Content-Type")) {
		kept, size, downloadedFile, err = readDownloadResponse(ctx, resp, limit, downloadCap, download)
	} else if downloadMB == -1 {
		kept, err = io.ReadAll(reader)
		size = int64(len(kept))
	} else {
		kept, err = io.ReadAll(io.LimitReader(reader, limit))
		size = int64(len(kept))
		if err == nil {
			var discarded int64
			discarded, err = io.Copy(io.Discard, reader)
			size += discarded
		}
	}
	if err == nil && downloadCap > 0 && size == downloadCap {
		var extra int64
		extra, err = io.CopyN(io.Discard, resp.Body, 1)
		if err == io.EOF {
			err = nil
		}
		size += extra
	}
	// A local round trip can complete within one Windows clock tick. Preserve
	// a positive measurement even when the clock cannot resolve the interval.
	end := time.Now()
	duration := max(end.Sub(start), time.Nanosecond)
	result := model.Response{
		StatusCode:     resp.StatusCode,
		Status:         resp.Status,
		Proto:          resp.Proto,
		Headers:        responseHeaders(resp.Header),
		Body:           kept,
		Size:           size,
		Truncated:      downloadedFile == "" && size > int64(len(kept)),
		DownloadedFile: downloadedFile,
		Duration:       duration,
		StartedAt:      start,
		URL:            resp.Request.URL.String(),
		Cookies:        responseCookies(resp),
		Timeline:       trace.timeline(downloadStart, end),
		Redirects:      trace.redirects.hops,
		Conn:           trace.conn(),
		NetworkRequest: trace.networkRequest(),
		HTTPSize:       trace.httpSize(),
	}
	applyCapture(&result, req.Options)
	if err != nil {
		return result, fmt.Errorf("read response body: %w", err)
	}
	return result, nil
}

// MergeQuery preserves original query segments and appends only unmatched parameter rows.
func MergeQuery(u *url.URL, rows []model.KV, cfg model.Auth) error {
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return fmt.Errorf("invalid URL query: %w", err)
	}
	if err := auth.ApplyQuery(query, cfg); err != nil {
		return err
	}
	authQuery := cfg.Type == model.AuthAPIKey && cfg.In == model.APIKeyInQuery
	type pair struct{ key, value string }
	remaining := make(map[pair]int)
	for key, values := range query {
		for _, value := range values {
			remaining[pair{key, value}]++
		}
	}
	var parts []string
	replaced := false
	authPart := url.QueryEscape(cfg.Key) + "=" + url.QueryEscape(cfg.Value)
	if u.RawQuery != "" {
		for part := range strings.SplitSeq(u.RawQuery, "&") {
			key, _, _ := strings.Cut(part, "=")
			key, _ = url.QueryUnescape(key)
			if authQuery && part != "" && key == cfg.Key {
				if !replaced {
					parts = append(parts, authPart)
					replaced = true
				}
			} else {
				parts = append(parts, part)
			}
		}
	}
	for _, row := range rows {
		if row.Disabled || (authQuery && row.Key == cfg.Key) {
			continue
		}
		p := pair{row.Key, row.Value}
		if remaining[p] > 0 {
			remaining[p]--
			continue
		}
		parts = append(parts, url.QueryEscape(row.Key)+"="+url.QueryEscape(row.Value))
	}
	if authQuery && !replaced {
		parts = append(parts, authPart)
	}
	u.RawQuery = strings.Join(parts, "&")
	return nil
}

func requestURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, fmt.Errorf("invalid URL: URL is empty")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Opaque != "" {
		return nil, fmt.Errorf("invalid HTTP URL %q", raw)
	}
	return u, nil
}

func setDefaultHeader(headers http.Header, key, value string) {
	if _, exists := headers[http.CanonicalHeaderKey(key)]; !exists {
		headers.Set(key, value)
	}
}

// protectRedirects wraps policy on a per-send client copy. net/http copies
// initial headers on every hop, so stripping only the first cross-origin hop
// would leak credentials when a later redirect returns to the initial origin.
func protectRedirects(client *http.Client, cfg model.Auth, cookieSessionEnabled, noRedirects, globalParametersApplied bool, diagnostic *redirectTrace) {
	previous := client.CheckRedirect
	crossedOrigin := false
	if cfg.Type == model.AuthAPIKey && cfg.In != model.APIKeyInQuery {
		diagnostic.authKey = cfg.Key
	}
	strip := func(req *http.Request) bool {
		// Client.send can synthesize Basic auth from URL userinfo after the
		// redirect callback. Do not allow it to restore stripped Authorization.
		removed := req.URL.User != nil
		req.URL.User = nil
		for key, values := range req.Header {
			if isRedirectAuthHeader(key, diagnostic.authKey) {
				removed = removed || hasHeaderValue(values)
				delete(req.Header, key)
			}
		}
		return removed
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		removed := false
		checkOrigin := func() {
			if len(via) > 0 && !sameOrigin(via[len(via)-1].URL, req.URL) {
				crossedOrigin = true
			}
			if crossedOrigin {
				removed = strip(req) || removed
				if cookieSessionEnabled {
					client.Jar = nil
					delete(req.Header, "Cookie")
				}
			}
		}
		checkOrigin()
		var err error
		if previous != nil {
			err = previous(req, via)
		} else if len(via) >= redirectLimit {
			err = errRedirectLimit
		}
		// Preserve custom redirect policy while ensuring it cannot reintroduce
		// protected headers or change the destination across an origin boundary.
		checkOrigin()
		// A redirected request can forward defaults in arbitrary headers, the body, or Referer.
		if err == nil && globalParametersApplied && crossedOrigin {
			err = http.ErrUseLastResponse
		}
		diagnostic.checkRedirect(req, err, noRedirects, removed || crossedOrigin && diagnostic.lastHadAuth)
		return err
	}
}

func sameOrigin(a, b *url.URL) bool {
	return originOf(a) == originOf(b)
}

func responseHeaders(headers http.Header) []model.KV {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var rows []model.KV
	for _, key := range keys {
		for _, value := range headers[key] {
			rows = append(rows, model.KV{Key: key, Value: value})
		}
	}
	return rows
}
