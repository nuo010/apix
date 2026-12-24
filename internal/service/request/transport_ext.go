package request

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/url"
	"strings"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/mtls"
)

type clientCertsKey struct{}
type persistentCookieJarKey struct{}

// WithClientCerts attaches host-matched mTLS client certificates to a send context.
func WithClientCerts(ctx context.Context, certs []mtls.CertEntry) context.Context {
	if len(certs) == 0 {
		return ctx
	}
	return context.WithValue(ctx, clientCertsKey{}, certs)
}

// WithPersistentCookieJar attaches a persistent domain cookie jar to a send context.
func WithPersistentCookieJar(ctx context.Context, jar http.CookieJar) context.Context {
	if jar == nil {
		return ctx
	}
	return context.WithValue(ctx, persistentCookieJarKey{}, jar)
}

// transportForSend applies per-send proxy and mTLS client certificate overrides
// onto a clone of base when needed, leaving the cached transport untouched.
func transportForSend(base http.RoundTripper, options model.RequestOptions, target *url.URL, certs []mtls.CertEntry, disableCompression bool) (http.RoundTripper, error) {
	proxyURL := strings.TrimSpace(options.ProxyURL)
	needProxy := proxyURL != ""
	var needCert bool
	if target != nil && strings.EqualFold(target.Scheme, "https") {
		for _, entry := range certs {
			if entry.Enabled {
				needCert = true
				break
			}
		}
	}
	if !needProxy && !needCert && !disableCompression {
		return base, nil
	}
	tr, ok := base.(*http.Transport)
	if !ok {
		return base, nil
	}
	cloned := tr.Clone()
	if disableCompression {
		cloned.DisableCompression = true
	}
	if needProxy {
		if err := configureProxy(cloned, proxyURL, options.NoProxy); err != nil {
			return nil, err
		}
	}
	if needCert {
		tlsCfg, _, err := mtls.ApplyToTLSConfig(certs, cloned.TLSClientConfig, target.Hostname(), target.Port())
		if err != nil {
			return nil, err
		}
		if tlsCfg == nil {
			tlsCfg = &tls.Config{}
		} else {
			tlsCfg = tlsCfg.Clone()
		}
		// Select per handshake so a redirect to another host presents the
		// certificate whose CA that host accepts, not the original target's.
		tlsCfg.GetClientCertificate = mtls.ClientCertificateSelector(certs, target.Hostname(), target.Port())
		cloned.TLSClientConfig = tlsCfg
	}
	return cloned, nil
}
