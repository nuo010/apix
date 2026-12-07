package request

import (
	"crypto/tls"
	"net/http"
	"time"

	"github.com/apix/apix/internal/model"
)

type transportOptions struct {
	insecureTLS bool
	httpVersion model.HTTPVersion
}

type clientOptions struct {
	transportOptions
	noRedirects bool
}

func (s *Service) timeout(options model.RequestOptions) time.Duration {
	if options.TimeoutMs == model.NoTimeout {
		return 0
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if options.TimeoutMs > 0 {
		// Saturate rather than overflowing into a nonpositive (unbounded) timeout.
		timeout = time.Duration(min(int64(options.TimeoutMs), int64((1<<63-1)/time.Millisecond))) * time.Millisecond
	}
	return timeout
}

func (s *Service) client(options model.RequestOptions) *http.Client {
	key := clientOptions{
		transportOptions: transportOptions{
			insecureTLS: options.VerifyTLS == model.ToggleOff,
			httpVersion: options.HTTPVersion.Effective(),
		},
		noRedirects: options.FollowRedirects == model.ToggleOff,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if client := s.clients[key]; client != nil {
		return client
	}
	transport := s.transports[key.transportOptions]
	if transport == nil {
		transport = s.Transport
		if transport == nil {
			transport = http.DefaultTransport
		}
		if template, ok := transport.(*http.Transport); ok {
			cloned := template.Clone()
			if cloned.TLSClientConfig == nil {
				cloned.TLSClientConfig = &tls.Config{}
			}
			cloned.TLSClientConfig.InsecureSkipVerify = key.insecureTLS
			setHTTPVersion(cloned, key.httpVersion)
			transport = cloned
		}
		if s.transports == nil {
			s.transports = make(map[transportOptions]http.RoundTripper)
		}
		s.transports[key.transportOptions] = transport
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if key.noRedirects {
				return http.ErrUseLastResponse
			}
			if len(via) > redirectLimit {
				return errRedirectLimit
			}
			return nil
		},
	}
	if s.clients == nil {
		s.clients = make(map[clientOptions]*http.Client)
	}
	s.clients[key] = client
	return client
}

func setHTTPVersion(tr *http.Transport, version model.HTTPVersion) {
	if version == model.HTTPVersionAuto {
		return
	}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(version == model.HTTPVersion2)
	tr.Protocols = protocols
	// A cloned template can already advertise h2 or have a TLSNextProto
	// handler installed. Reset both so the selected protocol set governs ALPN.
	tr.TLSNextProto = nil
	tr.TLSClientConfig.NextProtos = []string{"http/1.1"}
	// net/http adds h2 when it initializes an HTTP/2-enabled transport.
}

func responseCookies(response *http.Response) []model.Cookie {
	var cookies []model.Cookie
	for _, cookie := range response.Cookies() {
		sameSite := ""
		switch cookie.SameSite {
		case http.SameSiteLaxMode:
			sameSite = "Lax"
		case http.SameSiteStrictMode:
			sameSite = "Strict"
		case http.SameSiteNoneMode:
			sameSite = "None"
		}
		cookies = append(cookies, model.Cookie{
			Name: cookie.Name, Value: cookie.Value, Domain: cookie.Domain,
			Path: cookie.Path, Expires: cookie.Expires, MaxAge: cookie.MaxAge,
			HTTPOnly: cookie.HttpOnly, Secure: cookie.Secure, SameSite: sameSite,
		})
	}
	return cookies
}

// applyCapture removes optional transport observations when the request has
// disabled netlog collection.
func applyCapture(resp *model.Response, options model.RequestOptions) {
	if options.CaptureNetlog == model.ToggleOff {
		resp.Timeline, resp.Redirects, resp.Conn = nil, nil, model.ConnFacts{}
	}
}
