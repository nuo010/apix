package gui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"

	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/update"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"github.com/vivaui/viva/ui"
)

func requestEnglish(h *harness) {
	h.App.S = i18n.For(i18n.En)
	requestRepaint(h)
}

func requestBodyMode(h *harness, mode string) {
	h.t.Helper()
	label := mode
	if mode == "JSON" || mode == "Raw" {
		label = "raw"
	}
	if slices.Contains(h.hitLabels(), h.App.S.Request.BodyMode) {
		h.click(h.App.S.Request.BodyMode)
	}
	h.click(label)
	if mode == "Raw" {
		h.click(h.App.S.Request.BodyFormat)
		h.click(h.App.S.Request.Text)
	} else if mode == "JSON" && h.App.Active().Request.Body.Mode != model.BodyJSON {
		h.t.Fatal("raw did not default to JSON")
	}
}

func requestRepaint(h *harness) {
	h.t.Helper()
	if err := h.D.Resize(1280, 800); err != nil {
		h.t.Fatal(err)
	}
}

// Fields and their enabled checkboxes intentionally share Common labels; find
// the editable field by role, just as assistive technology does.
func requestField(h *harness, label string, row int) gfx.Hit {
	h.t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label && hit.Role == gfx.RoleTextField {
			if row == 0 {
				return hit
			}
			row--
		}
	}
	h.t.Fatalf("missing field %q; have %q", label, h.hitLabels())
	return gfx.Hit{}
}

func requestType(h *harness, label, text string, replace bool) {
	h.t.Helper()
	requestTypeRow(h, label, 0, text, replace)
}

func requestTypeRow(h *harness, label string, row int, text string, replace bool) {
	h.t.Helper()
	hit := requestField(h, label, row)
	if err := h.D.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		h.t.Fatal(err)
	}
	if replace {
		if _, err := h.D.ShortcutChord(ui.Primary, 'a'); err != nil {
			h.t.Fatal(err)
		}
	}
	if err := h.D.Type(text); err != nil {
		h.t.Fatal(err)
	}
}

func requestCapture(h *harness) <-chan model.Request {
	requests := make(chan model.Request, 1)
	h.Svc.Requests.(*fake.Requests).Fn = func(ctx context.Context, req model.Request) (model.Response, error) {
		requests <- req
		return model.Response{StatusCode: 200, Status: "200 OK"}, nil
	}
	return requests
}

func requestSent(h *harness, requests <-chan model.Request) model.Request {
	h.t.Helper()
	h.click(h.App.S.Request.Send)
	h.waitFor("sent response", func() bool { return h.App.Active().Response != nil })
	select {
	case req := <-requests:
		return req
	default:
		h.t.Fatal("fake did not receive request")
		return model.Request{}
	}
}

func TestRequestTypedURLSendAndDirty(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	requests := requestCapture(h)
	h.typeInto("URL", "https://example.test/ping")
	if !h.App.Active().Dirty {
		t.Fatal("typing URL did not mark dirty")
	}
	if req := requestSent(h, requests); req.URL != "https://example.test/ping" {
		t.Fatalf("sent URL = %q", req.URL)
	}
	h.pump()
	if !h.shows("200 OK") {
		t.Fatal("response status missing")
	}
}

func TestRequestParamsSyncBothWays(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	h.typeInto("URL", "https://{{host}}/path#anchor")
	requestType(h, "Key", "q", false)
	requestType(h, "Value", "{{term}} hello", false)
	tab := h.App.Active()
	if want := "https://{{host}}/path?q={{term}}+hello#anchor"; tab.Request.URL != want {
		t.Fatalf("URL = %q, want %q", tab.Request.URL, want)
	}
	requestType(h, "URL", "https://{{host}}/path?x=one&x=two+words&token={{token}}#frag", true)
	want := []model.KV{{Key: "x", Value: "one"}, {Key: "x", Value: "two words"}, {Key: "token", Value: "{{token}}"}}
	if !reflect.DeepEqual(tab.Request.Params, want) {
		t.Fatalf("params = %#v", tab.Request.Params)
	}
	key := requestField(h, "Key", 0).Bounds
	value := requestField(h, "Value", 0).Bounds
	description := requestField(h, h.App.S.Request.Description, 0).Bounds
	second := requestField(h, "Key", 1).Bounds
	if key.Height > 28 || second.Y-key.Y > 29 || math.Abs(float64(value.Width-key.Width)) > 1 || math.Abs(float64(description.Width-key.Width)) > 1 {
		t.Fatalf("parameter table is not compact with equal columns: key=%+v value=%+v description=%+v next=%+v", key, value, description, second)
	}
	// Turning off a row removes only that value from the URL, retaining its row.
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role == gfx.RoleCheckbox {
			if err := h.D.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if !tab.Request.Params[0].Disabled || strings.Contains(tab.Request.URL, "x=one") {
		t.Fatalf("disabled param still in URL: %#v", tab.Request)
	}
	h.click("Delete")
	if len(tab.Request.Params) != 2 || tab.Request.Params[0].Value != "two words" {
		t.Fatalf("delete lost remaining row: %#v", tab.Request.Params)
	}
	requestType(h, "Value", "updated", true)
	if !strings.Contains(tab.Request.URL, "x=updated") {
		t.Fatalf("surviving row not editable: %s", tab.Request.URL)
	}
}

func TestRequestJSONBodyReachesServiceAndFormats(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	requests := requestCapture(h)
	h.click("Body")
	requestBodyMode(h, "JSON")
	body := `{"message":"hello","n":2}`
	h.typeInto("Body content", body)
	if req := requestSent(h, requests); req.Body.Mode != model.BodyJSON || req.Body.Text != body {
		t.Fatalf("body = %#v", req.Body)
	}
	h.App.Active().Dirty = false
	h.click("Format")
	if !strings.Contains(h.App.Active().Request.Body.Text, "\n  ") || !h.App.Active().Dirty {
		t.Fatal("format did not indent and mark dirty")
	}
	requestType(h, "Body content", "{bad", true)
	h.click("Format")
	if h.App.Active().Request.Body.Text != "{bad" || !h.shows("Invalid JSON") {
		t.Fatal("invalid JSON should stay editable and show error")
	}
}

func TestRequestJSONDraftHighlightsInBothThemes(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	h.click("Body")
	requestBodyMode(h, "JSON")
	draft := "{\n  \"名称\": \"测试\",\n  \"limit\": 2,\n  \"enabled\": true,"
	h.typeInto(h.App.S.Request.BodyText, draft)
	for _, mode := range []string{"light", "dark"} {
		h.App.ApplySettings(model.Settings{Language: "en", Theme: mode})
		requestRepaint(h)
		if got := h.App.Active().Request.Body.Text; got != draft {
			t.Fatalf("%s JSON draft = %q, want %q", mode, got, draft)
		}
		palette := h.App.palette
		want := map[gfx.Color]bool{palette.CodeKey: true, palette.CodeString: true, palette.CodeNumber: true, palette.CodeLiteral: true, palette.CodePunct: true}
		lineNumber := false
		for _, label := range h.D.Snapshot().Labels {
			lineNumber = lineNumber || (label.Value == "2" && label.Color == palette.CodeLineNo)
			for _, run := range label.Runs {
				delete(want, run.Color)
			}
		}
		if len(want) != 0 || !lineNumber {
			t.Errorf("%s draft missing syntax colors %v or line numbers (%t)", mode, want, lineNumber)
		}
	}
}

func TestRequestJSONBodyMultilineClipboardAndIME(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	h.click("Body")
	requestBodyMode(h, "JSON")
	h.click(h.App.S.Request.BodyText)
	draft := "{\n  \"key\": \""
	h.D.SetClipboard(draft)
	if _, err := h.D.ShortcutChord(ui.Primary, 'v'); err != nil {
		t.Fatal(err)
	}
	tab := h.App.Active()
	tab.Dirty = false
	if tab.Request.Body.Text != draft {
		t.Fatalf("pasted body = %q, want %q", tab.Request.Body.Text, draft)
	}
	if err := h.D.Compose("ceshi"); err != nil {
		t.Fatal(err)
	}
	if tab.Request.Body.Text != draft || tab.Dirty {
		t.Fatalf("uncommitted IME composition leaked into request: %q", tab.Request.Body.Text)
	}
	if err := h.D.Type(`测试"`); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Type("}"); err != nil {
		t.Fatal(err)
	}
	want := draft + "测试\"\n}"
	if tab.Request.Body.Text != want || !tab.Dirty {
		t.Fatalf("multiline body = %q, want %q", tab.Request.Body.Text, want)
	}
	for _, chord := range []rune{'a', 'c'} {
		if _, err := h.D.ShortcutChord(ui.Primary, chord); err != nil {
			t.Fatal(err)
		}
	}
	if got := h.D.Clipboard(); got != want {
		t.Fatalf("copied body = %q, want %q", got, want)
	}
}

func TestRequestAuthFieldsReachService(t *testing.T) {
	for _, kind := range []model.AuthType{model.AuthBearer, model.AuthBasic, model.AuthAPIKey, model.AuthDigest} {
		t.Run(string(kind), func(t *testing.T) {
			h := newHarness(t)
			requestEnglish(h)
			requests := requestCapture(h)
			h.click("Auth")
			var want model.Auth
			switch kind {
			case model.AuthBearer:
				authSelect(h, h.App.S.Request.Bearer)
				h.typeInto("Token", "secret-token")
				want = model.Auth{Type: kind, Token: "secret-token"}
			case model.AuthBasic:
				authSelect(h, h.App.S.Request.Basic)
				h.typeInto("Username", "alice")
				h.typeInto("Password", "secret-password")
				if hit := requestField(h, "Password", 0); !hit.Secure || hit.Value != "" {
					t.Fatal("password is exposed to accessibility")
				}
				want = model.Auth{Type: kind, Username: "alice", Password: "secret-password"}
			case model.AuthAPIKey:
				authSelect(h, h.App.S.Request.APIKey)
				h.typeInto("API key name", "X-Key")
				h.typeInto("API key value", "secret-key")
				h.click(h.App.S.Request.APIKeyLocation)
				collectionsOption(h, h.App.S.Request.InQuery)
				want = model.Auth{Type: kind, Key: "X-Key", Value: "secret-key", In: model.APIKeyInQuery}
			case model.AuthDigest:
				authSelect(h, h.App.S.Request.Digest)
				h.typeInto("Username", "alice")
				h.typeInto("Password", "secret-password")
				want = model.Auth{Type: kind, Username: "alice", Password: "secret-password"}
			}
			if got := requestSent(h, requests).Auth; got != want {
				t.Fatalf("auth = %#v, want %#v", got, want)
			}
		})
	}
}

func TestRequestCancelWhileSending(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	started, canceled := make(chan struct{}), make(chan struct{})
	h.Svc.Requests.(*fake.Requests).Fn = func(ctx context.Context, req model.Request) (model.Response, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return model.Response{}, ctx.Err()
	}
	sendBounds := collectionLayoutHit(t, h, h.App.S.Request.Send).Bounds
	h.click(h.App.S.Request.Send)
	h.waitFor("started request", func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})
	if !h.shows("Cancel") {
		t.Fatal("cancel is missing while sending")
	}
	if stop := collectionLayoutHit(t, h, h.App.S.Request.Cancel).Bounds; stop != sendBounds {
		t.Fatalf("button moved: %+v to %+v", sendBounds, stop)
	}
	h.click("Cancel")
	h.waitFor("cancellation", func() bool {
		select {
		case <-canceled:
			return true
		default:
			return false
		}
	})
	if h.App.Active().Sending || h.App.Active().Err != context.Canceled.Error() {
		t.Fatal("request did not cancel")
	}
	if len(h.Svc.History.List()) != 0 {
		t.Fatal("canceled request added to history")
	}
}

func TestRequestRawDefaultsToJSON(t *testing.T) {
	for _, width := range []int{960, 1280} {
		h := newHarness(t)
		requestEnglish(h)
		tab := h.App.Active()
		tab.Request.Body.Text = `{"saved":true}`
		tab.Request.Body.ContentType = "application/xml"
		h.click(h.App.S.Request.Body)
		studioResize(t, h, width, 800)
		requestBodyMode(h, "JSON")
		if b := tab.Request.Body; b.ContentType != "" || b.Text != `{"saved":true}` || !tab.Dirty {
			t.Fatalf("width %d: switching to raw did not preserve the draft and select JSON: %+v", width, b)
		}
	}
}

func TestRequestBodyModesAndBrowse(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	requests := requestCapture(h)
	h.click("Headers")
	requestType(h, "Key", "X-Test", false)
	requestType(h, "Value", "header-value", false)
	h.click("Body")
	requestBodyMode(h, "Raw")
	requestType(h, "Content type", "application/custom", true)
	h.typeInto("Body content", "raw text")
	if got := h.App.Active().Request.Body; got.ContentType != "application/custom" || got.Text != "raw text" {
		t.Fatalf("raw body = %#v", got)
	}
	requestBodyMode(h, "URL encoded")
	requestType(h, "Key", "name", false)
	requestType(h, "Value", "Alice", false)
	if req := requestSent(h, requests); len(req.Headers) != 1 || req.Headers[0].Value != "header-value" || len(req.Body.URLEncoded) != 1 || req.Body.URLEncoded[0].Value != "Alice" {
		t.Fatalf("header/form fields did not reach service: %#v", req)
	}
	requestBodyMode(h, "Form data")
	requestType(h, "Key", "upload", false)
	h.click("File")
	if err := h.D.QueueOpenFiles([]string{"C:/fixtures/upload.txt"}, nil); err != nil {
		t.Fatal(err)
	}
	h.click("Browse")
	if got := h.App.Active().Request.Body.Form[0]; got.Key != "upload" || !got.File || got.Value != "C:/fixtures/upload.txt" {
		t.Fatalf("form file = %#v", got)
	}
	requestBodyMode(h, "Binary")
	if err := h.D.QueueOpenFiles([]string{"C:/fixtures/body.bin"}, nil); err != nil {
		t.Fatal(err)
	}
	h.click("Browse")
	if h.App.Active().Request.Body.FilePath != "C:/fixtures/body.bin" {
		t.Fatal("binary picker did not set path")
	}
	if err := h.D.QueueOpenFiles(nil, errors.New("picker failed")); err != nil {
		t.Fatal(err)
	}
	h.click("Browse")
	if !h.shows("picker failed") {
		t.Fatal("picker error not shown")
	}
}

func TestFormDataDraftKeySurvivesRepaintAndColumnsAlign(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.Body = model.Body{Mode: model.BodyFormData, Form: []model.FormField{{Key: "keep", Value: "loaded"}}}
	tab.Dirty = false
	h.click(h.App.S.Request.Body)
	if err := h.D.Paint(); err != nil {
		t.Fatal(err)
	}
	if tab.Dirty {
		t.Fatal("showing a saved form dirtied the request")
	}
	if got := tab.Request.Body.Form; len(got) != 1 || got[0].Key != "keep" || got[0].Value != "loaded" {
		t.Fatalf("saved form = %+v", got)
	}

	requestType(h, h.App.S.Common.Key, "名称", true)
	if err := h.D.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if got := tab.Request.Body.Form; len(got) != 1 || got[0].Key != "名称" || got[0].Value != "loaded" || got[0].File {
		t.Fatalf("key did not commit across repaints: %+v", got)
	}
	if got := requestField(h, h.App.S.Common.Key, 0).Value; got != "名称" {
		t.Fatalf("key field after repaint = %q", got)
	}
	requestType(h, h.App.S.Common.Value, "alice", true)
	if err := h.D.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := tab.Request.Body.Form; len(got) != 1 || got[0].Value != "alice" {
		t.Fatalf("value = %+v", got)
	}

	requestTypeRow(h, h.App.S.Common.Key, 1, "upload", false)
	files := formRoleHits(h, h.App.S.Request.File, gfx.RoleRadio)
	if len(files) < 2 {
		t.Fatalf("file toggles = %d", len(files))
	}
	if err := h.D.Click(files[1].Bounds.X+files[1].Bounds.Width/2, files[1].Bounds.Y+files[1].Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Paint(); err != nil {
		t.Fatal(err)
	}
	got := tab.Request.Body.Form
	if len(got) != 2 || got[0].Key != "名称" || got[0].Value != "alice" || got[0].File || got[1].Key != "upload" || !got[1].File {
		t.Fatalf("rows after file toggle = %+v", got)
	}
	for _, theme := range []string{"light", "dark"} {
		h.App.ApplySettings(model.Settings{Theme: theme, Language: string(i18n.Zh)})
		requestRepaint(h)
		assertFormColumnsAligned(t, h)
	}
	studioResize(t, h, 960, 800)
	assertFormColumnsAligned(t, h)

	h.click(h.App.S.Common.Delete)
	if got := tab.Request.Body.Form; len(got) != 1 || got[0].Key != "upload" || !got[0].File {
		t.Fatalf("after delete = %+v", got)
	}
	requestTypeRow(h, h.App.S.Common.Key, 0, "pic", true)
	if err := h.D.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := tab.Request.Body.Form; len(got) != 1 || got[0].Key != "pic" || !got[0].File {
		t.Fatalf("file row key = %+v", got)
	}
	if err := h.D.QueueOpenFiles([]string{"C:/fixtures/upload.txt"}, nil); err != nil {
		t.Fatal(err)
	}
	h.click(h.App.S.Request.Browse)
	if got := tab.Request.Body.Form; len(got) != 1 || got[0].Key != "pic" || got[0].Value != "C:/fixtures/upload.txt" {
		t.Fatalf("browse = %+v", got)
	}
	draft := formRoleHits(h, h.App.S.Request.File, gfx.RoleRadio)
	if len(draft) < 2 {
		t.Fatalf("draft file toggle missing: %d", len(draft))
	}
	last := draft[len(draft)-1]
	if err := h.D.Click(last.Bounds.X+last.Bounds.Width/2, last.Bounds.Y+last.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if got := tab.Request.Body.Form; len(got) != 2 || got[1].Key != "" || !got[1].File || got[0].Key != "pic" {
		t.Fatalf("blank file row = %+v", got)
	}
}

func formRoleHits(h *harness, label string, role gfx.Role) []gfx.Hit {
	var out []gfx.Hit
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label && hit.Role == role {
			out = append(out, hit)
		}
	}
	return out
}

func assertFormColumnsAligned(t *testing.T, h *harness) {
	t.Helper()
	keys := formRoleHits(h, h.App.S.Common.Key, gfx.RoleTextField)
	texts := formRoleHits(h, h.App.S.Request.Text, gfx.RoleRadio)
	files := formRoleHits(h, h.App.S.Request.File, gfx.RoleRadio)
	if len(keys) < 2 || len(texts) != len(keys) || len(files) != len(keys) {
		t.Fatalf("form rows keys=%d text=%d file=%d", len(keys), len(texts), len(files))
	}
	near := func(a, b float32) bool {
		d := a - b
		return d < 0.6 && d > -0.6
	}
	for i := range keys {
		key, text, file := keys[i].Bounds, texts[i].Bounds, files[i].Bounds
		if !near(key.X, keys[0].Bounds.X) || !near(key.Width, keys[0].Bounds.Width) {
			t.Fatalf("key column row %d = %v, row 0 = %v", i, key, keys[0].Bounds)
		}
		if !near(text.X, texts[0].Bounds.X) || !near(text.Width, texts[0].Bounds.Width) || !near(file.X, files[0].Bounds.X) {
			t.Fatalf("mode column row %d text=%v file=%v, row 0 text=%v file=%v", i, text, file, texts[0].Bounds, files[0].Bounds)
		}
		if !near(text.Y, key.Y) || !near(text.Height, key.Height) || !near(file.Y, key.Y) || !near(file.Height, key.Height) {
			t.Fatalf("mode toggle not aligned with key on row %d: key=%v text=%v file=%v", i, key, text, file)
		}
		if text.X < key.X+key.Width-0.6 || file.X < text.X+text.Width-0.6 {
			t.Fatalf("mode toggle overlaps the key on row %d: key=%v text=%v file=%v", i, key, text, file)
		}
		if key.Width < 48 {
			t.Fatalf("key column too narrow: %v", key.Width)
		}
	}
	var valueX float32
	values := 0
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role != gfx.RoleTextField {
			continue
		}
		if hit.Label != h.App.S.Common.Value && hit.Label != h.App.S.Request.FilePath {
			continue
		}
		if values == 0 {
			valueX = hit.Bounds.X
		} else if !near(hit.Bounds.X, valueX) {
			t.Fatalf("value column x = %v, want %v (%s)", hit.Bounds.X, valueX, hit.Label)
		}
		if !near(hit.Bounds.Y, keys[values].Bounds.Y) || !near(hit.Bounds.Height, keys[values].Bounds.Height) {
			t.Fatalf("value not aligned with its key: value=%v key=%v", hit.Bounds, keys[values].Bounds)
		}
		values++
	}
	if values != len(keys) {
		t.Fatalf("value fields = %d, keys = %d", values, len(keys))
	}
}

func TestRequestBodyEditorFillsPanelHeight(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	h.click("Body")
	requestBodyMode(h, "JSON")
	var editor ui.Rect
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == h.App.S.Request.BodyText {
			editor = hit.Bounds
		}
	}
	if editor.Height < 150 {
		t.Fatalf("JSON editor height = %v, want a full-height editor", editor.Height)
	}
}

func TestRequestSectionsPerTabAndLanguages(t *testing.T) {
	h := newHarness(t)
	if !h.shows("发送") || !h.shows("参数") || !h.shows("保存") {
		t.Fatal("Chinese request controls missing")
	}
	requestEnglish(h)
	h.click("Auth")
	first := h.App.Active()
	second := h.App.NewTab()
	requestRepaint(h)
	if h.App.request.tabs[second.ID].section != requestParams {
		t.Fatal("new tab inherited section")
	}
	h.App.active = 0
	requestRepaint(h)
	if h.App.request.tabs[first.ID].section != requestAuth || !h.shows(h.App.S.Request.AuthType) {
		t.Fatal("tab forgot selected section")
	}
	h.App.S = i18n.For(i18n.Zh)
	requestRepaint(h)
	h.click(h.App.S.Request.AuthType)
	if !h.shows("认证") || !h.shows("基本认证") {
		t.Fatal("Chinese auth controls missing")
	}
}

func TestRequestEnterAndPrimaryEnterSend(t *testing.T) {
	for _, modifiers := range []gfx.Modifiers{0, ui.Primary} {
		t.Run(string(rune('0'+modifiers)), func(t *testing.T) {
			h := newHarness(t)
			requestEnglish(h)
			h.typeInto("URL", "https://example.test/enter")
			if err := h.D.Key(gfx.KeyEnter, modifiers); err != nil {
				t.Fatal(err)
			}
			h.waitFor("keyboard response", func() bool { return h.App.Active().Response != nil })
			if n := len(h.Svc.History.List()); n != 1 {
				t.Fatalf("shortcut sent %d requests", n)
			}
		})
	}
}

func TestRequestMethodAndPrimaryEnterFromBody(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	requests := requestCapture(h)
	h.click("Method")
	h.click("POST")
	if h.App.Active().Request.Method != model.MethodPost || !h.App.Active().Dirty {
		t.Fatal("method selection did not update request")
	}
	h.click("Body")
	requestBodyMode(h, "JSON")
	h.typeInto("Body content", `{"from":"shortcut"}`)
	if err := h.D.Key(gfx.KeyEnter, ui.Primary); err != nil {
		t.Fatal(err)
	}
	h.waitFor("body shortcut response", func() bool { return h.App.Active().Response != nil })
	select {
	case req := <-requests:
		if req.Method != model.MethodPost || req.Body.Text != `{"from":"shortcut"}` {
			t.Fatalf("shortcut request = %#v", req)
		}
	default:
		t.Fatal("shortcut did not send")
	}
}

func TestRequestMethodTriggerShowsOptions(t *testing.T) {
	h := newHarness(t)
	h.App.Active().Request.Method = model.MethodOptions
	requestRepaint(h)
	snapshot := h.D.Snapshot()
	var trigger gfx.Rect
	for _, hit := range snapshot.Hits {
		if hit.Role == gfx.RoleCombobox && hit.Label == h.App.S.Request.Method {
			trigger = hit.Bounds
			break
		}
	}
	if trigger.Width <= Space6*3 {
		t.Fatalf("method trigger is %v wide, still the width that clips OPTIONS", trigger.Width)
	}
	var label gfx.Rect
	found := false
	for _, item := range snapshot.Labels {
		if item.Value != string(model.MethodOptions) || item.Bounds.X < trigger.X || item.Bounds.X >= trigger.Right() ||
			item.Bounds.Y < trigger.Y || item.Bounds.Y >= trigger.Bottom() {
			continue
		}
		label, found = item.Bounds, true
		break
	}
	if !found {
		t.Fatal("OPTIONS is not painted in the method trigger")
	}
	if label.Right() > trigger.Right()-Space2-compactIconSize+1 {
		t.Fatalf("OPTIONS ends at %v, under the chevron that starts by %v", label.Right(), trigger.Right()-Space2-compactIconSize)
	}
}

func TestRequestMethodTriggerDrawsSelectedValueOnce(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
			t.Run(theme+"/"+string(lang), func(t *testing.T) {
				h := newHarness(t)
				h.App.ApplySettings(model.Settings{Theme: theme, Language: string(lang)})
				requestRepaint(h)
				check := func(method model.Method) {
					t.Helper()
					snapshot := h.D.Snapshot()
					var trigger gfx.Rect
					for _, hit := range snapshot.Hits {
						if hit.Role == gfx.RoleCombobox && hit.Label == h.App.S.Request.Method {
							trigger = hit.Bounds
							break
						}
					}
					if trigger.Width == 0 {
						t.Fatal("method trigger missing")
					}
					count := 0
					for _, label := range snapshot.Labels {
						if label.Value == string(method) && label.Bounds.X >= trigger.X &&
							label.Bounds.X < trigger.X+trigger.Width && label.Bounds.Y >= trigger.Y &&
							label.Bounds.Y < trigger.Y+trigger.Height {
							count++
						}
					}
					if count != 1 {
						t.Fatalf("method %s painted %d times inside trigger, want 1", method, count)
					}
				}
				check(model.MethodGet)
				h.click(h.App.S.Request.Method)
				h.click("DELETE")
				check(model.MethodDelete)
			})
		}
	}
}

func TestRequestMethodListUsesMethodColors(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			h := newHarness(t)
			h.App.ApplySettings(model.Settings{Theme: theme, Language: string(i18n.Zh)})
			requestRepaint(h)
			h.click(h.App.S.Request.Method)
			snapshot := h.D.Snapshot()
			var panel, trigger gfx.Hit
			for _, hit := range snapshot.Hits {
				switch {
				case hit.Role == gfx.RoleListBox && hit.Label == h.App.S.Request.Method:
					panel = hit
				case hit.Role == gfx.RoleCombobox && hit.Label == h.App.S.Request.Method:
					trigger = hit
				}
			}
			if panel.Bounds.Width <= 0 || trigger.Bounds.Width <= 0 {
				t.Fatal("method trigger or list is missing")
			}
			want := h.App.palette.MethodColor(model.MethodGet)
			inTrigger := false
			for _, label := range snapshot.Labels {
				if label.Value == string(model.MethodGet) && label.Color == want &&
					label.Bounds.X >= trigger.Bounds.X && label.Bounds.X < trigger.Bounds.X+trigger.Bounds.Width &&
					label.Bounds.Y >= trigger.Bounds.Y && label.Bounds.Y < trigger.Bounds.Y+trigger.Bounds.Height {
					inTrigger = true
				}
			}
			if !inTrigger {
				t.Fatal("trigger does not paint GET in its method color")
			}
		})
	}
}

func TestRequestMethodPopupCoversEditor(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
			t.Run(theme+"/"+string(lang), func(t *testing.T) {
				h := newHarness(t)
				h.App.ApplySettings(model.Settings{Theme: theme, Language: string(lang)})
				requestRepaint(h)
				h.click(h.App.S.Request.Method)
				if err := h.D.Advance(300 * time.Millisecond); err != nil {
					t.Fatal(err)
				}
				snapshot := h.D.Snapshot()
				var panel gfx.Hit
				for _, hit := range snapshot.Hits {
					if hit.Role == gfx.RoleListBox && hit.Label == h.App.S.Request.Method {
						panel = hit
						break
					}
				}
				if panel.Bounds.Width <= 0 || panel.Bounds.Height <= 0 {
					t.Fatal("method list is missing")
				}
				covered := false
				fill := methodMenuFill(&h.App.theme)
				for _, primitive := range snapshot.Primitives {
					bounds := primitive.Bounds
					if primitive.Kind == app.RectanglePrimitive && primitive.Color == fill &&
						primitive.Color.Alpha == 1 && primitive.Layer >= panel.Layer &&
						bounds.X <= panel.Bounds.X+Space2 && bounds.Y <= panel.Bounds.Y+Space2 &&
						bounds.X+bounds.Width >= panel.Bounds.X+panel.Bounds.Width-Space2 &&
						bounds.Y+bounds.Height >= panel.Bounds.Y+panel.Bounds.Height-Space2 {
						covered = true
						break
					}
				}
				if !covered {
					t.Fatal("method list has no opaque background on its overlay layer")
				}
				for _, method := range model.Methods {
					painted := false
					for _, label := range snapshot.Labels {
						if label.Value == string(method) && label.Layer >= panel.Layer {
							painted = true
							break
						}
					}
					if !painted {
						t.Fatalf("method %s is missing from the overlay", method)
					}
				}
				h.click("POST")
				if h.App.Active().Request.Method != model.MethodPost || !h.App.Active().Dirty {
					t.Fatal("method selection did not update request")
				}
				h.click(h.App.S.Request.Method)
				if err := h.D.Key(gfx.KeyEscape, 0); err != nil {
					t.Fatal(err)
				}
				for _, hit := range h.D.Snapshot().Hits {
					if hit.Role == gfx.RoleListBox && hit.Label == h.App.S.Request.Method {
						t.Fatal("Escape did not dismiss method list")
					}
				}
			})
		}
	}
}

func TestRequestLoadedParamsAndIncompleteQueryEscape(t *testing.T) {
	svc := fake.New()
	h := newHarness(t, svc)
	tab := h.App.NewTab()
	tab.Request.URL = "https://{{host}}/path#fragment"
	tab.Request.Params = []model.KV{{Key: "q", Value: "{{ term }} space"}, {Key: "off", Value: "hidden", Disabled: true}}
	requestEnglish(h)
	if tab.Dirty || tab.Request.URL != "https://{{host}}/path#fragment" {
		t.Fatalf("loaded request = %#v, dirty %v", tab.Request, tab.Dirty)
	}
	requestType(h, "URL", "https://{{host}}/path?q=%", true)
	if len(tab.Request.Params) != 2 || tab.Request.Params[0].Value != "{{ term }} space" {
		t.Fatal("incomplete escape discarded rows")
	}
	requestType(h, "URL", "https://{{host}}/path?q=%2B", true)
	if tab.Request.Params[0].Value != "+" || !tab.Request.Params[1].Disabled {
		t.Fatalf("query decode = %#v", tab.Request.Params)
	}
}

func TestRequestOpenIntoExistingTabPreservesParams(t *testing.T) {
	h := newHarness(t)
	original := h.App.Active()
	req := model.NewRequest("imported-query")
	req.URL = "https://example.test/users"
	req.Params = []model.KV{{Key: "q", Value: "active"}}
	h.App.OpenRequest(req, "")
	requestRepaint(h)
	if h.App.Active() != original || len(h.App.Tabs()) != 1 {
		t.Fatal("request did not reuse the existing empty tab")
	}
	if !reflect.DeepEqual(original.Request.Params, req.Params) {
		t.Fatalf("opening request discarded params: %#v", original.Request.Params)
	}
	if original.Request.URL != req.URL {
		t.Fatalf("opening request rewrote the authored URL: %q", original.Request.URL)
	}
	if original.Dirty {
		t.Fatal("opening request marked it dirty")
	}
}

func TestRequestParamDescriptionNeverEntersURL(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	h.typeInto("URL", "https://example.test/search?q=coffee")
	tab := h.App.Active()
	tab.Dirty = false
	requestType(h, "Description", "Product category", false)
	if !tab.Dirty || tab.Request.Params[0].Description != "Product category" {
		t.Fatalf("description edit = %#v, dirty %v", tab.Request.Params, tab.Dirty)
	}
	if tab.Request.URL != "https://example.test/search?q=coffee" {
		t.Fatalf("description leaked into URL: %s", tab.Request.URL)
	}
	requestType(h, "URL", "https://example.test/search?q=tea", true)
	if tab.Request.Params[0].Description != "Product category" {
		t.Fatal("editing query value discarded its description")
	}
}

func TestRequestBulkEditRoundTrip(t *testing.T) {
	for _, headers := range []bool{false, true} {
		t.Run(map[bool]string{false: "params", true: "headers"}[headers], func(t *testing.T) {
			h := newHarness(t)
			tab := h.App.Active()
			rows := &tab.Request.Params
			if headers {
				rows = &tab.Request.Headers
			}
			*rows = []model.KV{{Key: "first", Value: "one", Description: "retained note"}, {Key: "disabled", Value: "two: words", Disabled: true}}
			requestEnglish(h)
			if headers {
				h.click("Headers")
			}
			h.click(h.App.S.Request.BulkEdit)
			if got := requestField(h, h.App.S.Request.BulkContent, 0).Value; got != "first: one" {
				t.Fatalf("bulk text = %q", got)
			}
			tab.Dirty = false
			original := slices.Clone(*rows)
			requestType(h, h.App.S.Request.BulkContent, "first=updated\n# ignored: comment\n// disabled: two: words\nthird: three", true)
			if !reflect.DeepEqual(*rows, original) || tab.Dirty {
				t.Fatalf("bulk draft modified rows before Apply: %#v, dirty %v", *rows, tab.Dirty)
			}
			h.click(h.App.S.Request.BulkApply)
			want := []model.KV{{Key: "first", Value: "updated", Description: "retained note"}, {Key: "disabled", Value: "two: words", Disabled: true}, {Key: "third", Value: "three"}}
			if !reflect.DeepEqual(*rows, want) || !tab.Dirty {
				t.Fatalf("bulk round trip = %#v, dirty %v", *rows, tab.Dirty)
			}
			if !headers && (strings.Contains(tab.Request.URL, "disabled") || !strings.Contains(tab.Request.URL, "first=updated&third=three")) {
				t.Fatalf("bulk URL = %s", tab.Request.URL)
			}
			requestType(h, "Description", "updated note", true)
			if (*rows)[0].Description != "updated note" {
				t.Fatal("table not editable after bulk edit")
			}
		})
	}
}

func TestRequestCompactTableToolbar(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, lang := range []string{"zh", "en"} {
			for _, headers := range []bool{false, true} {
				t.Run(theme+"/"+lang+"/"+map[bool]string{false: "params", true: "headers"}[headers], func(t *testing.T) {
					h := newHarness(t)
					h.App.ApplySettings(model.Settings{Language: lang, Theme: theme})
					tab := h.App.Active()
					rows := &tab.Request.Params
					state := h.App.requestTab(tab)
					if headers {
						rows, state.section = &tab.Request.Headers, requestHeaders
					}
					*rows = []model.KV{{Key: "first", Value: "one"}, {Key: "second", Value: "two"}, {Key: "disabled", Disabled: true}, {}}
					studioResize(t, h, 960, 600)
					labels := h.App.S.Request
					edit := collectionLayoutHit(t, h, labels.BulkEdit).Bounds
					field := requestField(h, h.App.S.Common.Key, 0).Bounds
					countLabel := "(2)"
					if headers {
						countLabel = fmt.Sprintf(labels.HiddenHeaders, 2)
					}
					count := collectionLayoutText(t, h, countLabel, true)
					if edit.Width <= edit.Height || edit.Width > Space6*5 || edit.X > field.X+Space6*13 || edit.Y >= field.Y || count.X+count.Width > edit.X {
						t.Fatalf("table toolbar is not compact and left aligned: edit=%+v field=%+v count=%+v", edit, field, count)
					}
					if !h.shows(labels.BulkEdit) {
						t.Fatal("bulk edit needs a visible text label")
					}
					original := slices.Clone(*rows)
					if headers {
						eye := collectionLayoutHit(t, h, labels.ShowDefaultHeaders).Bounds
						if eye.Y != edit.Y || eye.X+eye.Width > count.X {
							t.Fatalf("default-header eye is not before the count: %+v, %+v", eye, count)
						}
						h.click(labels.ShowDefaultHeaders)
						if !h.shows("apix/"+update.Current) || !h.shows("gzip") {
							t.Fatal("header eye did not show the automatic defaults")
						}
						h.click(labels.HideDefaultHeaders)
						if h.shows("apix/"+update.Current) || h.shows("gzip") {
							t.Fatal("header eye did not hide the defaults")
						}
					}
					h.click(labels.BulkEdit)
					if !slices.Contains(h.hitLabels(), labels.BulkApply) || slices.Contains(h.hitLabels(), labels.TableEdit) {
						t.Fatal("bulk modal is missing Apply or still exposes Table edit")
					}
					requestType(h, labels.BulkContent, "replacement=changed", true)
					h.click(h.App.S.Common.Cancel)
					back := collectionLayoutHit(t, h, labels.BulkEdit).Bounds
					if back.X != edit.X || back.Width != edit.Width {
						t.Fatalf("closing bulk modal moved the toolbar action: before=%+v after=%+v", edit, back)
					}
					if !reflect.DeepEqual(*rows, original) || tab.Dirty {
						t.Fatalf("view-only actions modified rows: %#v, dirty=%v", *rows, tab.Dirty)
					}
				})
			}
		}
	}
}

func TestRequestBodyCompactFormatToolbar(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			h := newHarness(t)
			h.App.ApplySettings(model.Settings{Language: "zh", Theme: theme})
			tab := h.App.Active()
			const draft = `{"name":"apix","nested":{"enabled":true}}`
			tab.Request.Body = model.Body{Mode: model.BodyJSON, Text: draft}
			h.App.requestTab(tab).section = requestBody
			studioResize(t, h, 960, 600)
			labels := h.App.S.Request
			mode := collectionLayoutHit(t, h, labels.BodyMode).Bounds
			lastX := mode.X + mode.Width
			for _, label := range []string{labels.BodyFormat, h.App.S.P3.EditorFind, h.App.S.P3.EditorWrap, labels.Format, h.App.S.P3.EditorFoldAll} {
				bounds := collectionLayoutHit(t, h, label).Bounds
				if bounds.X < lastX || bounds.Y < mode.Y-Space1 || bounds.Y+bounds.Height > mode.Y+mode.Height+Space1 || bounds.X+bounds.Width > 960-rightRailWidth {
					t.Fatalf("%q is not in the compact toolbar: mode=%+v action=%+v", label, mode, bounds)
				}
				lastX = bounds.X + bounds.Width
			}
			if !h.shows("raw") || tab.Dirty {
				t.Fatal("opening a saved JSON body changed it or omitted raw mode")
			}
			studioResize(t, h, 1280, 800)
			lastX = 0
			for _, option := range requestBodyModes {
				hit := collectionLayoutHit(t, h, h.App.requestBodyModeLabel(option))
				if hit.Role != gfx.RoleRadio || hit.Bounds.X < lastX || hit.Selected != (option == model.BodyRaw) {
					t.Fatalf("wrong wide body mode control for %q: %+v", option, hit)
				}
				lastX = hit.Bounds.X + hit.Bounds.Width
			}
			if format := collectionLayoutHit(t, h, labels.BodyFormat).Bounds; format.X < lastX {
				t.Fatal("raw format overlaps the body mode radios")
			}
			studioResize(t, h, 960, 600)
			h.click(labels.BodyFormat)
			h.click("XML")
			if tab.Request.Body.Mode != model.BodyRaw || tab.Request.Body.ContentType != "application/xml" || tab.Request.Body.Text != draft {
				t.Fatalf("switching format lost the draft or MIME type: %#v", tab.Request.Body)
			}
			for _, label := range []string{labels.ContentType, h.App.S.P3.EditorFind, h.App.S.P3.EditorWrap, labels.Format} {
				bounds := collectionLayoutHit(t, h, label).Bounds
				if bounds.Y > mode.Y+Space1 || bounds.X+bounds.Width > 960-rightRailWidth {
					t.Fatalf("XML toolbar action %q moved or clipped: %+v", label, bounds)
				}
			}
			requestType(h, labels.BodyText, "<root><item>value</item></root>", true)
			h.click(labels.Format)
			if !strings.Contains(tab.Request.Body.Text, "\n  <item>") {
				t.Fatalf("inline XML format failed: %q", tab.Request.Body.Text)
			}
			h.click(labels.BodyFormat)
			h.click(labels.Text)
			if tab.Request.Body.Mode != model.BodyRaw || tab.Request.Body.ContentType != "text/plain" {
				t.Fatalf("text format = %#v, want raw text/plain", tab.Request.Body)
			}
			h.click(labels.BodyFormat)
			h.click("HTML")
			if tab.Request.Body.Mode != model.BodyRaw || tab.Request.Body.ContentType != "text/html" {
				t.Fatalf("HTML format = %#v", tab.Request.Body)
			}
			h.click(labels.BodyFormat)
			h.click("JavaScript")
			if tab.Request.Body.Mode != model.BodyRaw || tab.Request.Body.ContentType != "application/javascript" {
				t.Fatalf("JavaScript format = %#v", tab.Request.Body)
			}
			requestType(h, labels.ContentType, "application/custom; charset=utf-8", true)
			h.click(labels.BodyFormat)
			h.click("JSON")
			if tab.Request.Body.Mode != model.BodyJSON || tab.Request.Body.ContentType != "" || !tab.Dirty {
				t.Fatalf("JSON format retained custom content type: %#v", tab.Request.Body)
			}
		})
	}
}

func TestRequestContextMenuCopyResolvedCURL(t *testing.T) {
	h := newHarness(t)
	col, err := h.Svc.Collections.Create("cURL variables")
	if err != nil {
		t.Fatal(err)
	}
	col.Variables = []model.KV{{Key: "host", Value: "example.test"}, {Key: "trace", Value: "header-value"}}
	if err := h.Svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	req := model.NewRequest("req-curl")
	req.Name = "Create item"
	req.Method = model.MethodPost
	req.URL = "https://{{host}}/items"
	req.Headers = []model.KV{{Key: "X-Test", Value: "{{trace}}"}, {Key: "X-Disabled", Value: "hidden", Disabled: true}}
	req.Body = model.Body{Mode: model.BodyJSON, Text: `{"message":"it's ready"}`}
	req.Auth = model.Auth{Type: model.AuthBearer, Token: "secret"}
	saved, err := h.Svc.Collections.SaveRequest(col.ID, "", req)
	if err != nil {
		t.Fatal(err)
	}
	h.App.OpenRequest(saved, col.ID)
	tab := h.App.Active()
	requestEnglish(h)
	collectionsContext(h, "Create item", "Copy as cURL")
	command := h.D.Clipboard()
	for _, part := range []string{"curl -X 'POST'", "'https://example.test/items'", "'X-Test: header-value'", "'Content-Type: application/json'", "'Authorization: Bearer secret'", "--data-raw", `it'"'"'s ready`} {
		if !strings.Contains(command, part) {
			t.Fatalf("command %q missing %q", command, part)
		}
	}
	if strings.Contains(command, "X-Disabled") || tab.Sending {
		t.Fatalf("copy sent request or included disabled row: %s", command)
	}
	if tab.Request.Headers[0].Value != "{{trace}}" || tab.Request.URL != "https://{{host}}/items" {
		t.Fatal("copy mutated the stored request")
	}
}

func TestRequestToolbarSaveOpensCollectionsDialog(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	authMust(t, h.App.InitializeCollectionWorkspace())
	h.click(h.App.S.Request.Save)
	if !h.App.collections.saveOpen || !h.shows(h.App.S.Collections.SaveRequest) {
		t.Fatal("Toolbar Save did not open collections dialog")
	}
}

func requestClickNth(h *harness, label string, index int) {
	h.t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label != label {
			continue
		}
		if index > 0 {
			index--
			continue
		}
		if err := h.D.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
			h.t.Fatal(err)
		}
		return
	}
	h.t.Fatalf("missing control %s", label)
}

func TestRequestOptionsStoreOverridesAndInherit(t *testing.T) {
	h := newHarness(t)
	settings := h.Svc.Settings.Get()
	settings.RequestTimeoutSec = 12
	if err := h.Svc.Settings.Save(settings); err != nil {
		t.Fatal(err)
	}
	requestEnglish(h)
	h.click("Request settings")
	if !h.shows("12000") {
		t.Fatal("inherited timeout missing")
	}
	tab := h.App.Active()
	tab.Dirty = false
	h.typeInto("Timeout (ms)", "2500")
	if tab.Request.Options.TimeoutMs != 2500 || !tab.Dirty {
		t.Fatalf("timeout = %#v, dirty %v", tab.Request.Options, tab.Dirty)
	}
	tab.Dirty = false
	requestClickNth(h, "Off", 0)
	if tab.Request.Options.FollowRedirects != model.ToggleOff || !tab.Dirty {
		t.Fatal("redirect override did not persist")
	}
	tab.Dirty = false
	requestClickNth(h, "On", 1)
	if tab.Request.Options.VerifyTLS != model.ToggleOn || !tab.Dirty {
		t.Fatal("TLS override did not persist")
	}
	requestClickNth(h, "Inherit", 0)
	requestClickNth(h, "Inherit", 1)
	requestType(h, "Timeout (ms)", "", true)
	if err := h.D.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if tab.Request.Options != (model.RequestOptions{}) {
		t.Fatalf("inherit options = %#v", tab.Request.Options)
	}
	requestType(h, "Timeout (ms)", "0", true)
	if tab.Request.Options.TimeoutMs != model.NoTimeout {
		t.Fatal("zero did not disable the timeout")
	}
	requestType(h, "Timeout (ms)", "invalid", true)
	if tab.Request.Options.TimeoutMs != model.NoTimeout {
		t.Fatal("invalid timeout overwrote the last valid value")
	}
}

func TestRequestHTTPVersionSelection(t *testing.T) {
	h := newHarness(t)
	requestEnglish(h)
	h.click(h.App.S.Request.Settings)
	tab, labels := h.App.Active(), h.App.S.Request
	if tab.Request.Options.HTTPVersion != model.HTTPVersionAuto {
		t.Fatal("new requests should default to Auto")
	}
	for _, tc := range []struct {
		label   string
		version model.HTTPVersion
	}{
		{labels.HTTPVersion2, model.HTTPVersion2},
		{labels.HTTPVersion11, model.HTTPVersion11},
		{labels.HTTPVersionAuto, model.HTTPVersionAuto},
	} {
		tab.Dirty = false
		h.click(tc.label)
		if tab.Request.Options.HTTPVersion != tc.version || !tab.Dirty {
			t.Fatalf("selected %s: version=%q, dirty=%v", tc.label, tab.Request.Options.HTTPVersion, tab.Dirty)
		}
		if h.shows(labels.HTTPVersion2Help) != (tc.version == model.HTTPVersion2) {
			t.Fatalf("unexpected HTTP/2 help visibility for %s", tc.label)
		}
	}

}

func TestRequestEnabledHeaderCount(t *testing.T) {
	h := newHarness(t)
	h.App.Active().Request.Headers = []model.KV{{Key: "Accept", Value: "application/json"}, {Key: "X-Trace", Value: "1"}, {Key: "X-Off", Disabled: true}}
	requestEnglish(h)
	assertHeaderCount := func(want string) {
		t.Helper()
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Role == gfx.RoleTab && hit.Label == want {
				return
			}
		}
		t.Fatalf("header badge %q missing; have %q", want, h.hitLabels())
	}
	assertHeaderCount("Headers 4") // two custom headers and two automatic defaults
	h.click("Headers")
	collectionLayoutText(t, h, fmt.Sprintf(h.App.S.Request.HiddenHeaders, 2), true)
	requestClickNth(h, h.App.S.Common.Key, 2) // Each enabled row has a checkbox and a field with this label.
	assertHeaderCount("Headers 3")
	collectionLayoutText(t, h, fmt.Sprintf(h.App.S.Request.HiddenHeaders, 2), true)
}

func TestRequestEditorBothLanguagesAndThemes(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
			t.Run(theme+"/"+string(lang), func(t *testing.T) {
				h := newHarness(t)
				h.App.ApplySettings(model.Settings{Theme: theme, Language: string(lang)})
				requestRepaint(h)
				s := h.App.S.Request
				for _, text := range []string{s.Params, s.Headers, s.Body, s.Settings, s.ParamName, s.Description, s.Send, s.Save} {
					if !h.shows(text) {
						t.Fatalf("missing %s", text)
					}
				}
				for _, text := range []string{"展开请求区", "恢复分栏", "发送选项", "Expand editor", "Restore split", "Send options"} {
					if slices.Contains(h.hitLabels(), text) {
						t.Fatalf("removed control still visible: %s", text)
					}
				}
				if !slices.Contains(h.hitLabels(), h.App.S.Shell.SplitLabel) {
					t.Fatal("request/response splitter missing")
				}
				h.click(s.Settings)
				if !h.shows(s.Timeout) || !h.shows(s.FollowRedirects) || !h.shows(s.VerifyTLS) {
					t.Fatal("localized options missing")
				}
			})
		}
	}
}

// A virtual tail is editable but is neither a deletable nor an enabled model row.
func requestAssertTail(h *harness, realRows int) {
	h.t.Helper()
	for _, label := range []string{h.App.S.Common.Key, h.App.S.Common.Value, h.App.S.Request.Description} {
		var fields []gfx.Hit
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Role == gfx.RoleTextField && hit.Label == label {
				fields = append(fields, hit)
			}
		}
		if len(fields) != realRows+1 {
			h.t.Fatalf("%q fields = %d, want %d real rows plus one virtual tail", label, len(fields), realRows)
		}
		tail := fields[len(fields)-1]
		if tail.Value != "" || tail.Disabled || tail.ReadOnly {
			h.t.Fatalf("%q tail is not blank and editable: %+v", label, tail)
		}
	}
	deletes, checkboxes := 0, 0
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role == gfx.RoleButton && hit.Label == h.App.S.Common.Delete {
			deletes++
		}
		if hit.Role == gfx.RoleCheckbox && hit.Label == h.App.S.Common.Key {
			if hit.Disabled {
				h.t.Fatal("real row checkbox is disabled")
			}
			checkboxes++
		}
	}
	if deletes != realRows || checkboxes != realRows {
		h.t.Fatalf("row controls = %d deletes/%d checkboxes, want %d/%d", deletes, checkboxes, realRows, realRows)
	}
}

func TestRequestVirtualTailContinuousInputDeleteAndSend(t *testing.T) {
	for _, section := range []string{"params", "headers", "urlencoded"} {
		t.Run(section, func(t *testing.T) {
			h := newHarness(t)
			requestEnglish(h)
			tab := h.App.Active()
			tab.Request.URL = "https://example.test/path#frag"
			requestRepaint(h)
			rows := &tab.Request.Params
			switch section {
			case "headers":
				h.click(h.App.S.Request.Headers)
				rows = &tab.Request.Headers
			case "urlencoded":
				h.click(h.App.S.Request.Body)
				requestBodyMode(h, h.App.S.Request.URLEncoded)
				rows = &tab.Request.Body.URLEncoded
				tab.Dirty = false // selecting a body mode is an intentional edit
			}
			if len(*rows) != 0 || tab.Dirty {
				t.Fatalf("opening empty table wrote a row: %#v, dirty %v", *rows, tab.Dirty)
			}
			if slices.Contains(h.hitLabels(), h.App.S.Common.Add) || slices.Contains(h.hitLabels(), h.App.S.Request.AddParam) || slices.Contains(h.hitLabels(), h.App.S.Request.AddHeader) {
				t.Fatal("table still requires an Add action")
			}
			requestAssertTail(h, 0)
			firstID := requestField(h, h.App.S.Common.Key, 0).ID
			requestType(h, h.App.S.Common.Key, "f", false)
			if len(*rows) != 1 || (*rows)[0].Key != "f" || !tab.Dirty {
				t.Fatalf("first keystroke did not promote exactly one row: %#v", *rows)
			}
			if err := h.D.Type("irst"); err != nil {
				t.Fatal(err)
			}
			if len(*rows) != 1 || (*rows)[0].Key != "first" || requestField(h, h.App.S.Common.Key, 0).ID != firstID {
				t.Fatalf("tail promotion lost focus/identity or duplicated a row: %#v", *rows)
			}
			requestType(h, h.App.S.Common.Value, "one", false)
			requestAssertTail(h, 1)
			requestTypeRow(h, h.App.S.Common.Key, 1, "second", false)
			requestTypeRow(h, h.App.S.Common.Value, 1, "two", false)
			want := []model.KV{{Key: "first", Value: "one"}, {Key: "second", Value: "two"}}
			if !reflect.DeepEqual(*rows, want) {
				t.Fatalf("continuous tail input = %#v, want %#v", *rows, want)
			}
			requestAssertTail(h, 2)
			secondID := requestField(h, h.App.S.Common.Value, 1).ID
			h.click(h.App.S.Common.Delete)
			want = want[1:]
			if !reflect.DeepEqual(*rows, want) || requestField(h, h.App.S.Common.Value, 0).ID != secondID {
				t.Fatalf("delete lost surviving row or identity: %#v", *rows)
			}
			requestAssertTail(h, 1)
			if section == "params" && tab.Request.URL != "https://example.test/path?second=two#frag" {
				t.Fatalf("URL contains a deleted/virtual row: %q", tab.Request.URL)
			}
			requests := requestCapture(h)
			sent := requestSent(h, requests)
			sentRows := sent.Params
			if section == "headers" {
				sentRows = sent.Headers
			} else if section == "urlencoded" {
				sentRows = sent.Body.URLEncoded
			}
			if !reflect.DeepEqual(sentRows, want) {
				t.Fatalf("send included a virtual/deleted row: %#v", sentRows)
			}
			h.click(h.App.S.Common.Delete)
			if len(*rows) != 0 {
				t.Fatalf("deleting last real row left model rows: %#v", *rows)
			}
			requestAssertTail(h, 0)
			if tab.Request.URL != "https://example.test/path#frag" {
				t.Fatalf("deleting all rows did not preserve URL path/fragment: %q", tab.Request.URL)
			}
			sent = requestSent(h, requests)
			if len(sent.Params) != 0 || len(sent.Headers) != 0 || len(sent.Body.URLEncoded) != 0 {
				t.Fatalf("empty-table send included virtual rows: %#v", sent)
			}
		})
	}
}

func TestRequestBulkCancelEscapeAndUnchangedApply(t *testing.T) {
	for _, headers := range []bool{false, true} {
		for _, action := range []string{"cancel", "escape", "unchanged", "restored"} {
			t.Run(map[bool]string{false: "params", true: "headers"}[headers]+"/"+action, func(t *testing.T) {
				h := newHarness(t)
				tab := h.App.Active()
				tab.Request.URL = "https://example.test/path?first=one#frag"
				rows := &tab.Request.Params
				if headers {
					rows = &tab.Request.Headers
				}
				original := []model.KV{{Key: "first", Value: "one", Description: "retained"}, {Key: "off", Value: "hidden", Description: "disabled note", Disabled: true}, {}}
				*rows = slices.Clone(original)
				requestEnglish(h)
				if headers {
					h.click(h.App.S.Request.Headers)
				}
				tab.Dirty = false
				url := tab.Request.URL
				h.click(h.App.S.Request.BulkEdit)
				if got := requestField(h, h.App.S.Request.BulkContent, 0).Value; got != "first: one" {
					t.Fatalf("disabled/empty rows leaked into bulk draft: %q", got)
				}
				if action != "unchanged" {
					requestType(h, h.App.S.Request.BulkContent, "first=changed\nnew: row", true)
				}
				if !reflect.DeepEqual(*rows, original) || tab.Request.URL != url || tab.Dirty {
					t.Fatal("opening/typing bulk modal changed the request")
				}
				switch action {
				case "cancel":
					h.click(h.App.S.Common.Cancel)
				case "escape":
					if err := h.D.Key(gfx.KeyEscape, 0); err != nil {
						t.Fatal(err)
					}
				case "restored":
					requestType(h, h.App.S.Request.BulkContent, "first: one", true)
					h.click(h.App.S.Request.BulkApply)
				default:
					h.click(h.App.S.Request.BulkApply)
				}
				if slices.Contains(h.hitLabels(), h.App.S.Request.BulkContent) || !reflect.DeepEqual(*rows, original) || tab.Request.URL != url || tab.Dirty {
					t.Fatalf("%s did not dismiss without model/dirty changes: %#v, dirty %v", action, *rows, tab.Dirty)
				}
				h.click(h.App.S.Request.BulkEdit)
				if got := requestField(h, h.App.S.Request.BulkContent, 0).Value; got != "first: one" {
					t.Fatalf("reopening retained canceled draft: %q", got)
				}
				h.click(h.App.S.Common.Cancel)
			})
		}
	}
}

func TestRequestBulkCommentsEqualsDuplicatesAndDescriptions(t *testing.T) {
	previous := []model.KV{
		{Key: "dup", Value: "one", Description: "first note"},
		{Key: "off", Value: "disabled", Description: "disabled note", Disabled: true},
		{Key: "dup", Value: "two", Description: "second note"},
		{Key: "last", Value: "old", Description: "last note"},
		{Key: "off", Value: "last disabled", Disabled: true},
		{},
	}
	original := slices.Clone(previous)
	if got := requestBulkText(previous); got != "dup: one\ndup: two\nlast: old" {
		t.Fatalf("enabled bulk text = %q", got)
	}
	text := "  # off=not a row\n // dup: not a row\n\ninsert=before:equals\n dup = https://example.test/path?a=b:c\n dup: left=middle:right\n last = updated\n bare\n : ignored\n = ignored\n"
	want := []model.KV{
		{Key: "insert", Value: "before:equals"},
		previous[1],
		{Key: "dup", Value: "https://example.test/path?a=b:c", Description: "first note"},
		{Key: "dup", Value: "left=middle:right", Description: "second note"},
		previous[4],
		{Key: "last", Value: "updated", Description: "last note"},
		{Key: "bare"},
	}
	if got := requestParseBulk(text, previous); !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed comments/equals/duplicates = %#v, want %#v", got, want)
	}
	if !reflect.DeepEqual(previous, original) {
		t.Fatal("bulk parsing mutated the original rows")
	}
	for _, headers := range []bool{false, true} {
		t.Run(map[bool]string{false: "params", true: "headers"}[headers], func(t *testing.T) {
			h := newHarness(t)
			requestEnglish(h)
			requestType(h, h.App.S.Request.URL, "https://example.test/path#frag", true)
			tab := h.App.Active()
			rows := &tab.Request.Params
			if headers {
				rows = &tab.Request.Headers
			}
			*rows = slices.Clone(previous)
			requestRepaint(h)
			if headers {
				h.click(h.App.S.Request.Headers)
			}
			tab.Dirty = false
			h.click(h.App.S.Request.BulkEdit)
			requestType(h, h.App.S.Request.BulkContent, text, true)
			if !reflect.DeepEqual(*rows, previous) || tab.Dirty {
				t.Fatal("bulk draft changed duplicate/disabled rows before Apply")
			}
			h.click(h.App.S.Request.BulkApply)
			if !reflect.DeepEqual(*rows, want) || !tab.Dirty {
				t.Fatalf("Apply lost descriptions/duplicate order/disabled positions: %#v, dirty %v", *rows, tab.Dirty)
			}
			if !headers {
				const wantURL = "https://example.test/path?insert=before%3Aequals&dup=https%3A%2F%2Fexample.test%2Fpath%3Fa%3Db%3Ac&dup=left%3Dmiddle%3Aright&last=updated&bare=#frag"
				if tab.Request.URL != wantURL {
					t.Fatalf("bulk URL = %q, want %q", tab.Request.URL, wantURL)
				}
			}
		})
	}
	if got := requestParseBulk("renamed=updated", []model.KV{{Key: "old", Value: "before", Description: "rename note"}}); !reflect.DeepEqual(got, []model.KV{{Key: "renamed", Value: "updated", Description: "rename note"}}) {
		t.Fatalf("renamed key lost its description: %#v", got)
	}
}

func TestRequestDefaultHeadersToggleAndPreview(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, lang := range []string{"zh", "en"} {
			t.Run(theme+"/"+lang, func(t *testing.T) {
				h := newHarness(t)
				h.App.ApplySettings(model.Settings{Language: lang, Theme: theme})
				tab := h.App.Active()
				tab.Request.URL = "https://example.test/path"
				tab.Request.Body = model.Body{Mode: model.BodyJSON, Text: `{"message":"draft"}`}
				tab.Request.Headers = []model.KV{{Key: "user-agent", Value: "custom-agent"}, {Key: "Content-Type", Value: "hidden", Disabled: true}}
				h.App.requestTab(tab).section = requestHeaders
				requestRepaint(h)
				original := tab.Request.Clone()
				labels := h.App.S.Request
				count := collectionLayoutText(t, h, fmt.Sprintf(labels.HiddenHeaders, 2), true)
				if !h.shows("custom-agent") || h.shows("application/json") {
					t.Fatal("custom override should be visible, automatic headers hidden")
				}
				if count.Width == 0 {
					t.Fatal("effective header count missing")
				}
				h.click(labels.ShowDefaultHeaders)
				if !h.shows("gzip") || !h.shows("custom-agent") || !h.shows("application/json") || h.shows("apix/"+update.Current) || !h.shows(fmt.Sprintf(labels.VisibleHeaders, 2)) {
					t.Fatal("default-header eye ignored custom overrides or body defaults")
				}
				h.click(labels.HideDefaultHeaders)
				if h.shows("gzip") || !h.shows("custom-agent") || h.shows("application/json") {
					t.Fatal("default-header eye left the default rows visible")
				}
				if !reflect.DeepEqual(tab.Request, original) || tab.Dirty {
					t.Fatal("default-header toggle changed the request or marked dirty")
				}
			})
		}
	}
}

func TestRequestFoldedHeadersStillSend(t *testing.T) {
	received := make(chan http.Header, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Clone()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	svc := fake.New()
	svc.Requests = request.New()
	h := newHarness(t, svc)
	tab := h.App.Active()
	tab.Request.URL = server.URL
	tab.Request.Headers = []model.KV{{Key: "accept", Value: "application/json"}, {Key: "X-Trace", Value: "trace-value"}}
	h.App.requestTab(tab).section = requestHeaders
	requestRepaint(h)
	if !h.shows("application/json") || !h.shows("trace-value") || h.shows("gzip") {
		t.Fatal("folding should only hide automatic headers")
	}
	h.click(h.App.S.Request.Send)
	h.waitFor("HTTP response", func() bool { return tab.Response != nil })
	select {
	case headers := <-received:
		if headers.Get("Accept") != "application/json" || headers.Get("X-Trace") != "trace-value" || headers.Get("Accept-Encoding") != "gzip" {
			t.Fatalf("unexpected wire headers: %v", headers)
		}
	default:
		t.Fatal("request did not reach the server")
	}
}

func TestRequestSectionTabsHaveEqualWidthsAndGaps(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(lang+"/"+theme, func(t *testing.T) {
				h := newHarness(t)
				h.App.ApplySettings(model.Settings{Language: lang, Theme: theme})
				tab := h.App.Active()
				state := h.App.requestTab(tab)
				for _, count := range []int{0, 9, 25, 123} {
					tab.Request.Headers = make([]model.KV, count)
					for i := range tab.Request.Headers {
						tab.Request.Headers[i] = model.KV{Key: "X-Count", Value: "value"}
					}
					for _, active := range requestSections {
						state.section = active
						requestRepaint(h)
						var first, previous gfx.Rect
						for i, section := range requestSections {
							caption := state.captions[section]
							bounds := collectionLayoutHit(t, h, caption.accessible).Bounds
							if i == 0 {
								first = bounds
							} else if math.Abs(float64(bounds.Width-first.Width)) > 0.01 || math.Abs(float64(bounds.X-previous.X-previous.Width-Space1)) > 0.01 {
								t.Fatalf("uneven section tabs: first=%+v previous=%+v current=%+v", first, previous, bounds)
							}
							for _, text := range h.D.Snapshot().Texts {
								if text.Value != caption.label || text.Bounds.Y < bounds.Y || text.Bounds.Y+text.Bounds.Height > bounds.Y+bounds.Height {
									continue
								}
								if text.Bounds.X < bounds.X || text.Bounds.X+text.Bounds.Width > bounds.X+bounds.Width {
									t.Fatalf("tab label does not fit: %q text=%+v tab=%+v", text.Value, text.Bounds, bounds)
								}
							}
							previous = bounds
						}
						if lang == "zh" && count == 0 && first.Width > Space4*4 {
							t.Fatalf("section tabs have excessive horizontal padding: width=%v", first.Width)
						}
						if state.captions[requestHeaders].count != count+len(requestDefaultHeaders(&tab.Request)) {
							t.Fatal("request header count changed")
						}
					}
				}
			})
		}
	}
}

func BenchmarkRequestPanePaint(b *testing.B) {
	a := New(fake.New())
	a.Active().Request.URL = "https://example.test/search"
	a.Active().Request.Params = []model.KV{{Key: "q", Value: "hello"}, {Key: "limit", Value: "20"}, {Key: "token", Value: "{{token}}"}, {Key: "disabled", Value: "saved", Disabled: true}}
	page := ui.NewPage(ui.PageConfig{View: a.Page, Theme: &a.theme})
	d, err := app.NewDriver(ui.Configure(page, app.Config{Width: 1280, Height: 800}), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	for range 3 {
		if err := d.Resize(1280, 800); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := d.Resize(1280, 800); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRequestJSONBodyPaint(b *testing.B) {
	a := New(fake.New())
	tab := a.Active()
	tab.Request.Body = model.Body{Mode: model.BodyJSON, Text: "{\n  \"platform\": \"test\",\n  \"项目\": \"测试\",\n  \"limit\": 2,\n  \"enabled\": true\n}"}
	a.requestTab(tab).section = requestBody
	page := ui.NewPage(ui.PageConfig{View: a.Page, Theme: &a.theme})
	driver, err := app.NewDriver(ui.Configure(page, app.Config{Width: 1280, Height: 800}), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer driver.Close()
	b.ReportAllocs()
	for b.Loop() {
		if err := driver.Resize(1280, 800); err != nil {
			b.Fatal(err)
		}
	}
}

func TestDirectJSONEntryKeepsDraftAndHeader(t *testing.T) {
	for _, width := range []int{960, 1440} {
		h := newHarness(t)
		tab := h.App.Active()
		tab.Request.Body.Text = `{"x":1}`
		tab.Request.Headers = []model.KV{{Key: "Content-Type", Value: "application/custom+json"}}
		h.App.requestTab(tab).section = requestBody
		studioResize(t, h, width, 700)
		h.click("JSON")
		if tab.Request.Body.Mode != model.BodyJSON || tab.Request.Body.Text != `{"x":1}` || !tab.Dirty || tab.Request.Headers[0].Value != "application/custom+json" {
			t.Fatal("JSON shortcut changed draft or custom header")
		}
		if len(requestDefaultHeaders(&tab.Request)) != 2 {
			t.Fatal("custom content type must override JSON default")
		}
		if err := h.D.Type(" "); err != nil {
			t.Fatal(err)
		}
		if tab.Request.Body.Text != ` {"x":1}` {
			t.Fatal("JSON shortcut did not focus editor")
		}
	}
}

func TestMissingURLVariablesAction(t *testing.T) {
	svc := fake.New()
	svc.Requests = request.New()
	h := newHarness(t, svc)
	tab := h.App.Active()
	tab.Request.URL = "{{baseURL}}/orders?key={{unknown}}&token=DEMO_ONLY"
	requestRepaint(h)
	h.click(h.App.S.Request.Send)
	h.waitFor("variable error", func() bool { return !tab.Sending })
	if !strings.Contains(tab.Err, "baseURL") || !strings.Contains(tab.Err, "unknown") || tab.ErrDetail != "" || strings.Contains(tab.Err, "DEMO_ONLY") {
		t.Fatalf("wrong diagnostic %q %q", tab.Err, tab.ErrDetail)
	}
	h.click(h.App.S.Request.CheckVariables)
	if !h.App.varPanelOpen || !h.shows(h.App.S.Request.MissingAtSend) || !h.shows("{{unknown}}") {
		t.Fatal("missing variable action did not open panel with names")
	}
	tab.Request.URL = "://"
	h.App.Send(tab)
	requestRepaint(h)
	h.waitFor("invalid URL", func() bool { return !tab.Sending })
	if len(tab.missingURLVars) > 0 || tab.Err != h.App.S.Request.URLRequired {
		t.Fatalf("stale URL diagnostic %q", tab.Err)
	}
}
