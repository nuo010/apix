// Package vars substitutes {{name}} placeholders, supporting nested variable
// references (with cycle detection and depth cap) and built-in dynamic variables.
package vars

import (
	"strings"

	"github.com/apix/apix/internal/model"
)

// MaxExpandDepth caps recursive variable expansion to prevent runaway nesting.
const MaxExpandDepth = 10

// Lookup returns the value of the last enabled variable named name, so that
// later scopes (e.g. environment after collection after global) override earlier ones.
func Lookup(vars []model.KV, name string) (string, bool) {
	for i := len(vars) - 1; i >= 0; i-- {
		if !vars[i].Disabled && vars[i].Key == name {
			return vars[i].Value, true
		}
	}
	return "", false
}

// IssueKind identifies why a placeholder was left unexpanded.
type IssueKind uint8

const (
	Undefined IssueKind = iota + 1
	Cyclic
	TooDeep
)

// Diagnostic identifies the placeholder where expansion stopped, not its value.
type Diagnostic struct {
	Name string
	Kind IssueKind
}

// Expand replaces every {{name}} in s (whitespace inside the braces is
// ignored) with its value. Built-in dynamic variables are evaluated when not
// shadowed by an explicit variable. Undefined, cyclic and depth-limited
// placeholders are left as written.
func Expand(s string, vars []model.KV) string {
	return walk(s, vars, 0, nil, nil)
}

// Diagnose returns distinct (name, kind) pairs in first encounter order,
// following the same substitutions as Expand without evaluating dynamic values.
// TooDeep means the depth limit prevented even inspecting that reference.
func Diagnose(s string, vars []model.KV) []Diagnostic {
	var out []Diagnostic
	seen := make(map[Diagnostic]bool)
	walk(s, vars, 0, nil, func(d Diagnostic) {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	})
	return out
}

// Unresolved returns distinct undefined names only, preserving the contract
// used by callers that report or replace missing variables.
func Unresolved(s string, vars []model.KV) []string {
	var out []string
	for _, d := range Diagnose(s, vars) {
		if d.Kind == Undefined {
			out = append(out, d.Name)
		}
	}
	return out
}

// A nil report builds the expanded string; otherwise the same walk only
// classifies unresolved placeholders and never builds expanded values.
func walk(s string, vars []model.KV, depth int, visiting map[string]bool, report func(Diagnostic)) string {
	if !strings.Contains(s, "{{") || (report == nil && depth >= MaxExpandDepth) {
		return s
	}
	var b strings.Builder
	for {
		start := strings.Index(s, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(s[start+2:], "}}")
		if end < 0 {
			break
		}
		end += start + 4
		name := strings.TrimSpace(s[start+2 : end-2])
		replacement := s[start:end]
		var kind IssueKind
		switch {
		case name == "":
		case depth >= MaxExpandDepth:
			kind = TooDeep
		case visiting[name]:
			kind = Cyclic
		default:
			if v, ok := Lookup(vars, name); ok {
				if strings.Contains(v, "{{") {
					if visiting == nil {
						visiting = make(map[string]bool, 4)
					}
					visiting[name] = true
					v = walk(v, vars, depth+1, visiting, report)
					delete(visiting, name)
				}
				replacement = v
			} else if report == nil {
				if v, ok := LookupDynamic(name); ok {
					replacement = v
				}
			} else if !IsDynamic(name) {
				kind = Undefined
			}
		}
		if report == nil {
			b.WriteString(s[:start])
			b.WriteString(replacement)
		} else if kind != 0 {
			report(Diagnostic{Name: name, Kind: kind})
		}
		s = s[end:]
	}
	if report == nil {
		b.WriteString(s)
		return b.String()
	}
	return ""
}

// ExpandKVs returns a copy of kvs with keys and values expanded.
func ExpandKVs(kvs []model.KV, vars []model.KV) []model.KV {
	out := make([]model.KV, len(kvs))
	for i, kv := range kvs {
		kv.Key, kv.Value = Expand(kv.Key, vars), Expand(kv.Value, vars)
		out[i] = kv
	}
	return out
}

// Apply returns a copy of req with every user-editable string expanded:
// URL, params, headers, body text/form/urlencoded/file path and auth fields.
func Apply(req model.Request, vars []model.KV) model.Request {
	r := req.Clone()
	r.URL = Expand(r.URL, vars)
	r.Params = ExpandKVs(r.Params, vars)
	r.Headers = ExpandKVs(r.Headers, vars)
	r.Body.Text = Expand(r.Body.Text, vars)
	r.Body.ContentType = Expand(r.Body.ContentType, vars)
	r.Body.FilePath = Expand(r.Body.FilePath, vars)
	r.Body.URLEncoded = ExpandKVs(r.Body.URLEncoded, vars)
	for i := range r.Body.Form {
		r.Body.Form[i].Key = Expand(r.Body.Form[i].Key, vars)
		r.Body.Form[i].Value = Expand(r.Body.Form[i].Value, vars)
	}
	a := &r.Auth
	a.Token = Expand(a.Token, vars)
	a.Username = Expand(a.Username, vars)
	a.Password = Expand(a.Password, vars)
	a.Key = Expand(a.Key, vars)
	a.Value = Expand(a.Value, vars)
	return r
}
