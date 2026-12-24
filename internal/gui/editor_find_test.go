package gui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/gfx"
)

func TestRawTextWrapSearchNavigatesAndReplaces(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			h := newHarness(t)
			h.App.ApplySettings(model.Settings{Theme: theme, Language: "zh"})
			tab := h.App.Active()
			source := strings.Repeat("padding line\n", 70) + "中文 alpha\n" + strings.Repeat("more padding\n", 70) + "alpha end"
			tab.Request.Body = model.Body{Mode: model.BodyRaw, Text: source}
			state := h.App.requestTab(tab)
			state.section = requestBody
			requestRepaint(h)
			editor, labels := &state.rawBody, h.App.S.P3
			if editor.syntax != syntaxPlain || len(editor.tokens) != 0 || !editor.snapshot.Wrap {
				t.Fatal("plain body is not using an initially wrapped plain code editor")
			}
			tab.Dirty = false
			h.click(labels.EditorWrap)
			requestRepaint(h)
			if editor.snapshot.Wrap || editor.snapshot.HorizontalScrollbarID.IsZero() || tab.Dirty {
				t.Fatal("wrap-off did not enable the horizontal code scrollbar without editing")
			}
			h.click(labels.EditorFind)
			h.typeInto(labels.EditorFindHint, "alpha")
			h.waitFor("plain text match marks", func() bool { return len(editor.marks) == 2 })
			matches := EditorMatches(source, "alpha", false, false)
			if selected := editor.native.Editor.Selection(); selected.Start != matches[0][0] || selected.End != matches[0][1] {
				t.Fatalf("initial match not selected: %+v", selected)
			}
			h.click(labels.EditorNextMatch)
			requestRepaint(h)
			selected := editor.native.Editor.Selection()
			if selected.Start != matches[1][0] || selected.End != matches[1][1] || !h.shows("2/2") {
				t.Fatalf("next plain match not selected: %+v", selected)
			}
			if _, ok := editor.view.CaretBounds(); !ok {
				t.Fatal("far-away match was not scrolled into view")
			}
			h.click(labels.EditorFindHint)
			if err := h.D.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			requestRepaint(h)
			if state.editorEnhance.FindIndex != 0 || !h.shows("1/2") {
				t.Fatal("Shift+Enter did not navigate to the previous match")
			}
			h.click(labels.EditorReplaceToggle)
			h.typeInto(labels.EditorReplace, "replaced")
			h.click(labels.EditorReplaceAll)
			requestRepaint(h)
			if tab.Request.Body.Text != strings.ReplaceAll(source, "alpha", "replaced") || !tab.Dirty {
				t.Fatal("plain-text replace did not change the authored body")
			}
		})
	}
}

func TestBodyContentTypeConflictIsExplicitAndPreservesCustomHeader(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t)
			h.App.ApplySettings(model.Settings{Language: lang})
			tab := h.App.Active()
			tab.Request.Headers = []model.KV{{Key: "content-type", Value: "application/json; charset=utf-8"}}
			tab.Request.Body = model.Body{Mode: model.BodyRaw, ContentType: "application/xml", Text: "<message>hello</message>"}
			h.App.requestTab(tab).section = requestBody
			requestRepaint(h)
			warning := fmt.Sprintf(h.App.S.Request.ContentTypeConflict, tab.Request.Headers[0].Value)
			if !h.shows(warning) || tab.Dirty || tab.Request.Headers[0].Value != "application/json; charset=utf-8" {
				t.Fatal("conflict did not warn without changing the explicit header")
			}
			h.click(fmt.Sprintf(h.App.S.Request.ContentTypeUse, "application/xml"))
			requestRepaint(h)
			if tab.Request.Headers[0].Value != "application/xml" || !tab.Dirty || h.shows(warning) {
				t.Fatal("explicit correction did not resolve the conflict")
			}
		})
	}
	for _, header := range []model.KV{
		{Key: "Content-Type", Value: "application/problem+json"},
		{Key: "Content-Type", Value: "application/xml", Disabled: true},
		{Key: "Content-Type", Value: "{{content_type}}"},
	} {
		req := model.Request{Body: model.Body{Mode: model.BodyJSON}, Headers: []model.KV{header}}
		if index, _ := requestContentTypeConflict(&req); index >= 0 {
			t.Fatalf("compatible, disabled or unresolved header triggered conflict: %+v", header)
		}
	}
}

func TestRequestJSONCompactChangesOnlyWhitespace(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.Body = model.Body{Mode: model.BodyJSON, Text: "{\n  \"z\": 1e+09,\n  \"a\": [1, \"x y\"]\n}"}
	h.App.requestTab(tab).section = requestBody
	requestRepaint(h)
	h.click(h.App.S.Request.Compact)
	requestRepaint(h)
	if tab.Request.Body.Text != `{"z":1e+09,"a":[1,"x y"]}` || !tab.Dirty {
		t.Fatalf("compacted JSON changed lexemes: %q", tab.Request.Body.Text)
	}
	tab.Request.Body.Text = `{"unfinished":`
	tab.Dirty = false
	requestRepaint(h)
	h.click(h.App.S.Request.Compact)
	if tab.Request.Body.Text != `{"unfinished":` || tab.Dirty || !h.shows(h.App.S.Request.InvalidJSON) {
		t.Fatal("compact changed an invalid draft instead of explaining the error")
	}
}

func TestEditorMatchModes(t *testing.T) {
	for _, tt := range []struct {
		src, query           string
		caseSensitive, whole bool
		want                 int
	}{
		{"alpha alphabet Alpha", "alpha", false, false, 3},
		{"alpha alphabet Alpha", "alpha", true, false, 2},
		{"alpha alphabet Alpha", "alpha", false, true, 2},
		{"alpha alphabet Alpha", "alpha", true, true, 1},
		{"中文 alpha 中文", "alpha", false, true, 1},
	} {
		if got := len(EditorMatches(tt.src, tt.query, tt.caseSensitive, tt.whole)); got != tt.want {
			t.Errorf("EditorMatches(%q, %q, case=%v, word=%v) = %d, want %d", tt.src, tt.query, tt.caseSensitive, tt.whole, got, tt.want)
		}
	}
	if got, n := replaceEditorMatches("alpha alphabet", "alpha", "X", false, true, true); got != "X alphabet" || n != 1 {
		t.Fatalf("whole-word replace = %q (%d)", got, n)
	}
}

func TestEditorFindOverlayCountsNavigatesAndReplaces(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.Body = model.Body{Mode: model.BodyJSON, Text: "alpha\nbeta alpha\nAlpha"}
	h.pump()
	h.click(h.App.S.Request.Body)
	h.pump()
	l := h.App.S.P3
	st := &h.App.request.tabs[tab.ID].editorEnhance
	h.click(l.EditorFind)
	h.pump()
	if !st.FindOpen {
		t.Fatal("search button did not open the find overlay")
	}
	h.typeInto(l.EditorFindHint, "alpha")
	h.pump()
	h.pump()
	if !h.shows("1/3") {
		t.Fatalf("case-insensitive count missing; query=%q", st.FindQuery)
	}
	h.click(l.EditorNextMatch)
	h.pump()
	if st.FindIndex != 1 || !h.shows("2/3") {
		t.Fatalf("next match did not advance: index=%d", st.FindIndex)
	}
	h.click(l.EditorCase)
	h.pump()
	if !st.CaseSensitive || !h.shows("2/2") {
		t.Fatal("case toggle did not narrow matches")
	}
	h.click(l.EditorWord)
	h.pump()
	if !st.WholeWord || !h.shows("2/2") {
		t.Fatal("whole-word toggle changed whole-word matches")
	}
	h.click(l.EditorWrap)
	h.pump()
	if !st.WrapOff {
		t.Fatal("wrap toggle did not flip")
	}
	h.click(l.EditorReplaceToggle)
	h.pump()
	if !st.ReplaceOpen {
		t.Fatal("replace row did not expand")
	}
	h.typeInto(l.EditorReplace, "X")
	h.pump()
	h.click(l.EditorReplaceAll)
	h.pump()
	if tab.Request.Body.Text != "X\nbeta X\nAlpha" || !tab.Dirty {
		t.Fatalf("replace all = %q dirty=%v", tab.Request.Body.Text, tab.Dirty)
	}
	if err := h.D.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.pump()
	if st.FindOpen {
		t.Fatal("escape did not close the find overlay")
	}
	h.click(l.EditorFind)
	h.pump()
	if !st.FindOpen {
		t.Fatal("search button did not reopen the find overlay")
	}
	h.click(l.EditorFind)
	h.pump()
	if st.FindOpen {
		t.Fatal("search button did not close the find overlay")
	}
}
