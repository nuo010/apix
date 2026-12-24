package model

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
)

type GlobalParameters struct {
	Params  []KV `json:"params,omitempty"`
	Headers []KV `json:"headers,omitempty"`
	Body    Body `json:"body"`
}

func (g *GlobalParameters) Clone() *GlobalParameters {
	if g == nil {
		return nil
	}
	r := (Request{Params: g.Params, Headers: g.Headers, Body: g.Body}).Clone()
	return &GlobalParameters{Params: r.Params, Headers: r.Headers, Body: r.Body}
}

func (g *GlobalParameters) Equal(other *GlobalParameters) bool {
	if g == nil || other == nil {
		return g == other
	}
	return slices.Equal(g.Params, other.Params) && slices.Equal(g.Headers, other.Headers) && equalBody(g.Body, other.Body)
}

func equalBody(a, b Body) bool {
	return a.Mode == b.Mode && a.Text == b.Text && a.ContentType == b.ContentType && a.FilePath == b.FilePath &&
		slices.Equal(a.Form, b.Form) && slices.Equal(a.URLEncoded, b.URLEncoded)
}

func (s Settings) Clone() Settings {
	s.GlobalParameters = s.GlobalParameters.Clone()
	return s
}

func (s Settings) Equal(other Settings) bool {
	equal := s.GlobalParameters.Equal(other.GlobalParameters)
	s.GlobalParameters, other.GlobalParameters = nil, nil
	return equal && s == other
}

func ApplyGlobalParameters(req Request, g *GlobalParameters) Request {
	if g == nil || req.DisableGlobalParameters || req.Method == MethodGRPC {
		return req
	}
	r := req
	address := r.URL
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	var scheme string
	if len(g.Params) > 0 || g.Body.Mode != "" && g.Body.Mode != BodyNone {
		if u, err := url.Parse(address); err == nil {
			scheme = u.Scheme
			query, _ := url.ParseQuery(u.RawQuery)
			r.Params = mergeGlobalRows(g.Params, r.Params, false, func(key string) bool { return query.Has(key) || req.OmitsParam(key) })
		}
	}
	r.Headers = mergeGlobalRows(g.Headers, r.Headers, true, func(key string) bool {
		if req.OmitsHeader(key) {
			return true
		}
		switch r.Auth.Type {
		case AuthBearer, AuthBasic, AuthDigest:
			return key == "authorization"
		case AuthAPIKey:
			return r.Auth.In != APIKeyInQuery && strings.EqualFold(key, r.Auth.Key)
		}
		return false
	})
	if r.Method != "" && r.Method != MethodGet && r.Method != MethodHead && r.Method != MethodOptions &&
		(scheme == "http" || scheme == "https") {
		r.Body = mergeGlobalBody(g.Body, r.Body)
	}
	r.GlobalParametersApplied = len(r.Params) != len(req.Params) || len(r.Headers) != len(req.Headers) || !equalBody(r.Body, req.Body)
	return r
}

func mergeGlobalRows(global, own []KV, headers bool, blocked func(string) bool) []KV {
	if len(global) == 0 {
		return own
	}
	overridden := make(map[string]bool, len(own))
	keyOf := func(key string) string {
		if headers {
			return strings.ToLower(strings.TrimSpace(key))
		}
		return key
	}
	for _, row := range own {
		overridden[keyOf(row.Key)] = true
	}
	out := make([]KV, 0, len(global)+len(own))
	for _, row := range global {
		key := keyOf(row.Key)
		if !row.Disabled && key != "" && !overridden[key] && (blocked == nil || !blocked(key)) {
			out = append(out, row)
		}
	}
	return append(out, own...)
}

func mergeGlobalBody(global, own Body) Body {
	if global.Mode == "" || global.Mode == BodyNone || global.Mode == BodyBinary {
		return own
	}
	original := own
	if own.Mode == "" || own.Mode == BodyNone {
		own = Body{Mode: global.Mode}
	}
	if own.Mode != global.Mode {
		return own
	}
	switch own.Mode {
	case BodyURLEncoded:
		own.URLEncoded = mergeGlobalRows(global.URLEncoded, own.URLEncoded, false, nil)
		if len(own.URLEncoded) == 0 {
			return original
		}
	case BodyFormData:
		keys := make(map[string]bool)
		for _, row := range own.Form {
			keys[row.Key] = true
		}
		rows := make([]FormField, 0, len(global.Form)+len(own.Form))
		for _, row := range global.Form {
			if !row.Disabled && !row.File && row.Key != "" && !keys[row.Key] {
				rows = append(rows, row)
			}
		}
		if len(rows) == 0 {
			return original
		}
		own.Form = append(rows, own.Form...)
	case BodyJSON:
		if strings.TrimSpace(global.Text) == "" {
			return original
		}
		if strings.TrimSpace(own.Text) == "" {
			own.Text = global.Text
			return own
		}
		var defaults, fields map[string]json.RawMessage
		if json.Unmarshal([]byte(global.Text), &defaults) != nil || defaults == nil ||
			json.Unmarshal([]byte(own.Text), &fields) != nil || fields == nil {
			return own
		}
		changed := false
		for key, value := range defaults {
			if _, exists := fields[key]; !exists {
				fields[key] = value
				changed = true
			}
		}
		if changed {
			encoded, _ := json.Marshal(fields)
			own.Text = string(encoded)
		}
	case BodyRaw:
		if global.Text == "" || own.Text != "" || own.ContentType != "" && own.ContentType != global.ContentType {
			return original
		}
		own.Text, own.ContentType = global.Text, global.ContentType
	default:
		return original
	}
	return own
}
