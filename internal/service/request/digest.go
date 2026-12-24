package request

import (
	"net/http"

	"github.com/apix/apix/internal/auth"
	"github.com/apix/apix/internal/model"
)

// digestRetry builds the request that answers a Digest challenge with an
// Authorization header. It refuses to act when the user set Authorization
// explicitly, when no Digest challenge is present, when the challenge cannot
// be answered, or when the body cannot be replayed.
func digestRetry(original *http.Request, resp *http.Response, cfg model.Auth) (*http.Request, bool) {
	if cfg.Type != model.AuthDigest || original.Header.Get("Authorization") != "" {
		return nil, false
	}
	var challenge auth.DigestChallenge
	found := false
	for _, header := range resp.Header.Values("Www-Authenticate") {
		if parsed, ok := auth.ParseDigestChallenge(header); ok {
			challenge, found = parsed, true
			break
		}
	}
	if !found {
		return nil, false
	}
	value, err := auth.DigestAuthorization(cfg, challenge, original.Method, original.URL.RequestURI(), auth.DigestCNonce(), 1)
	if err != nil {
		return nil, false
	}
	retry := original.Clone(original.Context())
	if original.Body != nil && original.Body != http.NoBody {
		if original.GetBody == nil {
			return nil, false
		}
		body, err := original.GetBody()
		if err != nil {
			return nil, false
		}
		retry.Body = body
	}
	retry.Header.Set("Authorization", value)
	return retry, true
}
