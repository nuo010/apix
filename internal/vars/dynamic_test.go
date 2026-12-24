package vars

import (
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/model"
)

func TestDynamicVariables(t *testing.T) {
	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	hexColorRe := regexp.MustCompile(`^#[0-9a-f]{6}$`)

	u1 := Expand("{{$uuid}}", nil)
	u2 := Expand("{{$guid}}", nil)
	if !uuidRe.MatchString(u1) || !uuidRe.MatchString(u2) || u1 == u2 {
		t.Fatalf("unexpected uuids: %q, %q", u1, u2)
	}

	ts := Expand("{{$timestamp}}", nil)
	parsedTS, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || parsedTS < time.Now().Unix()-60 || parsedTS > time.Now().Unix()+60 {
		t.Fatalf("unexpected timestamp: %q (%v)", ts, err)
	}

	iso := Expand("{{$isoTimestamp}}", nil)
	if _, err := time.Parse(time.RFC3339, iso); err != nil {
		t.Fatalf("invalid isoTimestamp %q: %v", iso, err)
	}

	ri := Expand("{{$randomInt}}", nil)
	n, err := strconv.Atoi(ri)
	if err != nil || n < 0 || n > 1000 {
		t.Fatalf("unexpected randomInt: %q", ri)
	}

	rb := Expand("{{$randomBoolean}}", nil)
	if rb != "true" && rb != "false" {
		t.Fatalf("unexpected randomBoolean: %q", rb)
	}

	hc := Expand("{{$randomHexColor}}", nil)
	if !hexColorRe.MatchString(hc) {
		t.Fatalf("unexpected randomHexColor: %q", hc)
	}

	an := Expand("{{$randomAlphaNumeric}}", nil)
	if len(an) != 1 {
		t.Fatalf("unexpected randomAlphaNumeric: %q", an)
	}

	// Explicit user variable overrides dynamic variable if defined.
	override := Expand("{{$uuid}}", []model.KV{{Key: "$uuid", Value: "custom-uuid"}})
	if override != "custom-uuid" {
		t.Fatalf("override = %q, want custom-uuid", override)
	}

	// Built-in dynamic variables are not reported as unresolved.
	unresolved := Unresolved("https://example.com/{{$uuid}}/{{$timestamp}}/{{missing}}", nil)
	if !reflect.DeepEqual(unresolved, []string{"missing"}) {
		t.Fatalf("unresolved = %v, want [missing]", unresolved)
	}
}

func TestExpanderReusesDynamicValues(t *testing.T) {
	e := NewExpander(nil)
	uuid := e.Expand("{{$uuid}}")
	if got := e.Expand("{{prefix}}/{{$uuid}}?id={{$uuid}}"); !strings.HasSuffix(got, uuid+"?id="+uuid) {
		t.Fatalf("repeated dynamic values differ: %q, want %q", got, uuid)
	}
	if other := NewExpander(nil).Expand("{{$uuid}}"); other == uuid {
		t.Fatal("separate expanders reused a dynamic value")
	}
}

func TestNestedVariableExpansion(t *testing.T) {
	scope := []model.KV{
		{Key: "scheme", Value: "https"},
		{Key: "host", Value: "api.example.com"},
		{Key: "baseUrl", Value: "{{scheme}}://{{host}}"},
		{Key: "version", Value: "v2"},
		{Key: "endpoint", Value: "{{baseUrl}}/api/{{version}}"},
	}
	got := Expand("{{endpoint}}/users?req={{$randomInt}}", scope)
	if !strings.HasPrefix(got, "https://api.example.com/api/v2/users?req=") {
		t.Fatalf("nested expand = %q", got)
	}
	if strings.Contains(got, "{{") {
		t.Fatalf("leftover placeholders in %q", got)
	}
}

func TestNestedCycleDetection(t *testing.T) {
	// Direct cycle: a -> {{a}}
	direct := []model.KV{{Key: "a", Value: "prefix-{{a}}"}}
	if got := Expand("{{a}}", direct); got != "prefix-{{a}}" {
		t.Fatalf("direct cycle = %q, want prefix-{{a}}", got)
	}

	// Indirect cycle: a -> {{b}}, b -> {{a}}
	indirect := []model.KV{
		{Key: "a", Value: "A({{b}})"},
		{Key: "b", Value: "B({{a}})"},
	}
	if got := Expand("{{a}}", indirect); got != "A(B({{a}}))" {
		t.Fatalf("indirect cycle = %q, want A(B({{a}}))", got)
	}

	// Unresolved must also terminate cleanly on cycles.
	if u := Unresolved("{{a}}/{{missing}}", indirect); !reflect.DeepEqual(u, []string{"missing"}) {
		t.Fatalf("unresolved on cycle = %v, want [missing]", u)
	}
}

func TestNestedMaxDepthCap(t *testing.T) {
	var chain []model.KV
	for i := 0; i <= MaxExpandDepth+3; i++ {
		key := "v" + strconv.Itoa(i)
		next := "v" + strconv.Itoa(i+1)
		chain = append(chain, model.KV{Key: key, Value: "{{" + next + "}}"})
	}
	chain = append(chain, model.KV{Key: "v" + strconv.Itoa(MaxExpandDepth+4), Value: "final"})
	got := Expand("{{v0}}", chain)
	// Must stop at MaxExpandDepth without infinite recursion and not reach "final".
	if got == "final" || !strings.HasPrefix(got, "{{v") {
		t.Fatalf("depth cap failed, got %q", got)
	}
}

func TestScopePrecedenceGlobalCollectionEnv(t *testing.T) {
	// Precedence: Global < Collection < Environment
	combined := []model.KV{
		{Key: "base", Value: "global-base"},
		{Key: "onlyGlobal", Value: "g"},
		{Key: "base", Value: "col-base"},
		{Key: "onlyCol", Value: "c"},
		{Key: "base", Value: "env-base"},
	}
	if got := Expand("{{base}}|{{onlyCol}}|{{onlyGlobal}}", combined); got != "env-base|c|g" {
		t.Fatalf("precedence = %q, want env-base|c|g", got)
	}
}
