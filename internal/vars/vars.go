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

// Expander resolves placeholders with one consistent set of dynamic values.
// Reuse an Expander for every field of the same request so repeated references
// to a built-in variable produce the same value.
type Expander struct {
	vars    []model.KV
	dynamic map[string]string
}

// NewExpander returns an Expander for vars.
func NewExpander(vars []model.KV) *Expander {
	return &Expander{vars: vars}
}

// Expand replaces every {{name}} in s (whitespace inside the braces is
// ignored) with its value. Built-in dynamic variables are evaluated when not
// shadowed by an explicit variable. Undefined, cyclic and depth-limited
// placeholders are left as written.
func Expand(s string, vars []model.KV) string {
	return NewExpander(vars).Expand(s)
}

// Expand applies one consistent dynamic-value context to s.
func (e *Expander) Expand(s string) string {
	return e.walk(s, 0, nil, nil)
}

// Diagnose returns distinct (name, kind) pairs in first encounter order,
// following the same substitutions as Expand without evaluating dynamic values.
// TooDeep means the depth limit prevented even inspecting that reference.
func Diagnose(s string, vars []model.KV) []Diagnostic {
	return NewExpander(vars).Diagnose(s)
}

// Diagnose collects distinct diagnostics from s without evaluating dynamic values.
func (e *Expander) Diagnose(s string) []Diagnostic {
	var out []Diagnostic
	seen := make(map[Diagnostic]bool)
	e.walk(s, 0, nil, func(d Diagnostic) {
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
func (e *Expander) walk(s string, depth int, visiting map[string]bool, report func(Diagnostic)) string {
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
			if v, ok := Lookup(e.vars, name); ok {
				if strings.Contains(v, "{{") {
					if visiting == nil {
						visiting = make(map[string]bool, 4)
					}
					visiting[name] = true
					v = e.walk(v, depth+1, visiting, report)
					delete(visiting, name)
				}
				replacement = v
			} else if report == nil {
				if v, ok := e.dynamicValue(name); ok {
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

func (e *Expander) dynamicValue(name string) (string, bool) {
	if v, ok := e.dynamic[name]; ok {
		return v, true
	}
	v, ok := LookupDynamic(name)
	if !ok {
		return "", false
	}
	if e.dynamic == nil {
		e.dynamic = make(map[string]string, 4)
	}
	e.dynamic[name] = v
	return v, true
}

// ExpandKVs returns a copy of kvs with keys and values expanded.
func ExpandKVs(kvs []model.KV, vars []model.KV) []model.KV {
	return NewExpander(vars).ExpandKVs(kvs)
}

// ExpandKVs applies one dynamic-value context to every key and value.
func (e *Expander) ExpandKVs(kvs []model.KV) []model.KV {
	out := make([]model.KV, len(kvs))
	for i, kv := range kvs {
		kv.Key, kv.Value = e.Expand(kv.Key), e.Expand(kv.Value)
		out[i] = kv
	}
	return out
}

// Apply returns a copy of req with every user-editable string expanded:
// URL, params, headers, body text/form/urlencoded/file path and auth fields.
func Apply(req model.Request, vars []model.KV) model.Request {
	return NewExpander(vars).Apply(req)
}

// Apply expands req with one consistent set of dynamic values.
func (e *Expander) Apply(req model.Request) model.Request {
	r := req.Clone()
	r.URL = e.Expand(r.URL)
	r.Params = e.ExpandKVs(r.Params)
	r.Headers = e.ExpandKVs(r.Headers)
	r.Body.Text = e.Expand(r.Body.Text)
	r.Body.ContentType = e.Expand(r.Body.ContentType)
	r.Body.FilePath = e.Expand(r.Body.FilePath)
	r.Body.URLEncoded = e.ExpandKVs(r.Body.URLEncoded)
	for i := range r.Body.Form {
		r.Body.Form[i].Key = e.Expand(r.Body.Form[i].Key)
		r.Body.Form[i].Value = e.Expand(r.Body.Form[i].Value)
	}
	a := &r.Auth
	a.Token = e.Expand(a.Token)
	a.Username = e.Expand(a.Username)
	a.Password = e.Expand(a.Password)
	a.Key = e.Expand(a.Key)
	a.Value = e.Expand(a.Value)
	return r
}
