package shareexport

import (
	"strings"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
)

func (r *documentRedactor) rows(source []model.KV, l i18n.DocumentExport) ([]documentRow, error) {
	rows := make([]documentRow, 0, len(source))
	for _, row := range source {
		value, err := r.value(row.Key, row.Value)
		if err != nil {
			return nil, err
		}
		state := l.Enabled
		if row.Disabled {
			state = l.Disabled
		}
		rows = append(rows, documentRow{Key: r.text(row.Key), Value: value, Description: r.text(row.Description), State: state, Disabled: row.Disabled})
	}
	return rows, nil
}

func documentFillRequest(e *documentEntry, req model.Request, headers []model.KV, cfg model.Auth, r *documentRedactor, l i18n.DocumentExport) error {
	e.Method = r.text(string(req.Method))
	base, query, _ := documentSplitURL(req.URL)
	params, err := documentParseQuery(query)
	if err != nil {
		return err
	}
	// A saved query row commonly mirrors the URL query. Retain its description
	// and disabled state rather than documenting or sending the pair twice.
	matched := make([]bool, len(params))
	for _, row := range req.Params {
		found := false
		for i, pair := range params {
			if !matched[i] && pair.Key == row.Key && pair.Value == row.Value {
				params[i], matched[i], found = row, true, true
				break
			}
		}
		if !found {
			params = append(params, row)
			matched = append(matched, true)
		}
	}
	if cfg.Type == model.AuthAPIKey && cfg.In == model.APIKeyInQuery {
		// auth.ApplyQuery replaces existing values, rather than appending one.
		filtered := make([]model.KV, 0, len(params)+1)
		for _, row := range params {
			if row.Key != cfg.Key || row.Disabled {
				filtered = append(filtered, row)
			}
		}
		params = append(filtered, model.KV{Key: cfg.Key, Value: documentMask(cfg.Value)})
	}
	e.Query, err = r.rows(params, l)
	if err != nil {
		return err
	}
	e.URL = r.text(documentURLBase(base))
	if encoded := documentEncodeRows(e.Query); encoded != "" {
		e.URL += "?" + encoded
	}
	e.Headers, err = r.rows(headers, l)
	if err != nil {
		return err
	}
	addHeader := func(key, value string) {
		if key == "" || documentHasHeader(e.Headers, key) {
			return
		}
		e.Headers = append(e.Headers, documentRow{Key: key, Value: value, State: l.Enabled})
	}
	switch cfg.Type {
	case model.AuthBearer:
		addHeader("Authorization", "Bearer "+documentMask(cfg.Token))
	case model.AuthAPIKey:
		if cfg.In != model.APIKeyInQuery {
			addHeader(r.text(cfg.Key), documentMask(cfg.Value))
		}
	}
	e.BodyMode = string(req.Body.Mode)
	if e.BodyMode == "" {
		e.BodyMode = string(model.BodyNone)
	}
	switch req.Body.Mode {
	case model.BodyJSON, model.BodyRaw:
		e.Body, err = r.body(req.Body.Text, req.Body.Mode == model.BodyJSON || strings.Contains(strings.ToLower(req.Body.ContentType), "json"))
		e.ContentType = r.text(req.Body.ContentType)
		if e.ContentType == "" {
			if req.Body.Mode == model.BodyJSON {
				e.ContentType = "application/json"
			} else {
				e.ContentType = "text/plain"
			}
		}
	case model.BodyURLEncoded:
		e.Form, err = r.rows(req.Body.URLEncoded, l)
		e.ContentType = "application/x-www-form-urlencoded"
	case model.BodyFormData:
		fields := make([]model.KV, 0, len(req.Body.Form))
		for _, field := range req.Body.Form {
			value := field.Value
			if field.File {
				value = l.FileOmitted
			}
			fields = append(fields, model.KV{Key: field.Key, Value: value, Disabled: field.Disabled})
		}
		e.Form, err = r.rows(fields, l)
		e.ContentType = "multipart/form-data"
	case model.BodyBinary:
		e.Body, e.ContentType = l.FileOmitted, "application/octet-stream"
	}
	if err != nil {
		return err
	}
	// Let curl construct multipart boundaries itself.
	if e.ContentType != "" && req.Body.Mode != model.BodyFormData {
		addHeader("Content-Type", e.ContentType)
	}
	if !documentHTTP(req) {
		return nil
	}
	curl := &documentWriter{}
	write := func(text string) {
		if err == nil {
			_, err = curl.WriteString(text)
		}
	}
	write("curl -q --globoff --proto '=http,https' --request " + documentShellQuote(e.Method))
	write(" \\\n  --url " + documentShellQuote(e.URL))
	for _, row := range e.Headers {
		// In particular, an @-prefixed --header argument would read a file.
		if !row.Disabled && headerName(row.Key) && !strings.ContainsAny(row.Value, "\r\n") {
			value := row.Key + ": " + row.Value
			if row.Value == "" {
				value = row.Key + ";"
			} // curl's explicit empty-header syntax
			write(" \\\n  --header " + documentShellQuote(value))
		}
	}
	if (cfg.Type == model.AuthBasic || cfg.Type == model.AuthDigest) && !documentHasHeader(e.Headers, "Authorization") {
		if cfg.Type == model.AuthDigest {
			write(" \\\n  --digest")
		}
		write(" \\\n  --user " + documentShellQuote(documentMask(cfg.Username)+":"+documentMask(cfg.Password)))
	}
	switch req.Body.Mode {
	case model.BodyJSON, model.BodyRaw, model.BodyBinary:
		if e.Body != "" {
			// Unlike --data, --data-raw never treats an initial @ as a filename.
			write(" \\\n  --data-raw " + documentShellQuote(e.Body))
		}
	case model.BodyURLEncoded:
		write(" \\\n  --data-raw " + documentShellQuote(documentEncodeRows(e.Form)))
	case model.BodyFormData:
		for _, row := range e.Form {
			if !row.Disabled {
				// --form-string prevents @, < and ;type= from reading files or
				// being interpreted as multipart instructions.
				write(" \\\n  --form-string " + documentShellQuote(row.Key+"="+row.Value))
			}
		}
	}
	if err != nil {
		return err
	}
	e.Curl = curl.String()
	return nil
}

func documentHasHeader(rows []documentRow, key string) bool {
	for _, row := range rows {
		if !row.Disabled && strings.EqualFold(strings.TrimSpace(row.Key), strings.TrimSpace(key)) {
			return true
		}
	}
	return false
}

func documentEncodeRows(rows []documentRow) string {
	var pairs []string
	for _, row := range rows {
		if !row.Disabled {
			pairs = append(pairs, documentQueryEscape(row.Key)+"="+documentQueryEscape(row.Value))
		}
	}
	return strings.Join(pairs, "&")
}

func documentHTTP(req model.Request) bool {
	method := strings.ToUpper(string(req.Method))
	if method == "WS" || method == "WSS" || method == string(model.MethodGRPC) || !headerName(method) {
		return false
	}
	raw := strings.TrimSpace(req.URL)
	if documentIsVariable(raw) {
		return true
	}
	if scheme, _, ok := strings.Cut(raw, "://"); ok {
		return strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https")
	}
	return !strings.Contains(raw, ":") || strings.HasPrefix(raw, "{{")
}

func documentShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
