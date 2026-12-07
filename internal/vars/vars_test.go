package vars

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/apix/apix/internal/model"
)

var env = []model.KV{
	{Key: "host", Value: "a.example"},
	{Key: "token", Value: "old"},
	{Key: "token", Value: "new"},
	{Key: "off", Value: "x", Disabled: true},
}

func TestExpand(t *testing.T) {
	cases := map[string]string{
		"https://{{host}}/v1":     "https://a.example/v1",
		"{{ host }}":              "a.example",
		"Bearer {{token}}":        "Bearer new",
		"{{missing}} and {{off}}": "{{missing}} and {{off}}",
		"no vars":                 "no vars",
		"{{unclosed":              "{{unclosed",
		"{{}}":                    "{{}}",
	}
	for in, want := range cases {
		if got := Expand(in, env); got != want {
			t.Errorf("Expand(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUnresolved(t *testing.T) {
	got := Unresolved("{{host}}/{{a}}/{{b}}/{{a}}", env)
	if !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("got %v", got)
	}
}

func TestDiagnoseDistinguishesPlaceholderFailures(t *testing.T) {
	values := []model.KV{
		{Key: "alias", Value: "prefix-{{ missing }}-{{self}}-{{v0}}-{{ $uuid }}"},
		{Key: "self", Value: "{{self}}"},
		{Key: "a", Value: "{{b}}"},
		{Key: "b", Value: "{{a}}"},
		{Key: "missing", Value: "ignored", Disabled: true},
	}
	for i := range MaxExpandDepth {
		values = append(values, model.KV{Key: fmt.Sprintf("v%d", i), Value: fmt.Sprintf("{{v%d}}", i+1)})
	}
	values = append(values, model.KV{Key: "v10", Value: "done"})
	input := "{{alias}}/{{a}}/{{ missing }}/{{v9}}/{{}}/{{unclosed"
	want := []Diagnostic{{"missing", Undefined}, {"self", Cyclic}, {"v9", TooDeep}, {"a", Cyclic}}
	if got := Diagnose(input, values); !reflect.DeepEqual(got, want) {
		t.Fatalf("diagnostics = %+v, want %+v", got, want)
	}
	if got := Unresolved(input, values); !reflect.DeepEqual(got, []string{"missing"}) {
		t.Fatalf("legacy unresolved = %v", got)
	}
	if got := Expand("{{v0}}/{{v1}}/{{ missing }}/{{a}}", values); got != "{{v10}}/done/{{ missing }}/{{a}}" {
		t.Fatalf("expansion changed: %q", got)
	}
	if got := Diagnose("{{v0}}/{{v1}}", values); !reflect.DeepEqual(got, []Diagnostic{{"v10", TooDeep}}) {
		t.Fatalf("depth boundary = %+v", got)
	}
}

func TestApplyDoesNotTouchOriginal(t *testing.T) {
	req := model.NewRequest("1")
	req.URL = "https://{{host}}"
	req.Headers = []model.KV{{Key: "Authorization", Value: "Bearer {{token}}"}}
	out := Apply(req, env)
	if out.URL != "https://a.example" || out.Headers[0].Value != "Bearer new" {
		t.Fatalf("unexpected %+v", out)
	}
	if req.Headers[0].Value != "Bearer {{token}}" {
		t.Fatal("Apply modified the original request")
	}
}
