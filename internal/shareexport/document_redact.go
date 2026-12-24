package shareexport

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/apix/apix/internal/model"
)

// A punctuation-only marker needs no translation and cannot be confused with a
// real credential. Literal variable references remain references, never values.
const documentHidden = "***"

var documentVariable = regexp.MustCompile(`\{\{[^{}\r\n]{1,256}\}\}`)

type documentRedactor struct {
	custom  map[string]bool
	secrets map[string]bool
	replace *strings.Replacer
	file    string
}

func documentKey(key string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, key)
}

func (r *documentRedactor) sensitive(key string) bool {
	key = documentKey(key)
	if r.custom[key] || key == "pwd" || key == "auth" {
		return true
	}
	for _, part := range []string{"password", "passwd", "token", "secret", "apikey", "session", "cookie", "authorization", "credential", "privatekey", "accesskey", "csrf", "xsrf"} {
		if strings.Contains(key, part) {
			return true
		}
	}
	return false
}

func documentIsVariable(s string) bool {
	return s != "" && documentVariable.FindString(s) == s
}

func documentMask(s string) string {
	if documentIsVariable(s) {
		return s
	}
	return documentHidden
}

func (r *documentRedactor) add(s string) {
	if s == "" || documentIsVariable(s) {
		return
	}
	// Split mixed literal/template credentials so a literal suffix cannot escape
	// redaction merely because a neighboring placeholder is preserved.
	parts := documentVariable.Split(s, -1)
	for _, part := range parts {
		if part == "" {
			continue
		}
		r.secrets[part] = true
		r.secrets[url.QueryEscape(part)] = true
		r.secrets[url.PathEscape(part)] = true
		encoded, _ := json.Marshal(part)
		r.secrets[string(encoded[1:len(encoded)-1])] = true
	}
}

func newDocumentRedactor(col model.Collection, file string) *documentRedactor {
	r := &documentRedactor{custom: make(map[string]bool), secrets: make(map[string]bool), file: file}
	addAuth := func(a model.Auth) {
		for _, s := range []string{a.Token, a.Username, a.Password, a.Value} {
			r.add(s)
		}
		if a.Type == model.AuthBasic && (a.Username != "" || a.Password != "") {
			r.add(base64.StdEncoding.EncodeToString([]byte(a.Username + ":" + a.Password)))
		}
		if a.Type == model.AuthAPIKey && a.Key != "" {
			r.custom[documentKey(a.Key)] = true
		}
	}
	addAuth(col.Auth)
	var authWalk func([]model.Item)
	authWalk = func(items []model.Item) {
		for _, item := range items {
			addAuth(item.Auth)
			if item.Request != nil {
				addAuth(item.Request.Auth)
			}
			authWalk(item.Items)
		}
	}
	authWalk(col.Items)
	addRows := func(rows []model.KV, all bool) {
		for _, row := range rows {
			if all || r.sensitive(row.Key) {
				r.add(row.Value)
			}
			key := documentKey(row.Key)
			if strings.Contains(key, "authorization") {
				scheme, credential, ok := strings.Cut(strings.TrimSpace(row.Value), " ")
				if ok {
					r.add(strings.TrimSpace(credential))
					if strings.EqualFold(scheme, "basic") {
						if decoded, err := base64.StdEncoding.DecodeString(credential); err == nil {
							user, password, _ := strings.Cut(string(decoded), ":")
							r.add(user)
							r.add(password)
						}
					}
				}
			}
			if strings.Contains(key, "cookie") {
				for part := range strings.SplitSeq(row.Value, ";") {
					_, value, ok := strings.Cut(part, "=")
					if ok {
						r.add(strings.TrimSpace(value))
					}
				}
			}
		}
	}
	addRows(col.Headers, false)
	addRows(col.Variables, true)
	if col.EnvironmentScope != nil {
		for _, env := range col.EnvironmentScope.Local {
			addRows(env.Variables, true)
		}
	}
	var walk func([]model.Item)
	walk = func(items []model.Item) {
		for _, item := range items {
			addRows(item.Headers, false)
			if req := item.Request; req != nil {
				addRows(req.Headers, false)
				addRows(req.Params, false)
				addRows(req.Body.URLEncoded, false)
				r.add(req.Body.FilePath)
				for _, field := range req.Body.Form {
					if field.File || r.sensitive(field.Key) {
						r.add(field.Value)
					}
				}
				base, query, _ := documentSplitURL(req.URL)
				if start := strings.Index(base, "//"); start >= 0 {
					authority := strings.SplitN(base[start+2:], "/", 2)[0]
					if at := strings.LastIndex(authority, "@"); at >= 0 {
						info, _ := url.PathUnescape(authority[:at])
						user, password, _ := strings.Cut(info, ":")
						r.add(user)
						r.add(password)
					}
				}
				rows, _ := documentParseQuery(query)
				addRows(rows, false)
			}
			walk(item.Items)
		}
	}
	walk(col.Items)
	// Longest first makes overlapping credentials deterministic and prevents a
	// short credential from leaving the suffix of a longer credential behind.
	keys := make([]string, 0, len(r.secrets))
	for secret := range r.secrets {
		keys = append(keys, secret)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	pairs := make([]string, 0, 2*len(keys))
	for _, key := range keys {
		pairs = append(pairs, key, documentHidden)
	}
	r.replace = strings.NewReplacer(pairs...)
	return r
}

func (r *documentRedactor) text(s string) string {
	var out strings.Builder
	start := 0
	for _, loc := range documentVariable.FindAllStringIndex(s, -1) {
		out.WriteString(r.replace.Replace(s[start:loc[0]]))
		out.WriteString(s[loc[0]:loc[1]])
		start = loc[1]
	}
	out.WriteString(r.replace.Replace(s[start:]))
	return out.String()
}

func (r *documentRedactor) value(key, value string) (string, error) {
	if r.sensitive(key) {
		return documentMask(value), nil
	}
	return r.body(value, false)
}

// Scan nesting before json.Unmarshal: its own nesting limit is intentionally
// much higher than a small, offline documentation generator should accept.
func documentCheckJSONDepth(s string) error {
	s = strings.TrimSpace(s)
	if s == "" || s[0] != '{' && s[0] != '[' {
		return nil
	}
	depth, quoted, escaped := 0, false, false
	for _, c := range s {
		if quoted {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		switch c {
		case '"':
			quoted = true
		case '{', '[':
			depth++
			if depth > documentJSONDepth {
				return ErrLimit
			}
		case '}', ']':
			depth--
		}
	}
	return nil
}

func (r *documentRedactor) body(s string, forceJSON bool) (string, error) {
	return r.bodyDepth(s, forceJSON, 0)
}

func (r *documentRedactor) bodyDepth(s string, forceJSON bool, depth int) (string, error) {
	trimmed := strings.TrimSpace(s)
	if documentIsVariable(trimmed) {
		return r.text(s), nil
	}
	if !forceJSON && (trimmed == "" || trimmed[0] != '{' && trimmed[0] != '[') {
		return r.text(s), nil
	}
	if depth > documentJSONDepth {
		return "", ErrLimit
	}
	if err := documentCheckJSONDepth(s); err != nil {
		return "", err
	}
	decoder := json.NewDecoder(strings.NewReader(s))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return documentHidden, nil // Never echo malformed JSON with secret keys.
	}
	if decoder.Decode(new(any)) != io.EOF {
		return documentHidden, nil
	}
	clean, err := r.jsonValue(value, depth)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return documentHidden, nil
	}
	return string(data), nil
}

func (r *documentRedactor) jsonValue(value any, depth int) (any, error) {
	if depth > documentJSONDepth {
		return nil, ErrLimit
	}
	switch v := value.(type) {
	case map[string]any:
		// Sorting also makes collisions between redacted property names stable.
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(v))
		for _, key := range keys {
			var clean any
			var err error
			if r.sensitive(key) {
				clean = documentHidden
				if text, ok := v[key].(string); ok {
					clean = documentMask(text)
				}
			} else {
				clean, err = r.jsonValue(v[key], depth+1)
			}
			if err != nil {
				return nil, err
			}
			out[r.text(key)] = clean
		}
		return out, nil
	case []any:
		for i := range v {
			clean, err := r.jsonValue(v[i], depth+1)
			if err != nil {
				return nil, err
			}
			v[i] = clean
		}
		return v, nil
	case string:
		return r.bodyDepth(v, false, depth+1)
	case json.Number:
		if r.secrets[v.String()] {
			return documentHidden, nil
		}
	}
	return value, nil
}

// URL parsing is deliberately structural so {{host}} and {{baseURL}} survive.
// The authority's user-info and fragment are never copied to the output.
func documentSplitURL(raw string) (base, query string, hasQuery bool) {
	before, _, _ := strings.Cut(raw, "#")
	return strings.Cut(before, "?")
}

func documentURLBase(raw string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "file:") {
		return documentHidden
	}
	start := strings.Index(raw, "://")
	if start >= 0 {
		start += 3
	} else if strings.HasPrefix(raw, "//") {
		start = 2
	} else {
		start = 0
	}
	end := len(raw)
	if slash := strings.IndexByte(raw[start:], '/'); slash >= 0 {
		end = start + slash
	}
	if at := strings.LastIndexByte(raw[start:end], '@'); at >= 0 {
		raw = raw[:start] + raw[start+at+1:]
	}
	return raw
}

func documentParseQuery(raw string) ([]model.KV, error) {
	var rows []model.KV
	for part := range strings.SplitSeq(raw, "&") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		key, keyErr := url.QueryUnescape(key)
		value, valueErr := url.QueryUnescape(value)
		if keyErr != nil || valueErr != nil {
			return nil, ErrInvalid
		}
		rows = append(rows, model.KV{Key: key, Value: value})
	}
	return rows, nil
}

func documentQueryEscape(s string) string {
	var out strings.Builder
	start := 0
	for _, loc := range documentVariable.FindAllStringIndex(s, -1) {
		out.WriteString(url.QueryEscape(s[start:loc[0]]))
		out.WriteString(s[loc[0]:loc[1]])
		start = loc[1]
	}
	out.WriteString(url.QueryEscape(s[start:]))
	return out.String()
}
