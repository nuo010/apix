package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

func jsonEditorPoint(h *harness, label string, view *components.CodeEditor, offset int) gfx.Point {
	h.t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label != label {
			continue
		}
		b := hit.Bounds
		for y := b.Y + 4; y < b.Y+b.Height-4; y += 4 {
			for x := b.X + 4; x < b.X+b.Width-4; x += 2 {
				point := gfx.Point{X: x, Y: y}
				if got, ok := view.OffsetAt(point); ok && got == offset {
					return point
				}
			}
		}
	}
	h.t.Fatalf("offset %d not visible in %q", offset, label)
	return gfx.Point{}
}

func TestCodeEditorFocusKeepsRestingBorder(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Theme = theme
			h.App.ApplySettings(settings)
			tab := h.App.Active()
			tab.Request.Body = model.Body{Mode: model.BodyRaw, Text: jsonCodeNestedSource}
			tab.Response = &model.Response{Body: []byte(jsonCodeNestedSource)}
			responsePaint(h)
			h.click(h.App.S.Request.Body)
			for _, label := range []string{h.App.S.Request.BodyText, h.App.S.Response.CodeBody} {
				before := h.D.Snapshot()
				var target gfx.Hit
				for _, hit := range before.Hits {
					if hit.Label == label {
						target = hit
						break
					}
				}
				borderColors := func(primitives []app.Primitive) []gfx.Color {
					var colors []gfx.Color
					for _, p := range primitives {
						if p.Bounds == target.Bounds {
							colors = append(colors, p.Color)
						}
					}
					return colors
				}
				h.click(label)
				after := h.D.Snapshot()
				if target.ID.IsZero() || after.Focused != target.ID || before.Focused == target.ID {
					t.Fatalf("%q did not gain focus", label)
				}
				if got, want := borderColors(after.Primitives), borderColors(before.Primitives); len(want) == 0 || !slices.Equal(got, want) {
					t.Fatalf("%q changed its surface colors on focus: got %v, want %v", label, got, want)
				}
			}
		})
	}
}

func TestJSONRequestFoldDoesNotChangeSavedOrSentBody(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.URL = "https://example.test/json"
	tab.Request.Body = model.Body{Mode: model.BodyJSON, Text: jsonCodeNestedSource}
	responsePaint(h)
	h.click(h.App.S.Request.Body)
	h.App.mainSplit.Ratio, h.App.mainSplit.Pos = 0, 550
	requestRepaint(h)
	editor := &h.App.request.tabs[tab.ID].jsonBody
	tab.Dirty = false
	fold := func(kind string, line int) { h.click(fmt.Sprintf(h.App.S.P3.EditorFoldLine, kind, line)) }
	unfold := func(kind string, line int) { h.click(fmt.Sprintf(h.App.S.P3.EditorUnfoldLine, kind, line)) }
	fold("[]", 3)
	if h.shows(`"x": 1`) || !editor.structure.hasCollapsed() {
		t.Fatal("array gutter did not hide nested content")
	}
	fold("{}", 2)
	unfold("{}", 2)
	if h.shows(`"x": 1`) {
		t.Fatal("opening a parent lost its child's fold state")
	}
	unfold("[]", 3)
	if !h.shows(`"x": 1`) {
		t.Fatal("expanding array did not restore content")
	}
	h.click(h.App.S.P3.EditorFoldAll)
	if tab.Request.Body.Text != jsonCodeNestedSource || editor.native.Editor.String() != jsonCodeNestedSource || tab.Dirty {
		t.Fatal("folding edited the request or marked it dirty")
	}
	_, err := h.Svc.Collections.Create("JSON folds")
	authMust(t, err)
	h.App.RequestSave(tab)
	h.App.saveCollectionRequest()
	collection, ok := h.Svc.Collections.Get(tab.CollectionID)
	if !ok || len(collection.Items) != 1 || collection.Items[0].Request.Body.Text != jsonCodeNestedSource {
		t.Fatal("saving lost folded source")
	}
	responsePaint(h)
	var sent string
	h.Svc.Requests.(*fake.Requests).Fn = func(_ context.Context, request model.Request) (model.Response, error) {
		sent = request.Body.Text
		return model.Response{Status: "200 OK", StatusCode: 200}, nil
	}
	h.click(h.App.S.Request.Send)
	h.waitFor("send", func() bool { return !tab.Sending })
	if sent != jsonCodeNestedSource {
		t.Fatalf("sent folded source: %q", sent)
	}
}

func TestJSONEditorsDoubleClickWholeTokens(t *testing.T) {
	const source = `{
  "user-name": "Alice Smith / 中文",
  "url": "https://example.test/a-b?q=x:y",
  "escaped": "a\"b\\c",
  "number": -12.34e-56,
  "single": 9,
  "enabled": true,
  "empty": "",
  "nothing": null
}`
	for _, kind := range []string{"request", "response"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(kind+"/"+theme, func(t *testing.T) {
				h := newHarness(t)
				h.App.ApplySettings(model.Settings{Language: "zh", Theme: theme})
				tab := h.App.Active()
				var view *components.CodeEditor
				var doc *text.Editor
				var body, label string
				if kind == "request" {
					tab.Request.Body = model.Body{Mode: model.BodyJSON, Text: source}
					responsePaint(h)
					h.click(h.App.S.Request.Body)
					h.App.mainSplit.Ratio, h.App.mainSplit.Pos = 0, 550
					requestRepaint(h)
					editor := &h.App.request.tabs[tab.ID].jsonBody
					view, doc, body, label = &editor.view, editor.native.Editor, source, h.App.S.Request.BodyText
				} else {
					tab.Response = &model.Response{Status: "200 OK", StatusCode: 200, Body: []byte(source)}
					h.App.mainSplit.Pos = 180
					responsePaint(h)
					v := h.App.response.views[tab.ID]
					view, doc, body, label = &v.code.view, v.code.editor, v.pretty, h.App.S.Response.CodeBody
				}
				for _, token := range []string{"user-name", "Alice Smith / 中文", "https://example.test/a-b?q=x:y", `a\"b\\c`, "-12.34e-56", "true", `""`, "null"} {
					point := jsonEditorPoint(h, label, view, strings.Index(body, token)+1)
					if err := h.D.DoubleClick(point.X, point.Y); err != nil {
						t.Fatal(err)
					}
					selection := doc.Selection()
					if got := body[doc.ByteOffset(selection.Start):doc.ByteOffset(selection.End)]; got != token {
						t.Fatalf("double click %q selected %q", token, got)
					}
					if _, err := h.D.ShortcutChord(ui.Primary, 'c'); err != nil {
						t.Fatal(err)
					}
					if h.D.Clipboard() != token {
						t.Fatalf("copied %q, want %q", h.D.Clipboard(), token)
					}
				}
				for _, token := range []string{"9", "-12.34e-56", "true", "null"} {
					point := jsonEditorPoint(h, label, view, strings.Index(body, token)+len(token))
					point.X += 1
					if err := h.D.DoubleClick(point.X, point.Y); err != nil {
						t.Fatal(err)
					}
					selection := doc.Selection()
					if got := body[doc.ByteOffset(selection.Start):doc.ByteOffset(selection.End)]; got != token {
						t.Fatalf("right half of final character in %q selected %q", token, got)
					}
				}
				if kind == "request" {
					point := jsonEditorPoint(h, label, view, strings.Index(body, "Alice")+1)
					if err := h.D.DoubleClick(point.X, point.Y); err != nil {
						t.Fatal(err)
					}
					if err := h.D.Type("Bob"); err != nil {
						t.Fatal(err)
					}
					h.pump()
					if tab.Request.Body.Text != strings.Replace(source, "Alice Smith / 中文", "Bob", 1) {
						t.Fatalf("token replacement damaged JSON: %s", tab.Request.Body.Text)
					}
					if _, err := h.D.ShortcutChord(ui.Primary, 'z'); err != nil {
						t.Fatal(err)
					}
					h.pump()
					if tab.Request.Body.Text != source {
						t.Fatal("undo did not restore full source")
					}
				} else {
					_ = h.D.Type("do not edit")
					if doc.String() != body {
						t.Fatal("response became editable")
					}
				}
			})
		}
	}
}

func TestJSONRequestSearchRevealsHiddenValueAndPreservesEditing(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.Body = model.Body{Mode: model.BodyJSON, Text: jsonCodeNestedSource}
	responsePaint(h)
	h.click(h.App.S.Request.Body)
	h.App.mainSplit.Ratio, h.App.mainSplit.Pos = 0, 550
	requestRepaint(h)
	st := h.App.request.tabs[tab.ID]
	h.click(h.App.S.P3.EditorFoldAll)
	h.click(h.App.S.P3.EditorFind)
	h.typeInto(h.App.S.P3.EditorFindHint, `"x"`)
	h.click(h.App.S.P3.EditorNextMatch)
	if !h.shows(`"x": 1`) || !st.jsonBody.structure.hasCollapsed() {
		t.Fatal("search did not reveal the match while keeping the sibling folded")
	}
	h.click(h.App.S.P3.EditorCloseFind)
	point := jsonEditorPoint(h, h.App.S.Request.BodyText, &st.jsonBody.view, strings.Index(jsonCodeNestedSource, `"x"`)+1)
	if err := h.D.DoubleClick(point.X, point.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Type("中文键"); err != nil {
		t.Fatal(err)
	}
	h.pump()
	if tab.Request.Body.Text != strings.Replace(jsonCodeNestedSource, `"x"`, `"中文键"`, 1) {
		t.Fatal("editing after search lost hidden source")
	}
	if st.jsonBody.structure.hasCollapsed() {
		t.Fatal("changed source retained stale fold ranges")
	}
}

func TestJSONResponseWrappedScrolledDoubleClick(t *testing.T) {
	value := strings.Repeat("long-value / 中文 ", 80)
	source := "{\n" + strings.Repeat("\"padding\": {\"x\": 1},\n", 80) + `"target": "` + value + "\"\n}"
	h := responseHarness(t, model.Response{Body: []byte(source)}, nil)
	v := h.App.response.views[h.App.Active().ID]
	h.click(h.App.S.Response.Wrap)
	v.query, v.find = "long-value", true
	responsePaint(h)
	h.click(h.App.S.Response.CloseSearch)
	if v.code.view.ScrollY() <= 0 || v.code.view.MaxScrollX() != 0 {
		t.Fatal("search did not scroll the wrapped view")
	}
	point := jsonEditorPoint(h, h.App.S.Response.CodeBody, &v.code.view, strings.Index(v.pretty, "long-value")+2)
	if err := h.D.DoubleClick(point.X, point.Y); err != nil {
		t.Fatal(err)
	}
	if _, err := h.D.ShortcutChord(ui.Primary, 'c'); err != nil {
		t.Fatal(err)
	}
	if h.D.Clipboard() != value {
		t.Fatal("wrapped selection did not include the full string")
	}
}

func TestJSONResponseFoldsSearchAndCopyKeepOriginal(t *testing.T) {
	h := responseHarness(t, model.Response{Status: "200 OK", StatusCode: 200, Body: []byte(jsonCodeNestedSource)}, nil)
	v := h.App.response.views[h.App.Active().ID]
	original := v.pretty
	h.click(fmt.Sprintf(h.App.S.P3.EditorFoldLine, "{}", 2))
	if h.shows(`"x": 1`) || !v.code.structure.hasCollapsed() {
		t.Fatal("response object did not fold")
	}
	h.click("Copy body")
	if h.D.Clipboard() != jsonCodeNestedSource {
		t.Fatal("copy body lost hidden content")
	}
	v.query, v.find = `"x"`, true
	responsePaint(h)
	if !h.shows(`"x": 1`) || v.code.selectedText() != `"x"` {
		t.Fatal("search did not reveal or select the hidden match")
	}
	if v.code.snapshot.Value != original || len(v.code.snapshot.SelectionRanges) != 0 {
		t.Fatal("search rewrote source or masked the normal selection")
	}
	h.click(h.App.S.Response.CloseSearch)
	h.click(fmt.Sprintf(h.App.S.P3.EditorFoldLine, "{}", 2))
	if err := h.D.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !h.shows(`"x": 1`) {
		t.Fatal("focused disclosure did not expand with Enter")
	}
	h.click(h.App.S.P3.EditorFoldAll)
	h.click(h.App.S.Response.CodeBody)
	if _, err := h.D.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := h.D.ShortcutChord(ui.Primary, 'c'); err != nil {
		t.Fatal(err)
	}
	if h.D.Clipboard() != original {
		t.Fatal("select all copy omitted folded content")
	}
}
