package mcp

import (
	"regexp"
	"strings"

	"github.com/apix/apix/internal/model"
)

const redactedMarker = "[REDACTED]"

var sensitiveHeaderNames = map[string]struct{}{
	"authorization":       {},
	"proxy-authorization": {},
	"cookie":              {},
	"set-cookie":          {},
	"x-api-key":           {},
	"api-key":             {},
	"x-auth-token":        {},
	"x-access-token":      {},
	"x-secret-key":        {},
	"x-csrf-token":        {},
}

var (
	bearerPattern   = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]{6,}`)
	jsonSecretRegex = regexp.MustCompile(`(?i)("(?:access_token|refresh_token|id_token|api_key|apikey|secret|password|private_key|client_secret|token)"\s*:\s*)"([^"\\]{4,})"`)
)

func redactHeaders(headers []model.KV) []model.KV {
	if len(headers) == 0 {
		return nil
	}
	out := make([]model.KV, 0, len(headers))
	for _, h := range headers {
		if h.Disabled {
			continue
		}
		val := h.Value
		if isSensitiveHeader(h.Key) {
			val = redactedMarker
		} else {
			val = redactString(val)
		}
		out = append(out, model.KV{Key: h.Key, Value: val})
	}
	return out
}

func isSensitiveHeader(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if _, ok := sensitiveHeaderNames[lower]; ok {
		return true
	}
	return strings.Contains(lower, "secret") || strings.Contains(lower, "token") || strings.Contains(lower, "password")
}

func redactString(s string) string {
	s = bearerPattern.ReplaceAllString(s, "$1 "+redactedMarker)
	s = jsonSecretRegex.ReplaceAllString(s, `$1"`+redactedMarker+`"`)
	return s
}

func boundedRedactedBody(body []byte, limit int) (string, bool) {
	truncated := false
	if len(body) > limit {
		body = body[:limit]
		truncated = true
	}
	return redactString(string(body)), truncated
}
