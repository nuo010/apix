// Package model holds the plain data types apix stores on disk and passes
// between services and the UI. It has no behavior beyond small helpers and
// imports nothing outside the standard library.
//
// Every type serializes to indented JSON with stable field names so that a
// data directory can be kept in Git.
package model

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// SchemaVersion is written into every file apix persists.
const SchemaVersion = 1

// Method identifies an HTTP method or a dedicated request protocol.
type Method string

const (
	MethodGet     Method = "GET"
	MethodPost    Method = "POST"
	MethodPut     Method = "PUT"
	MethodPatch   Method = "PATCH"
	MethodDelete  Method = "DELETE"
	MethodHead    Method = "HEAD"
	MethodOptions Method = "OPTIONS"
	MethodGRPC    Method = "GRPC"
)

// Methods lists the methods offered in the method picker, in display order.
var Methods = []Method{MethodGet, MethodPost, MethodPut, MethodPatch, MethodDelete, MethodHead, MethodOptions}

// KV is one row of a key/value table (query params, headers, url-encoded
// form fields, variables). Disabled rows are kept but not sent.
type KV struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	// Description is the user's note for the row; it is never sent.
	Description string `json:"description,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
}

// BodyMode selects how Request.Body is encoded.
type BodyMode string

const (
	BodyNone       BodyMode = "none"
	BodyJSON       BodyMode = "json"
	BodyRaw        BodyMode = "raw"
	BodyFormData   BodyMode = "form-data"
	BodyURLEncoded BodyMode = "urlencoded"
	BodyBinary     BodyMode = "binary"
)

// BodyModes lists the body modes in display order.
var BodyModes = []BodyMode{BodyNone, BodyJSON, BodyRaw, BodyFormData, BodyURLEncoded, BodyBinary}

// FormField is one multipart/form-data part. When File is true, Value is a
// path on the local disk whose contents are sent as the part.
type FormField struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	File     bool   `json:"file,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// Body is a request body. Only the fields that belong to Mode are used.
type Body struct {
	Mode BodyMode `json:"mode"`
	// Text is the body for BodyJSON and BodyRaw.
	Text string `json:"text,omitempty"`
	// ContentType overrides the Content-Type sent for BodyRaw (default text/plain).
	ContentType string      `json:"contentType,omitempty"`
	Form        []FormField `json:"form,omitempty"`
	URLEncoded  []KV        `json:"urlencoded,omitempty"`
	// FilePath is the file sent for BodyBinary.
	FilePath string `json:"filePath,omitempty"`
}

// AuthType selects Request.Auth's scheme.
type AuthType string

const (
	AuthInherit AuthType = "inherit"
	AuthNone    AuthType = "none"
	AuthBearer  AuthType = "bearer"
	AuthBasic   AuthType = "basic"
	AuthAPIKey  AuthType = "apikey"
	AuthDigest  AuthType = "digest"
)

// AuthTypes lists the auth schemes in display order.
var AuthTypes = []AuthType{AuthNone, AuthAPIKey, AuthBasic, AuthBearer, AuthDigest}

// APIKeyIn says where an API key is placed.
type APIKeyIn string

const (
	APIKeyInHeader APIKeyIn = "header"
	APIKeyInQuery  APIKeyIn = "query"
)

// Auth is a request's authentication. Only the fields that belong to Type are used.
type Auth struct {
	Type     AuthType `json:"type"`
	Token    string   `json:"token,omitempty"`    // bearer
	Username string   `json:"username,omitempty"` // basic, digest
	Password string   `json:"password,omitempty"` // basic, digest
	Key      string   `json:"key,omitempty"`      // apikey name
	Value    string   `json:"value,omitempty"`    // apikey value
	In       APIKeyIn `json:"in,omitempty"`       // apikey placement
}

// Request is everything needed to send one HTTP request. Any string field
// may still contain {{variables}}; they are resolved before sending.
type Request struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Notes   string `json:"notes,omitempty"`
	Method  Method `json:"method"`
	URL     string `json:"url"`
	Params  []KV   `json:"params,omitempty"`
	Headers []KV   `json:"headers,omitempty"`
	Body    Body   `json:"body"`
	Auth    Auth   `json:"auth"`
	// PreScript and TestScript are optional JavaScript run before sending
	// and after the response arrives.
	PreScript  string `json:"preScript,omitempty"`
	TestScript string `json:"testScript,omitempty"`
	// Options are this request's transport settings.
	Options                 RequestOptions `json:"options,omitzero"`
	DisableGlobalParameters bool           `json:"disableGlobalParameters,omitempty"`
	GlobalParametersApplied bool           `json:"-"`
	// OmittedHeaders and OmittedParams name the inherited or auto-added rows the
	// request chooses not to send. Header keys are stored lowercased.
	OmittedHeaders []string `json:"omittedHeaders,omitempty"`
	OmittedParams  []string `json:"omittedParams,omitempty"`
	// Example is a response kept with this request, not sent on the wire.
	Example *Response `json:"example,omitempty"`
}

// OmitsHeader reports whether this request declines the auto-added or global
// header of that name; matching is case-insensitive like the wire format.
func (r Request) OmitsHeader(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	return slices.Contains(r.OmittedHeaders, k)
}

// OmitsParam reports whether this request declines the global query parameter
// of that name; query keys are matched exactly.
func (r Request) OmitsParam(key string) bool {
	return slices.Contains(r.OmittedParams, key)
}

// SetOmitHeader records or clears a declined auto-added or global header.
func (r *Request) SetOmitHeader(key string, omit bool) {
	r.OmittedHeaders = setOmission(r.OmittedHeaders, strings.ToLower(strings.TrimSpace(key)), omit)
}

// SetOmitParam records or clears a declined global query parameter.
func (r *Request) SetOmitParam(key string, omit bool) {
	r.OmittedParams = setOmission(r.OmittedParams, key, omit)
}

func setOmission(list []string, key string, omit bool) []string {
	if key == "" {
		return list
	}
	if i := slices.Index(list, key); i >= 0 {
		if omit {
			return list
		}
		return slices.Delete(slices.Clone(list), i, i+1)
	}
	if !omit {
		return list
	}
	return append(slices.Clone(list), key)
}

// Toggle is a per-request on/off override of a global setting.
type Toggle string

const (
	ToggleInherit Toggle = ""    // use the global setting
	ToggleOn      Toggle = "on"  // force on
	ToggleOff     Toggle = "off" // force off
)

// NoTimeout disables the request timeout in Settings.RequestTimeoutSec and
// RequestOptions.TimeoutMs. Zero continues to mean unset/inherit.
const NoTimeout = -1

// HTTPVersion selects the protocol policy for a request using the HTTP transport.
type HTTPVersion string

const (
	HTTPVersionAuto HTTPVersion = ""    // preserve the transport's defaults
	HTTPVersion11   HTTPVersion = "1.1" // only HTTP/1.1
	HTTPVersion2    HTTPVersion = "2"   // negotiate HTTP/2 over TLS with HTTP/1.1 fallback
)

// Effective returns Auto for unknown values from persisted requests.
func (v HTTPVersion) Effective() HTTPVersion {
	switch v {
	case HTTPVersion11, HTTPVersion2:
		return v
	default:
		return HTTPVersionAuto
	}
}

// RequestOptions are a request's transport settings. Zero values use the default
// or inherit global Settings. The GUI resolves them (Resolve) before handing the request
// to the RequestService, which then always sees TimeoutMs > 0 (or NoTimeout)
// and explicit toggles; a zero value reaching the service means the safe default.
type RequestOptions struct {
	// TimeoutMs bounds the whole send; 0 inherits Settings.RequestTimeoutSec,
	// and NoTimeout disables the timeout.
	TimeoutMs int `json:"timeoutMs,omitempty"`
	// ResponseDisplayKB is the editor limit in KiB. Zero uses the default.
	ResponseDisplayKB int `json:"responseDisplayKb,omitempty"`
	// ResponseDownloadMB caps body reads in MiB. Zero uses the default; -1 removes the cap.
	ResponseDownloadMB int         `json:"responseDownloadMb,omitempty"`
	FollowRedirects    Toggle      `json:"followRedirects,omitempty"`
	VerifyTLS          Toggle      `json:"verifyTls,omitempty"`
	HTTPVersion        HTTPVersion `json:"httpVersion,omitempty"`
	// ProxyURL overrides Settings.ProxyURL; empty inherits, "direct"/"none" bypasses proxy.
	ProxyURL string `json:"proxyUrl,omitempty"`
	// NoProxy overrides Settings.NoProxy when ProxyURL is set or non-empty.
	NoProxy string `json:"noProxy,omitempty"`
	// CookieJar controls the persistent domain cookie jar. Inherit follows
	// Settings.PersistentCookies; Off disables it for this request only.
	CookieJar Toggle `json:"cookieJar,omitempty"`
	// CaptureNetlog controls phases, redirect hops and connection facts.
	// Inherit means On.
	CaptureNetlog Toggle `json:"captureNetlog,omitempty"`
	// CaptureHistory controls whether completed sends are written to history.
	// Inherit means On.
	CaptureHistory Toggle `json:"captureHistory,omitempty"`
	// PingIntervalMs configures client-initiated WebSocket pings; 0 disables them.
	// Effective values stay within MinPingIntervalMs..MaxPingIntervalMs.
	PingIntervalMs int `json:"pingIntervalMs,omitempty"`
}

const (
	// MinPingIntervalMs bounds heartbeats so a typo cannot flood the peer.
	MinPingIntervalMs = 100
	// MaxPingIntervalMs keeps time.Duration conversions from overflowing.
	MaxPingIntervalMs = 600_000
)

// Resolve returns o with every inherited value replaced by the one s gives.
func (o RequestOptions) Resolve(s Settings) RequestOptions {
	if o.TimeoutMs == 0 {
		switch {
		case s.RequestTimeoutSec == NoTimeout:
			o.TimeoutMs = NoTimeout
		case s.RequestTimeoutSec > 0:
			o.TimeoutMs = s.RequestTimeoutSec * 1000
		default:
			o.TimeoutMs = 60 * 1000
		}
	} else if o.TimeoutMs < 0 {
		o.TimeoutMs = NoTimeout
	}
	if o.ResponseDisplayKB == 0 {
		o.ResponseDisplayKB = s.ResponseDisplayKB
	}
	if o.ResponseDownloadMB == 0 {
		o.ResponseDownloadMB = s.ResponseDownloadMB
	}
	if o.FollowRedirects == ToggleInherit {
		o.FollowRedirects = ToggleOn
		if s.NoFollowRedirects {
			o.FollowRedirects = ToggleOff
		}
	}
	if o.VerifyTLS == ToggleInherit {
		o.VerifyTLS = ToggleOn
		if s.InsecureTLS {
			o.VerifyTLS = ToggleOff
		}
	}
	if o.CookieJar == ToggleInherit {
		o.CookieJar = ToggleOn
		if !s.PersistentCookies {
			o.CookieJar = ToggleOff
		}
	}
	if o.CaptureNetlog == ToggleInherit {
		o.CaptureNetlog = ToggleOn
	}
	if o.CaptureHistory == ToggleInherit {
		o.CaptureHistory = ToggleOn
	}
	if o.PingIntervalMs < 0 {
		o.PingIntervalMs = 0
	} else if o.PingIntervalMs > 0 {
		o.PingIntervalMs = min(max(o.PingIntervalMs, MinPingIntervalMs), MaxPingIntervalMs)
	}
	proxy := strings.TrimSpace(o.ProxyURL)
	if proxy == "" {
		o.ProxyURL = strings.TrimSpace(s.ProxyURL)
		if strings.TrimSpace(o.NoProxy) == "" {
			o.NoProxy = strings.TrimSpace(s.NoProxy)
		}
	} else if strings.EqualFold(proxy, "direct") || strings.EqualFold(proxy, "none") {
		o.ProxyURL = "direct"
	} else {
		o.ProxyURL = proxy
	}
	return o
}

// NewRequest returns an empty GET request with the given id.
func NewRequest(id string) Request {
	return Request{ID: id, Method: MethodGet, Body: Body{Mode: BodyNone}, Auth: Auth{Type: AuthNone}}
}

// Clone returns a deep copy of r, so that editing the copy's slices does not
// change r.
func (r Request) Clone() Request {
	r.Params = append([]KV(nil), r.Params...)
	r.Headers = append([]KV(nil), r.Headers...)
	r.OmittedHeaders = append([]string(nil), r.OmittedHeaders...)
	r.OmittedParams = append([]string(nil), r.OmittedParams...)
	r.Body.Form = append([]FormField(nil), r.Body.Form...)
	r.Body.URLEncoded = append([]KV(nil), r.Body.URLEncoded...)
	r.Example = r.Example.Clone()
	return r
}

// Clone returns a deep copy. A nil response stays nil.
func (r *Response) Clone() *Response {
	if r == nil {
		return nil
	}
	cp := *r
	cp.Headers = append([]KV(nil), r.Headers...)
	cp.Body = append([]byte(nil), r.Body...)
	cp.Cookies = append([]Cookie(nil), r.Cookies...)
	cp.Timeline = append([]Phase(nil), r.Timeline...)
	cp.Redirects = nil
	cp.NetworkRequest = nil
	cp.HTTPSize = nil
	cp.Conn = ConnFacts{}
	return &cp
}

// Response is the result of sending a Request.
type Response struct {
	StatusCode int    `json:"statusCode"`
	Status     string `json:"status"` // e.g. "200 OK"
	Proto      string `json:"proto"`
	Headers    []KV   `json:"headers"`
	Body       []byte `json:"body"`
	// Size is the number of body bytes received, which may exceed len(Body)
	// when Truncated is true.
	Size           int64         `json:"size"`
	Truncated      bool          `json:"truncated,omitempty"`
	DownloadedFile string        `json:"downloadedFile,omitempty"`
	Duration       time.Duration `json:"duration"`
	// StartedAt is the wall-clock instant the send began, so the timeline and
	// event list can show absolute times alongside relative phase offsets.
	StartedAt time.Time `json:"startedAt,omitzero"`
	// URL is the final URL after variable substitution and redirects.
	URL string `json:"url"`
	// Cookies are the Set-Cookie values the response carried, parsed.
	Cookies []Cookie `json:"cookies,omitempty"`
	// Timeline is how Duration was spent, in order. Phases the transport
	// skipped (a reused connection has no DNS, connect or TLS) are absent.
	Timeline []Phase `json:"timeline,omitempty"`
	// Redirects are redacted diagnostics for this send, held only in memory.
	Redirects []RedirectHop `json:"-"`
	// Conn holds transport observations (addresses, TLS, reuse) for the log.
	Conn           ConnFacts       `json:"conn,omitempty"`
	NetworkRequest *NetworkRequest `json:"-"`
	HTTPSize       *HTTPSize       `json:"-"`
}

// HTTPSize describes the final HTTP exchange. Header sizes are text estimates.
// GzipBody is set only when an automatically decompressed stream reached EOF.
type HTTPSize struct {
	RequestHeaders, RequestBody, ResponseHeaders, GzipBody int64
}

type NetworkRequest struct {
	Method          string
	URL             string
	Headers         []KV
	Body            []byte
	BodyBytes       int64
	HeadersObserved bool
}

// ConnFacts are connection details observed while sending, for diagnostics.
type ConnFacts struct {
	DNSAddrs     []string  `json:"dnsAddrs,omitempty"`
	TLSVersion   string    `json:"tlsVersion,omitempty"`
	TLSCipher    string    `json:"tlsCipher,omitempty"`
	LocalAddr    string    `json:"localAddr,omitempty"`
	RemoteAddr   string    `json:"remoteAddr,omitempty"`
	Reused       bool      `json:"reused,omitempty"`
	CertCN       string    `json:"certCN,omitempty"`
	CertIssuer   string    `json:"certIssuer,omitempty"`
	CertNotAfter time.Time `json:"certNotAfter,omitempty"`
}

// RedirectReason describes the observed outcome of a redirect response.
type RedirectReason string

const (
	RedirectFollowed        RedirectReason = "followed"
	RedirectDisabled        RedirectReason = "disabled"
	RedirectLimit           RedirectReason = "limit"
	RedirectPolicy          RedirectReason = "policy"
	RedirectMissingTarget   RedirectReason = "missing_target"
	RedirectMalformedTarget RedirectReason = "malformed_target"
	RedirectNotSent         RedirectReason = "not_sent"
	RedirectTransportError  RedirectReason = "transport_error"
)

// RedirectHop describes a received redirect response. Target is a redacted
// origin. NextMethod is the candidate method, updated by the actual transport
// attempt if made. Followed means a response was received on the next hop.
type RedirectHop struct {
	Method, NextMethod Method
	StatusCode         int
	Target             string
	Duration           time.Duration
	Followed           bool
	Reason             RedirectReason
	AuthRemoved        bool
}

// Cookie is one Set-Cookie of a response.
type Cookie struct {
	Name     string    `json:"name"`
	Value    string    `json:"value"`
	Domain   string    `json:"domain,omitempty"`
	Path     string    `json:"path,omitempty"`
	Expires  time.Time `json:"expires,omitzero"`
	MaxAge   int       `json:"maxAge,omitempty"`
	HTTPOnly bool      `json:"httpOnly,omitempty"`
	Secure   bool      `json:"secure,omitempty"`
	SameSite string    `json:"sameSite,omitempty"`
}

// PhaseKind names a step of sending a request.
type PhaseKind string

const (
	PhaseDNS      PhaseKind = "dns"      // name lookup
	PhaseConnect  PhaseKind = "connect"  // TCP connect
	PhaseTLS      PhaseKind = "tls"      // TLS handshake
	PhaseSend     PhaseKind = "send"     // writing the request
	PhaseWait     PhaseKind = "wait"     // waiting for the first response byte
	PhaseDownload PhaseKind = "download" // reading the body
)

// Phase is how long one step of a send took, and when it started relative
// to the start of the send.
type Phase struct {
	Kind     PhaseKind     `json:"kind"`
	Start    time.Duration `json:"start"`
	Duration time.Duration `json:"duration"`
}

// Header returns the first value of the named response header, case-insensitively.
func (r *Response) Header(name string) string {
	for _, h := range r.Headers {
		if strings.EqualFold(h.Key, name) {
			return h.Value
		}
	}
	return ""
}

// HistoryResponse is a bounded snapshot of a send's response, kept with the
// history entry so the History page can show what came back after the tab is
// gone. BodyPreview is capped; BodyBytes reports the full received size.
type HistoryResponse struct {
	Status      string  `json:"status,omitempty"`
	Proto       string  `json:"proto,omitempty"`
	URL         string  `json:"url,omitempty"`
	Headers     []KV    `json:"headers,omitempty"`
	ContentType string  `json:"contentType,omitempty"`
	BodyPreview string  `json:"bodyPreview,omitempty"`
	BodyBytes   int64   `json:"bodyBytes,omitempty"`
	Truncated   bool    `json:"truncated,omitempty"`
	Timeline    []Phase `json:"timeline,omitempty"`
	// Redirects is the bounded, redacted redirect chain of this send so a
	// reopened history entry can explain redirect behavior after a restart.
	Redirects []RedirectHop `json:"redirects,omitempty"`
}

// maxHistoryRedirects bounds the redirect chain stored in history.
const maxHistoryRedirects = 20

// SanitizeRedirects returns a bounded copy of hops with credential-bearing
// targets stripped, suitable for persistent history.
func SanitizeRedirects(hops []RedirectHop) []RedirectHop {
	if len(hops) == 0 {
		return nil
	}
	out := make([]RedirectHop, 0, min(len(hops), maxHistoryRedirects))
	for _, hop := range hops[:min(len(hops), maxHistoryRedirects)] {
		hop.Target = redactHistoryTarget(hop.Target)
		out = append(out, hop)
	}
	return out
}

// redactHistoryTarget removes URL userinfo and credential-looking query values.
func redactHistoryTarget(target string) string {
	if target == "" {
		return ""
	}
	if parsed, err := url.Parse(target); err == nil && parsed.User != nil {
		parsed.User = nil
		target = parsed.String()
	}
	return redactHistoryBody(target)
}

// HistorySnapshot bounds r into a HistoryResponse: at most 2048 runes of body
// and the received size, so a large download cannot bloat the history file.
// Set-Cookie headers are dropped: automatic session cookies must never reach
// persistent history.
func (r *Response) HistorySnapshot() *HistoryResponse {
	// Redact credential-looking values before truncation so a partial secret
	// cannot survive the cut. Only a bounded prefix is scanned.
	source := string(r.Body)
	if len(source) > 64<<10 {
		source = source[:64<<10]
	}
	preview := []rune(redactHistoryBody(source))
	truncated := r.Truncated
	if len(preview) > 2048 {
		preview, truncated = preview[:2048], true
	}
	size := r.Size
	if size == 0 {
		size = int64(len(r.Body))
	}
	var headers []KV
	for _, h := range r.Headers {
		if historyCredentialHeader(h.Key) {
			continue
		}
		headers = append(headers, h)
	}
	return &HistoryResponse{
		Status:      r.Status,
		Proto:       r.Proto,
		URL:         redactHistoryTarget(r.URL),
		Headers:     headers,
		ContentType: r.Header("Content-Type"),
		BodyPreview: string(preview),
		BodyBytes:   size,
		Redirects:   SanitizeRedirects(r.Redirects),
		Truncated:   truncated,
		Timeline:    append([]Phase(nil), r.Timeline...),
	}
}

// HistoryEntry records one sent request.
type HistoryEntry struct {
	ID         string           `json:"id"`
	At         time.Time        `json:"at"`
	Request    Request          `json:"request"`
	StatusCode int              `json:"statusCode,omitempty"`
	Duration   time.Duration    `json:"duration,omitempty"`
	Error      string           `json:"error,omitempty"`
	Response   *HistoryResponse `json:"response,omitempty"`
	// SentRequest is the expanded request actually handed to the transport,
	// credentials redacted like Request. Nil for entries recorded before this
	// snapshot existed.
	SentRequest        *Request `json:"sentRequest,omitempty"`
	CredentialsOmitted bool     `json:"credentialsOmitted,omitempty"`
}

func (e *HistoryEntry) OmitCredentials() {
	if omitRequestCredentials(&e.Request) {
		e.CredentialsOmitted = true
	}
	if e.SentRequest != nil {
		sent := e.SentRequest.Clone()
		if omitRequestCredentials(&sent) {
			e.CredentialsOmitted = true
		}
		e.SentRequest = &sent
	}
}

func omitRequestCredentials(req *Request) bool {
	changed := false
	if parsed, err := url.Parse(req.URL); err == nil {
		urlChanged := false
		if parsed.User != nil {
			parsed.User = nil
			urlChanged = true
		}
		if raw := parsed.RawQuery; raw != "" {
			if redacted := redactHistoryBody(raw); redacted != raw {
				parsed.RawQuery = redacted
				urlChanged = true
			}
		}
		if urlChanged {
			req.URL = parsed.String()
			changed = true
		}
	}
	if req.Auth.Type != "" && req.Auth.Type != AuthNone && req.Auth.Type != AuthInherit {
		changed = true
		if req.Auth.Type == AuthAPIKey && req.Auth.Key != "" && !strings.Contains(req.Auth.Key, "{{") {
			key := req.Auth.Key
			req.Headers = slices.DeleteFunc(slices.Clone(req.Headers), func(h KV) bool { return strings.EqualFold(h.Key, key) })
			req.Params = slices.DeleteFunc(slices.Clone(req.Params), func(p KV) bool { return p.Key == key })
		}
		req.Auth = Auth{Type: AuthNone}
	}
	req.Headers = slices.DeleteFunc(slices.Clone(req.Headers), func(h KV) bool {
		if historyCredentialHeader(h.Key) {
			changed = true
			return true
		}
		return false
	})
	return changed
}

// historySensitiveJSONValue matches a string-keyed JSON field whose key names a
// credential, keeping the key and replacing the value.
var historySensitiveJSONValue = regexp.MustCompile(`(?i)("(?:password|passwd|pwd|secret|client_secret|token|access_token|refresh_token|id_token|api_?key|authorization|private_key|session(?:_?id)?)"\s*:\s*)("(?:[^"\\]|\\.)*")`)

// historySensitiveFormValue matches urlencoded or form-style credentials.
var historySensitiveFormValue = regexp.MustCompile(`(?i)(^|[?&;\s])((?:password|passwd|pwd|secret|token|access_token|refresh_token|api_?key|authorization)=)[^&;\s]*`)

func redactHistoryBody(body string) string {
	body = historySensitiveJSONValue.ReplaceAllString(body, `$1"***"`)
	return historySensitiveFormValue.ReplaceAllString(body, `$1$2***`)
}

func historyCredentialHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "api-key":
		return true
	}
	return false
}

// ItemType distinguishes collection folders from requests.
type ItemType string

const (
	ItemFolder  ItemType = "folder"
	ItemRequest ItemType = "request"
)

// Item is a node in a collection: a folder holding more items, or a request.
type Item struct {
	Type  ItemType `json:"type"`
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Notes string   `json:"notes,omitempty"`
	// Auth is used only by folders. Request items use Request.Auth.
	Auth Auth `json:"auth,omitzero"`
	// Headers are shared by requests below this folder.
	Headers []KV `json:"headers,omitempty"`
	// PreScript and TestScript are used only by folders; they run for every
	// containing request, inherited by nested folders and the collection.
	PreScript  string   `json:"preScript,omitempty"`
	TestScript string   `json:"testScript,omitempty"`
	Request    *Request `json:"request,omitempty"`
	Items      []Item   `json:"items,omitempty"`
}

// Collection is a named tree of folders and requests, stored as one file.
type Collection struct {
	Version          int                         `json:"version"`
	ID               string                      `json:"id"`
	Name             string                      `json:"name"`
	Notes            string                      `json:"notes,omitempty"`
	Auth             Auth                        `json:"auth,omitzero"`
	Headers          []KV                        `json:"headers,omitempty"`
	PreScript        string                      `json:"preScript,omitempty"`
	TestScript       string                      `json:"testScript,omitempty"`
	Items            []Item                      `json:"items"`
	Variables        []KV                        `json:"variables,omitempty"`
	EnvironmentScope *CollectionEnvironmentScope `json:"environmentScope,omitempty"`
}

// Environment is a named set of variables substituted into {{name}} placeholders.
type Environment struct {
	Version   int    `json:"version"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Variables []KV   `json:"variables"`
}

// RailHidden controls optional navigation rail icon visibility relative to defaults.
// Core optional items (Environments, History) are visible by default and hidden when true.
// Experimental items (MockServer, Functional) are hidden by
// default and shown when their Show* field is true. The zero value is the default rail layout.
type RailHidden struct {
	Environments     bool `json:"environments,omitempty"`
	History          bool `json:"history,omitempty"`
	ShowMockServer   bool `json:"showMockServer,omitempty"`
	ShowFunctional   bool `json:"showFunctional,omitempty"`
	HideLoadStudio   bool `json:"hideLoadStudio,omitempty"`
	GlobalParameters bool `json:"globalParameters,omitempty"`
}

// AnyHidden reports whether any optional rail item differs from its default visibility.
func (r RailHidden) AnyHidden() bool {
	return r != (RailHidden{})
}

// Settings are the user's preferences.
type Settings struct {
	GlobalParameters *GlobalParameters `json:"globalParameters,omitempty"`
	Version          int               `json:"version"`
	Theme            string            `json:"theme"`              // "light", "dark" or "system"
	FontSize         string            `json:"fontSize,omitempty"` // "small", "medium" or "large"
	JSONIndent       int               `json:"jsonIndent,omitempty"`
	Language         string            `json:"language"` // "zh" or "en"
	ActiveEnvID      string            `json:"activeEnvId,omitempty"`
	DefaultEnvID     string            `json:"defaultEnvId,omitempty"`
	HistoryLimit     int               `json:"historyLimit"`
	// OnboardingCompleted stays false for new and pre-onboarding settings.
	OnboardingCompleted bool `json:"onboardingCompleted,omitempty"`
	// RequestTimeoutSec is the default send timeout; 0 means 60, NoTimeout disables it.
	RequestTimeoutSec  int `json:"requestTimeoutSec,omitempty"`
	ResponseDisplayKB  int `json:"responseDisplayKb,omitempty"`
	ResponseDownloadMB int `json:"responseDownloadMb,omitempty"`
	// NoFollowRedirects and InsecureTLS are the global transport defaults;
	// their zero values are the safe ones (follow redirects, verify TLS).
	NoFollowRedirects bool `json:"noFollowRedirects,omitempty"`
	InsecureTLS       bool `json:"insecureTls,omitempty"`
	// ProxyURL is the global HTTP/HTTPS/SOCKS5 proxy URL; NoProxy is a comma-separated bypass list.
	ProxyURL string `json:"proxyUrl,omitempty"`
	NoProxy  string `json:"noProxy,omitempty"`
	// PersistScriptVars enables persisting pm.environment.set / pm.globals.set back to their scopes.
	PersistScriptVars bool `json:"persistScriptVars,omitempty"`
	// PersistentCookies enables the persistent domain cookie jar across sends.
	PersistentCookies    bool `json:"persistentCookies,omitempty"`
	ShowRequestInspector bool `json:"showRequestInspector,omitempty"`
	// HiddenRail hides optional icons from the left navigation rail.
	HiddenRail RailHidden `json:"hiddenRail,omitzero"`
	// DisableAutoUpdate stops apix from automatically opening the update
	// dialog when a newer release is found on startup; instead, a download
	// button appears in the rail when an update is available.
	DisableAutoUpdate bool `json:"disableAutoUpdate,omitempty"`
	// AllowMultipleInstances allows launching more than one apix desktop
	// instance at a time; when false (the default), a second launch activates
	// the existing window and exits.
	AllowMultipleInstances   bool `json:"allowMultipleInstances,omitempty"`
	DisableCloseConfirmation bool `json:"disableCloseConfirmation,omitempty"`
	// HideSystemTrayIcon hides the desktop status icon. Its zero value shows it.
	HideSystemTrayIcon bool `json:"hideSystemTrayIcon,omitempty"`
	// QuitOnWindowClose makes the window close button exit instead of hiding
	// the window in the tray. Its zero value keeps apix in the tray.
	QuitOnWindowClose bool `json:"quitOnWindowClose,omitempty"`

	CollectionWorkspaceInitialized bool   `json:"collectionWorkspaceInitialized,omitempty"`
	WorkspaceCollectionID          string `json:"workspaceCollectionId,omitempty"`
}

func (s Settings) JSONIndentWidth() int {
	if s.JSONIndent == 2 {
		return 2
	}
	return 4
}

// DefaultSettings returns the settings used before the user changes any.
func DefaultSettings() Settings {
	return Settings{Version: SchemaVersion, Theme: "light", Language: "zh", HistoryLimit: 200, RequestTimeoutSec: 60}
}
