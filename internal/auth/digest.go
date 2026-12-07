package auth

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"strings"

	"github.com/apix/apix/internal/model"
)

// DigestChallenge is the subset of a WWW-Authenticate: Digest challenge that
// the RFC 7616 challenge-response flow needs.
type DigestChallenge struct {
	Realm     string
	Nonce     string
	Opaque    string
	Algorithm string
	Qop       string
	Stale     bool
}

// ParseDigestChallenge finds a Digest challenge inside one WWW-Authenticate
// value, which may also carry other schemes. Nonce is required.
func ParseDigestChallenge(header string) (DigestChallenge, bool) {
	rest, ok := digestParams(header)
	if !ok {
		return DigestChallenge{}, false
	}
	params, ok := parseAuthParams(rest)
	if !ok || params["nonce"] == "" {
		return DigestChallenge{}, false
	}
	return DigestChallenge{
		Realm:     params["realm"],
		Nonce:     params["nonce"],
		Opaque:    params["opaque"],
		Algorithm: params["algorithm"],
		Qop:       params["qop"],
		Stale:     strings.EqualFold(params["stale"], "true"),
	}, true
}

// DigestCNonce returns a random client nonce for one digest exchange.
func DigestCNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// DigestAuthorization builds the Authorization value that answers ch for
// method and requestURI (origin-form path plus query). nc is the nonce count;
// the first request that uses a nonce passes 1.
func DigestAuthorization(cfg model.Auth, ch DigestChallenge, method, requestURI, cnonce string, nc int) (string, error) {
	if strings.TrimSpace(cfg.Username) == "" {
		return "", errors.New("digest authentication requires a username")
	}
	if ch.Nonce == "" {
		return "", errors.New("digest challenge is missing a nonce")
	}
	algorithm := strings.TrimSpace(ch.Algorithm)
	if algorithm == "" {
		algorithm = "MD5"
	}
	session := strings.HasSuffix(strings.ToUpper(algorithm), "-SESS")
	base := algorithm
	if session {
		base = algorithm[:len(algorithm)-len("-SESS")]
	}
	var newHash func() hash.Hash
	switch strings.ToUpper(base) {
	case "MD5":
		newHash = md5.New
	case "SHA-256":
		newHash = sha256.New
	case "SHA-512-256":
		newHash = sha512.New512_256
	default:
		return "", errors.New("unsupported digest algorithm")
	}
	digest := func(text string) string {
		h := newHash()
		h.Write([]byte(text))
		return hex.EncodeToString(h.Sum(nil))
	}
	ha1 := digest(cfg.Username + ":" + ch.Realm + ":" + cfg.Password)
	if session {
		ha1 = digest(ha1 + ":" + ch.Nonce + ":" + cnonce)
	}
	ha2 := digest(method + ":" + requestURI)
	qop := ""
	if ch.Qop != "" {
		for _, offered := range strings.Split(ch.Qop, ",") {
			if strings.EqualFold(strings.TrimSpace(offered), "auth") {
				qop = "auth"
				break
			}
		}
		if qop == "" {
			return "", errors.New("digest challenge does not offer qop=auth")
		}
	}
	parts := []string{
		`username="` + quoteAuth(cfg.Username) + `"`,
		`realm="` + quoteAuth(ch.Realm) + `"`,
		`nonce="` + quoteAuth(ch.Nonce) + `"`,
		`uri="` + quoteAuth(requestURI) + `"`,
	}
	if qop != "" {
		ncHex := fmt.Sprintf("%08x", nc)
		response := digest(ha1 + ":" + ch.Nonce + ":" + ncHex + ":" + cnonce + ":" + qop + ":" + ha2)
		parts = append(parts, `response="`+response+`"`, `qop=`+qop, `nc=`+ncHex, `cnonce="`+quoteAuth(cnonce)+`"`)
	} else {
		response := digest(ha1 + ":" + ch.Nonce + ":" + ha2)
		parts = append(parts, `response="`+response+`"`)
	}
	parts = append(parts, "algorithm="+algorithm)
	if ch.Opaque != "" {
		parts = append(parts, `opaque="`+quoteAuth(ch.Opaque)+`"`)
	}
	return "Digest " + strings.Join(parts, ", "), nil
}

func quoteAuth(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	return strings.ReplaceAll(value, `"`, `\"`)
}

// digestParams returns the text after the Digest scheme token when header
// contains one. Scheme matching ignores case and requires a token boundary.
func digestParams(header string) (string, bool) {
	lower := strings.ToLower(header)
	for off := 0; off < len(lower); {
		index := strings.Index(lower[off:], "digest")
		if index < 0 {
			return "", false
		}
		index += off
		end := index + len("digest")
		before := index == 0 || header[index-1] == ',' || header[index-1] == ' ' || header[index-1] == '\t'
		after := end == len(header) || header[end] == ' ' || header[end] == '\t'
		if before && after {
			return header[end:], true
		}
		off = end
	}
	return "", false
}

// parseAuthParams parses comma-separated key=value challenge parameters,
// honouring quoted values with backslash escapes.
func parseAuthParams(input string) (map[string]string, bool) {
	params := make(map[string]string)
	for {
		input = strings.TrimLeft(input, " \t,")
		if input == "" {
			return params, true
		}
		eq := strings.IndexByte(input, '=')
		if eq <= 0 {
			return nil, false
		}
		key := strings.ToLower(strings.TrimSpace(input[:eq]))
		input = strings.TrimLeft(input[eq+1:], " \t")
		var value string
		if strings.HasPrefix(input, `"`) {
			var b strings.Builder
			closed := false
			for i := 1; i < len(input); i++ {
				switch input[i] {
				case '\\':
					if i+1 < len(input) {
						i++
						b.WriteByte(input[i])
					}
				case '"':
					closed = true
					input = input[i+1:]
				default:
					b.WriteByte(input[i])
				}
				if closed {
					break
				}
			}
			if !closed {
				return nil, false
			}
			value = b.String()
		} else {
			end := strings.IndexByte(input, ',')
			if end < 0 {
				value, input = strings.TrimSpace(input), ""
			} else {
				value, input = strings.TrimSpace(input[:end]), input[end:]
			}
		}
		params[key] = value
	}
}
