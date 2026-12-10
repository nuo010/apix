package gui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestParseVarTokens(t *testing.T) {
	got := parseVarTokens("{{scheme}}://{{ host }}/api/{{}}/{}/{{id}}/{{unclosed", nil)
	if len(got) != 3 {
		t.Fatalf("got %d tokens (%+v), want 3", len(got), got)
	}
	if got[0].Name != "scheme" || got[0].Start != 0 || got[0].End != 10 {
		t.Fatalf("token[0] = %+v", got[0])
	}
	if got[1].Name != "host" || got[1].Start != 13 || got[1].End != 23 {
		t.Fatalf("token[1] = %+v", got[1])
	}
	if got[2].Name != "id" {
		t.Fatalf("token[2] = %+v", got[2])
	}
}

func TestResolveVarInfoPrecedenceAndScopes(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	h.App.S = i18n.For(i18n.En)

	// Add global variable.
	if err := h.App.ensureP1().globals.Save([]model.KV{
		{Key: "host", Value: "global.example.test", Description: "Global host"},
		{Key: "shared", Value: "from-global"},
	}); err != nil {
		t.Fatal(err)
	}

	// Add collection with variable overriding "shared" and nested "baseUrl".
	col, err := h.Svc.Collections.Create("API Suite")
	if err != nil {
		t.Fatal(err)
	}
	col.Variables = []model.KV{
		{Key: "shared", Value: "from-collection", Description: "Collection override"},
		{Key: "baseUrl", Value: "https://{{host}}"},
	}
	if err := h.Svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}

	// Add environment overriding "host" and having a disabled "shared".
	env, err := h.Svc.Environments.Create("Dev")
	if err != nil {
		t.Fatal(err)
	}
	env.Variables = []model.KV{
		{Key: "host", Value: "dev.example.test", Description: "Dev host"},
		{Key: "shared", Value: "disabled-env", Disabled: true},
	}
	if err := h.Svc.Environments.Save(env); err != nil {
		t.Fatal(err)
	}
	h.App.selectEnvironment(col.ID, env.ID)

	tab := h.App.Active()
	tab.CollectionID = col.ID

	// Env wins over global.
	hostInfo := h.App.resolveVarInfo(tab, "host")
	if hostInfo.Status != varStatusResolved || hostInfo.Value != "dev.example.test" || hostInfo.Description != "Dev host" || !strings.Contains(hostInfo.Scope, "Dev") {
		t.Fatalf("hostInfo = %+v", hostInfo)
	}

	// Disabled env var does not shadow collection var.
	sharedInfo := h.App.resolveVarInfo(tab, "shared")
	if sharedInfo.Status != varStatusResolved || sharedInfo.Value != "from-collection" || !strings.Contains(sharedInfo.Scope, "API Suite") {
		t.Fatalf("sharedInfo = %+v", sharedInfo)
	}

	// Nested variable expands using effective scope.
	baseInfo := h.App.resolveVarInfo(tab, "baseUrl")
	if baseInfo.Status != varStatusResolved || baseInfo.RawValue != "https://{{host}}" || baseInfo.Value != "https://dev.example.test" {
		t.Fatalf("baseInfo = %+v", baseInfo)
	}

	// Dynamic variable resolves as dynamic.
	dynInfo := h.App.resolveVarInfo(tab, "$uuid")
	if dynInfo.Status != varStatusDynamic || dynInfo.Value == "" {
		t.Fatalf("dynInfo = %+v", dynInfo)
	}

	// Missing variable resolves as unresolved.
	missingInfo := h.App.resolveVarInfo(tab, "doesNotExist")
	if missingInfo.Status != varStatusUnresolved || !missingInfo.HasEnv {
		t.Fatalf("missingInfo = %+v", missingInfo)
	}
}

func TestVarURLCompletionInsertsAtCaret(t *testing.T) {
	h := newHarness(t)
	env, err := h.Svc.Environments.Create("Development")
	authMust(t, err)
	env.Variables = []model.KV{{Key: "baseURL", Value: "https://example.test"}, {Key: "baseUnused", Disabled: true}}
	authMust(t, h.Svc.Environments.Save(env))
	h.App.selectEnvironment("", env.ID)
	tab := h.App.Active()
	requestRepaint(h)
	requestType(h, h.App.S.Request.URL, "{{base", true)
	if !h.shows("baseURL") || h.shows("baseUnused") || !h.shows("https://example.test") {
		t.Fatal("variable suggestions did not show enabled names and value previews")
	}
	authMust(t, h.D.Key(gfx.KeyEnter, 0))
	if tab.Request.URL != "{{baseURL}}" || tab.Sending {
		t.Fatalf("completion should insert a reference without sending, URL = %q", tab.Request.URL)
	}
	authMust(t, h.D.Type("/items/{{$u"))
	collectionsOption(h, "$uuid")
	if tab.Request.URL != "{{baseURL}}/items/{{$uuid}}" {
		t.Fatalf("mouse completion did not preserve preceding URL: %q", tab.Request.URL)
	}
}

func TestVarTableCompletion(t *testing.T) {
	for _, section := range []string{"Headers", "Params", "Body"} {
		for _, cell := range []string{"Key", "Value"} {
			for _, existing := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/existing=%t", section, cell, existing), func(t *testing.T) {
					h := newHarness(t)
					requestEnglish(h)
					env, err := h.Svc.Environments.Create("Development")
					authMust(t, err)
					env.Variables = []model.KV{{Key: "testToken", Value: "test-preview"}, {Key: "testDisabled", Disabled: true}}
					authMust(t, h.Svc.Environments.Save(env))
					h.App.selectEnvironment("", env.ID)
					tab := h.App.Active()
					var rows *[]model.KV
					switch section {
					case "Headers":
						rows = &tab.Request.Headers
					case "Params":
						rows = &tab.Request.Params
					case "Body":
						tab.Request.Body.Mode = model.BodyURLEncoded
						rows = &tab.Request.Body.URLEncoded
					}
					if existing {
						*rows = []model.KV{{Key: "X-Test", Value: "old"}}
					}
					requestRepaint(h)
					h.click(section)
					requestType(h, cell, "{", true)
					authMust(t, h.D.Type("{"))
					if !h.shows("testToken") || h.shows("testDisabled") {
						t.Fatal("typing {{ did not show enabled environment variables")
					}
					authMust(t, h.D.Type("testT"))
					if !h.shows("testToken") || h.shows("$uuid") {
						t.Fatal("suggestions did not filter by the typed prefix")
					}
					authMust(t, h.D.Key(gfx.KeyTab, 0))
					if len(*rows) == 0 {
						t.Fatal("completion did not preserve the edited row")
					}
					got := (*rows)[0].Value
					if cell == "Key" {
						got = (*rows)[0].Key
					}
					if got != "{{testToken}}" || !tab.Dirty || tab.Sending || slices.Contains(h.hitLabels(), "testToken") {
						t.Fatalf("completion did not insert and close without sending: value=%q dirty=%t sending=%t", got, tab.Dirty, tab.Sending)
					}
				})
			}
		}
	}
}

func TestVarHeaderCompletionPreservesCaretAndSuffix(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	env, err := h.Svc.Environments.Create("Development")
	authMust(t, err)
	env.Variables = []model.KV{{Key: "testFirst", Value: "first"}, {Key: "testLast", Value: "last"}}
	authMust(t, h.Svc.Environments.Save(env))
	h.App.selectEnvironment("", env.ID)
	tab := h.App.Active()
	tab.Request.Headers = []model.KV{{Key: "X-Test"}}
	h.click("Headers")
	requestType(h, "Value", "前缀 /suffix", true)
	authMust(t, h.D.SelectText(3, 3))
	authMust(t, h.D.Type("{{test"))
	field := &h.App.requestTab(tab).headers.rows[0].varValue
	if field.native.Editor.Caret() != 9 || len(field.completions) != 2 {
		t.Fatalf("typing moved the caret or lost suggestions: caret=%d candidates=%v", field.native.Editor.Caret(), field.completions)
	}
	authMust(t, h.D.Key(gfx.KeyDown, 0))
	authMust(t, h.D.Key(gfx.KeyEnter, 0))
	if got := tab.Request.Headers[0].Value; got != "前缀 {{testFirst}}/suffix" {
		t.Fatalf("keyboard completion lost surrounding text: %q", got)
	}
	if field.native.Editor.Caret() != len([]rune("前缀 {{testFirst}}")) || tab.Sending {
		t.Fatal("accepting completion moved the caret to the end or sent the request")
	}
	requestType(h, "Value", "前缀 {{te}}/suffix", true)
	authMust(t, h.D.SelectText(7, 7))
	authMust(t, h.D.Type("stL"))
	collectionsOption(h, "testLast")
	if got := tab.Request.Headers[0].Value; got != "前缀 {{testLast}}/suffix" {
		t.Fatalf("mouse completion duplicated closing braces or lost the suffix: %q", got)
	}
	requestType(h, "Value", "{{test", true)
	authMust(t, h.D.Key(gfx.KeyEscape, 0))
	requestRepaint(h)
	if len(field.completions) != 0 {
		t.Fatal("Escape did not keep suggestions dismissed")
	}
	authMust(t, h.D.Type("L"))
	if len(field.completions) != 1 || field.completions[0].name != "testLast" {
		t.Fatal("editing after Escape did not reopen filtered suggestions")
	}
	authMust(t, h.D.Type("missing"))
	if len(field.completions) != 0 {
		t.Fatal("unmatched prefix should not show suggestions")
	}
	tab.Request.Headers[0].Value = "external replacement"
	requestRepaint(h)
	if field.Text() != "external replacement" || len(field.completions) != 0 {
		t.Fatal("external model update did not replace the field cleanly")
	}
}

func TestVarHeaderCompletionScopesAndPreviews(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	requestEnglish(h)
	authMust(t, h.App.ensureP1().globals.Save([]model.KV{
		{Key: "shared", Value: "global-shadowed"},
		{Key: "globalOnly", Value: "global-preview"},
	}))
	col, err := h.Svc.Collections.Create("API Suite")
	authMust(t, err)
	col.Variables = []model.KV{
		{Key: "shared", Value: "collection-shadowed"},
		{Key: "collectionOnly", Value: "collection-preview"},
	}
	authMust(t, h.Svc.Collections.Save(col))
	env, err := h.Svc.Environments.Create("Development")
	authMust(t, err)
	env.Variables = []model.KV{
		{Key: "shared", Value: "earlier-shadowed"},
		{Key: "shared", Value: "environment-preview"},
		{Key: "collectionOnly", Value: "disabled-preview", Disabled: true},
	}
	authMust(t, h.Svc.Environments.Save(env))
	h.App.selectEnvironment(col.ID, env.ID)
	tab := h.App.Active()
	tab.CollectionID = col.ID
	tab.Request.Headers = []model.KV{{Key: "X-Test"}}
	h.click("Headers")
	requestType(h, "Value", "{{", true)
	field := &h.App.requestTab(tab).headers.rows[0].varValue
	want := []struct{ name, detail, badge string }{
		{"shared", "environment-preview", "E"},
		{"collectionOnly", "collection-preview", "C"},
		{"globalOnly", "global-preview", "G"},
	}
	for _, expected := range want {
		count := 0
		for _, candidate := range field.completions {
			if candidate.name == expected.name {
				count++
				if candidate.detail != expected.detail || candidate.badge != expected.badge || !h.shows(expected.detail) {
					t.Fatalf("wrong scope or preview: %+v", candidate)
				}
			}
		}
		if count != 1 {
			t.Fatalf("expected one suggestion for %q, got %d", expected.name, count)
		}
	}
	collectionsOption(h, "shared")
	if got := tab.Request.Headers[0].Value; got != "{{shared}}" {
		t.Fatalf("clicking one of multiple candidates inserted %q", got)
	}
	requestType(h, "Value", "{{", true)
	for _, excluded := range []string{"global-shadowed", "collection-shadowed", "earlier-shadowed", "disabled-preview"} {
		if h.shows(excluded) {
			t.Fatalf("suggestions included overridden or disabled value %q", excluded)
		}
	}
	requestType(h, "Value", "{{$u", true)
	if len(field.completions) != 1 || field.completions[0].name != "$uuid" || field.completions[0].badge != "$" {
		t.Fatalf("missing built-in suggestion: %+v", field.completions)
	}
	for _, builtin := range h.App.builtinVariableDescriptions() {
		if builtin.Key == "$uuid" && (field.completions[0].detail != builtin.Value || !h.shows(builtin.Value)) {
			t.Fatal("built-in suggestion did not show its description")
		}
	}
}

func TestVarHeaderCompletionWaitsForIMECommit(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	env, err := h.Svc.Environments.Create("Development")
	authMust(t, err)
	env.Variables = []model.KV{{Key: "变量", Value: "preview"}}
	authMust(t, h.Svc.Environments.Save(env))
	h.App.selectEnvironment("", env.ID)
	tab := h.App.Active()
	tab.Request.Headers = []model.KV{{Key: "X-Test"}}
	h.click("Headers")
	requestType(h, "Value", "{{", true)
	authMust(t, h.D.Compose("bian"))
	field := &h.App.requestTab(tab).headers.rows[0].varValue
	if _, composing := field.native.Editor.Composition(); !composing || len(field.completions) != 0 || tab.Request.Headers[0].Value != "{{" {
		t.Fatal("table synchronization committed unfinished IME text or showed suggestions")
	}
	authMust(t, h.D.Type("变"))
	if len(field.completions) != 1 || field.completions[0].name != "变量" {
		t.Fatal("committing IME text did not reopen suggestions")
	}
	authMust(t, h.D.Key(gfx.KeyEnter, 0))
	if tab.Request.Headers[0].Value != "{{变量}}" {
		t.Fatalf("completion after IME commit = %q", tab.Request.Headers[0].Value)
	}
}

func TestVarURLBarSupportsDragSelection(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.URL = "https://example.test/very/long/path/1234567890"
	requestRepaint(h)
	field := requestField(h, h.App.S.Request.URL, 0).Bounds
	x1, x2 := field.X+Space6, field.X+Space6*8
	y := field.Y + field.Height/2
	if err := h.D.Press(x1, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Move(x2, y); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Release(x2, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	editor := h.App.requestTab(tab).urlField.native.Editor
	checkCopy := func() {
		t.Helper()
		selection := editor.Selection()
		if selection.Start == selection.End || selection.End-selection.Start == editor.RuneCount() {
			t.Fatalf("expected a partial URL selection, got %+v", selection)
		}
		_, err := h.D.ShortcutChord(ui.Primary, 'c')
		authMust(t, err)
		if want := string([]rune(tab.Request.URL)[selection.Start:selection.End]); h.D.Clipboard() != want {
			t.Fatalf("copied %q, want %q", h.D.Clipboard(), want)
		}
	}
	checkCopy()
	authMust(t, h.D.ClickCount(field.X+3*Space6, y, 2))
	checkCopy()
}

func TestVarURLBarHighlightsAndHoverCardShowsInfo(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	h.App.S = i18n.For(i18n.Zh)

	env, err := h.Svc.Environments.Create("本地开发")
	if err != nil {
		t.Fatal(err)
	}
	env.Variables = []model.KV{
		{Key: "baseUrl", Value: "http://127.0.0.1:8080", Description: "本地测试服务地址"},
	}
	if err := h.Svc.Environments.Save(env); err != nil {
		t.Fatal(err)
	}
	h.App.selectEnvironment("", env.ID)

	tab := h.App.Active()
	tab.Request.URL = "{{baseUrl}}/users/{{missingVar}}"
	requestRepaint(h)

	st := h.App.requestTab(tab)
	if len(st.urlField.tokens) != 2 {
		t.Fatalf("urlField.tokens = %d, want 2", len(st.urlField.tokens))
	}
	tokBase := st.urlField.tokens[0]
	tokMissing := st.urlField.tokens[1]
	if tokBase.token.Name != "baseUrl" || tokBase.status != varStatusResolved || tokBase.rect.Width <= 0 {
		t.Fatalf("tokBase = %+v", tokBase)
	}
	if tokMissing.token.Name != "missingVar" || tokMissing.status != varStatusUnresolved || tokMissing.rect.Width <= 0 {
		t.Fatalf("tokMissing = %+v", tokMissing)
	}

	// Hover over {{baseUrl}} and wait past open delay.
	if err := h.D.Move(tokBase.rect.X+tokBase.rect.Width/2, tokBase.rect.Y+tokBase.rect.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Advance(varHoverOpenDelay + 20*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !h.shows("http://127.0.0.1:8080") {
		t.Fatalf("hover card did not show resolved value for baseUrl")
	}
	if !h.shows("本地测试服务地址") {
		t.Fatalf("hover card did not show variable description")
	}
	if !h.shows("本地开发") {
		t.Fatalf("hover card did not show environment scope")
	}

	// Slide pointer within the URL bar directly onto {{missingVar}}.
	if err := h.D.Move(tokMissing.rect.X+tokMissing.rect.Width/2, tokMissing.rect.Y+tokMissing.rect.Height/2); err != nil {
		t.Fatal(err)
	}
	if !h.shows("{{missingVar}}") || !h.shows(h.App.S.Request.VarUnresolvedHint) {
		t.Fatalf("hover card did not switch to unresolved variable info")
	}

	// Move pointer away and wait past close delay.
	if err := h.D.Move(2, 2); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Advance(varHoverCloseDelay + 20*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if h.shows(h.App.S.Request.VarUnresolvedHint) {
		t.Fatalf("hover card did not close after pointer left")
	}

	authMust(t, h.D.Click(tokBase.rect.X+tokBase.rect.Width/2, tokBase.rect.Y+tokBase.rect.Height/2))
	if !h.shows("http://127.0.0.1:8080") || !h.shows("本地开发") || tab.Request.URL != "{{baseUrl}}/users/{{missingVar}}" {
		t.Fatal("clicking the variable should reveal its environment value and preserve the URL")
	}
}

func TestVarHoverCardNoEnvironmentHint(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	h.App.S = i18n.For(i18n.Zh)

	tab := h.App.Active()
	tab.Request.URL = "{{baseUrl}}/health"
	requestRepaint(h)

	st := h.App.requestTab(tab)
	if len(st.urlField.tokens) != 1 {
		t.Fatalf("tokens = %d, want 1", len(st.urlField.tokens))
	}
	tok := st.urlField.tokens[0]
	if tok.status != varStatusUnresolved {
		t.Fatalf("status = %v, want unresolved", tok.status)
	}
	if err := h.D.Move(tok.rect.X+tok.rect.Width/2, tok.rect.Y+tok.rect.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Advance(varHoverOpenDelay + 20*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !h.shows("当前未选择环境") {
		t.Fatalf("hover card did not show no-environment hint")
	}
}

func TestVarHighlightInParamsAndJSONBody(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	h.App.S = i18n.For(i18n.En)

	env, err := h.Svc.Environments.Create("Prod")
	if err != nil {
		t.Fatal(err)
	}
	env.Variables = []model.KV{{Key: "token", Value: "secret-123"}}
	if err := h.Svc.Environments.Save(env); err != nil {
		t.Fatal(err)
	}
	h.App.selectEnvironment("", env.ID)

	tab := h.App.Active()
	tab.Request.Params = []model.KV{{Key: "auth", Value: "{{token}}"}}
	tab.Request.Body = model.Body{
		Mode: model.BodyJSON,
		Text: `{"token": "{{token}}", "missing": "{{nope}}"}`,
	}
	requestRepaint(h)

	st := h.App.requestTab(tab)
	if len(st.params.rows) != 2 || len(st.params.rows[0].varValue.tokens) != 1 {
		t.Fatalf("expected 1 variable token in param value, got rows=%d", len(st.params.rows))
	}
	tok := st.params.rows[0].varValue.tokens[0]
	if err := h.D.Move(tok.rect.X+tok.rect.Width/2, tok.rect.Y+tok.rect.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Advance(varHoverOpenDelay + 20*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !h.shows("secret-123") {
		t.Fatalf("hover card did not show param variable value")
	}

	// Switch to Body tab and verify JSON highlight runs include resolved & unresolved colors.
	h.click("Body")
	h.pump()
	runs := st.jsonBody.highlight("", 0, tab.Request.Body.Text, nil)
	var sawResolved, sawUnresolved bool
	for _, r := range runs {
		if r.Color == h.App.theme.Primary {
			sawResolved = true
		}
		if r.Color == h.App.theme.Danger {
			sawUnresolved = true
		}
	}
	if !sawResolved || !sawUnresolved {
		t.Fatalf("JSON body highlight missing variable colors: sawResolved=%v sawUnresolved=%v", sawResolved, sawUnresolved)
	}
}

func TestParamValueScrollsWhenLongerThanTheField(t *testing.T) {
	h := newHarness(t)
	h.App.S = i18n.For(i18n.En)
	tab := h.App.Active()
	long := strings.Repeat("1379302952863027200,", 8)
	tab.Request.Params = []model.KV{{Key: "ids", Value: long}}
	requestRepaint(h)

	field := &h.App.requestTab(tab).params.rows[0].varValue
	if field.maxScroll <= 0 || field.viewWidth <= 0 {
		t.Fatalf("long parameter did not overflow the value field: scroll=%v width=%v", field.maxScroll, field.viewWidth)
	}
	before, _ := field.placement.OffsetAt(gfx.Point{X: field.viewLeft + 4, Y: field.textBounds.Y + field.textBounds.Height/2})
	if err := h.D.Scroll(gfx.ScrollEvent{X: field.viewLeft + 8, Y: field.textBounds.Y + 4, DeltaX: field.maxScroll, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if field.scrollX <= 0 {
		t.Fatal("horizontal scroll did not move the parameter value")
	}
	after, ok := field.placement.OffsetAt(gfx.Point{X: field.viewLeft + 4, Y: field.textBounds.Y + field.textBounds.Height/2})
	if !ok || after <= before {
		t.Fatalf("scrolled value still maps the left edge to %d, was %d", after, before)
	}
}
