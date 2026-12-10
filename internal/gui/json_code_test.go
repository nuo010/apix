package gui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const jsonCodeNestedSource = `{
  "obj": {
    "list": [
      {"x": 1},
      2
    ],
    "ok": true
  },
  "other": [
    false,
    null
  ]
}`

func jsonCodeTestInputs(t *testing.T) (*ui.Handlers, *ui.Handlers) {
	t.Helper()
	first, second := new(ui.Handlers), new(ui.Handlers)
	page := ui.NewPage(ui.PageConfig{})
	canvas := new(gfx.Canvas)
	canvas.BeginFrame()
	page.Draw(canvas, gfx.Rect{Width: 100, Height: 100}, func(c ui.C) {
		ui.Control(c.Part("first"), "JSON", first).Size(40, 40)
		ui.Control(c.Part("second"), "JSON", second).Size(40, 40)
	})
	canvas.EndFrame()
	if first.Parts().IsZero() || first.Parts() == second.Parts() {
		t.Fatal("controls did not get distinct Parts scopes")
	}
	return first, second
}

func jsonCodeTestDecorate(s *jsonCodeState, input *ui.Handlers) components.CodeEditorSnapshot {
	snapshot := components.CodeEditorSnapshot{Value: s.source}
	s.decorate(&snapshot, input, "折叠 %s（第 %d 行）", "展开 %s（第 %d 行）")
	return snapshot
}

func jsonCodeTestRanges(t *testing.T, snapshot components.CodeEditorSnapshot, want ...components.CodeEditorFoldRange) {
	t.Helper()
	if !slices.Equal(snapshot.FoldedLines, want) {
		t.Fatalf("fold ranges = %v, want %v", snapshot.FoldedLines, want)
	}
	for i, r := range snapshot.FoldedLines {
		if r.LastLine <= r.Header || i > 0 && snapshot.FoldedLines[i-1].LastLine >= r.Header {
			t.Fatalf("invalid or overlapping fold ranges: %v", snapshot.FoldedLines)
		}
	}
}

func TestJSONCodeIndependentFoldsAndAncestorRestoration(t *testing.T) {
	input, otherInput := jsonCodeTestInputs(t)
	var state jsonCodeState
	state.update(jsonCodeNestedSource)
	snapshot := jsonCodeTestDecorate(&state, input)
	if !state.hasRegions() || state.hasCollapsed() || !snapshot.FoldGutter || len(snapshot.FoldMarkers) != 4 {
		t.Fatalf("initial folds = %+v", snapshot.FoldMarkers)
	}
	for i, line := range []int{0, 1, 2, 8} {
		marker := snapshot.FoldMarkers[i]
		if marker.Line != line || marker.ID != input.Parts().At(i+2) || marker.Collapsed {
			t.Fatalf("marker %d = %+v", i, marker)
		}
	}
	if snapshot.FoldMarkers[2].Label != "折叠 []（第 3 行）" {
		t.Fatalf("fold label = %q", snapshot.FoldMarkers[2].Label)
	}
	for _, target := range []gfx.ID{{}, input.Parts().At(0), input.Parts().At(1), input.Parts().At(6), otherInput.Parts().At(2)} {
		if _, ok := state.toggle(target, input); ok {
			t.Fatalf("unrelated target %v toggled a fold", target)
		}
	}
	if _, ok := state.toggle(input.Parts().At(2), nil); ok {
		t.Fatal("nil handlers matched")
	}
	toggle := func(index int) {
		t.Helper()
		offset, ok := state.toggle(input.Parts().At(index+2), input)
		if !ok || offset != state.regions[index].Start || jsonCodeNestedSource[offset] != state.regions[index].Kind[0] {
			t.Fatalf("toggle %d returned %d, %t", index, offset, ok)
		}
	}
	toggle(2) // nested array only
	jsonCodeTestRanges(t, jsonCodeTestDecorate(&state, input), components.CodeEditorFoldRange{Header: 2, LastLine: 5})
	toggle(3) // independent sibling
	toggle(1) // object masks the nested array, but does not clear its state
	jsonCodeTestRanges(t, jsonCodeTestDecorate(&state, input),
		components.CodeEditorFoldRange{Header: 1, LastLine: 7}, components.CodeEditorFoldRange{Header: 8, LastLine: 11})
	toggle(0)
	snapshot = jsonCodeTestDecorate(&state, input)
	jsonCodeTestRanges(t, snapshot, components.CodeEditorFoldRange{Header: 0, LastLine: 12})
	for _, marker := range snapshot.FoldMarkers {
		if !marker.Collapsed {
			t.Fatal("ancestor collapse lost a nested fold")
		}
	}
	toggle(0)
	toggle(1)
	snapshot = jsonCodeTestDecorate(&state, input)
	jsonCodeTestRanges(t, snapshot,
		components.CodeEditorFoldRange{Header: 2, LastLine: 5}, components.CodeEditorFoldRange{Header: 8, LastLine: 11})
	if snapshot.FoldMarkers[2].Label != "展开 []（第 3 行）" || snapshot.Value != jsonCodeNestedSource || state.source != jsonCodeNestedSource {
		t.Fatal("folding changed source or failed to update the action label")
	}
}

func TestJSONCodeUpdateCacheAndSourceChange(t *testing.T) {
	var state jsonCodeState
	state.update(jsonCodeNestedSource)
	state.toggleAll()
	state.update(strings.Clone(jsonCodeNestedSource))
	if !state.hasCollapsed() {
		t.Fatal("equal source cleared folds")
	}
	if allocations := testing.AllocsPerRun(100, func() { state.update(jsonCodeNestedSource) }); allocations != 0 {
		t.Fatalf("unchanged update allocated %g times", allocations)
	}
	snapshot := components.CodeEditorSnapshot{Value: "caller owns value", Caret: 7, SelectionStart: 2, SelectionEnd: 5}
	state.decorate(&snapshot, nil, "Fold %s at %d", "Unfold %s at %d")
	if snapshot.Value != "caller owns value" || snapshot.Caret != 7 || snapshot.SelectionStart != 2 || snapshot.SelectionEnd != 5 {
		t.Fatal("decorate mutated editor text or selection")
	}
	state.update(jsonCodeNestedSource + "\n")
	if state.hasCollapsed() || !state.hasRegions() {
		t.Fatal("changed source did not reset folds")
	}
	state.update("")
	state.decorate(&snapshot, nil, "Fold %s at %d", "Unfold %s at %d")
	state.toggleAll()
	state.reveal(0)
	if state.hasRegions() || state.hasCollapsed() || snapshot.FoldGutter || len(snapshot.FoldMarkers) != 0 || len(snapshot.FoldedLines) != 0 {
		t.Fatal("empty source retained stale decorations")
	}
}

func TestJSONCodeToggleAll(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		want         []components.CodeEditorFoldRange
	}{
		{"nested", jsonCodeNestedSource, []components.CodeEditorFoldRange{{Header: 1, LastLine: 7}, {Header: 8, LastLine: 11}}},
		{"root object", "  {\n\"x\": 1\n}", []components.CodeEditorFoldRange{{Header: 0, LastLine: 2}}},
		{"root array", "[\n1, 2\n]", []components.CodeEditorFoldRange{{Header: 0, LastLine: 2}}},
		{"unfinished root", "{\n\"x\": [\n1\n]", []components.CodeEditorFoldRange{{Header: 1, LastLine: 3}}},
		{"single line", `{"x": [1, 2]}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var state jsonCodeState
			state.update(tc.source)
			state.toggleAll()
			jsonCodeTestRanges(t, jsonCodeTestDecorate(&state, nil), tc.want...)
			state.toggleAll()
			if state.hasCollapsed() || state.source != tc.source {
				t.Fatal("toggleAll did not expand all without editing source")
			}
		})
	}
	// Even just one collapsed child makes the bulk action expand, not collapse.
	var state jsonCodeState
	state.update(jsonCodeNestedSource)
	state.regions[2].collapsed = true
	state.toggleAll()
	if state.hasCollapsed() {
		t.Fatal("partially folded document was not expanded")
	}
}

func TestJSONCodeRevealOnlyHiddenAncestors(t *testing.T) {
	var state jsonCodeState
	state.update(jsonCodeNestedSource)
	state.toggleAll()
	state.regions[0].collapsed = true
	// Revealing a header preserves its own fold and unrelated siblings.
	state.reveal(strings.Index(jsonCodeNestedSource, "["))
	jsonCodeTestRanges(t, jsonCodeTestDecorate(&state, nil),
		components.CodeEditorFoldRange{Header: 2, LastLine: 5}, components.CodeEditorFoldRange{Header: 8, LastLine: 11})
	state.reveal(strings.Index(jsonCodeNestedSource, `"x"`))
	jsonCodeTestRanges(t, jsonCodeTestDecorate(&state, nil), components.CodeEditorFoldRange{Header: 8, LastLine: 11})
	state.reveal(-1)
	state.reveal(len(jsonCodeNestedSource) + 1)
	if !state.hasCollapsed() {
		t.Fatal("out-of-range reveal changed folds")
	}
	// The closing line, including whitespace after the bracket, is hidden too.
	state.reveal(strings.LastIndex(jsonCodeNestedSource, "]"))
	if state.hasCollapsed() {
		t.Fatal("closing-line search stayed hidden")
	}
	state.regions[0].collapsed = true
	state.reveal(len(jsonCodeNestedSource))
	if state.hasCollapsed() {
		t.Fatal("EOF caret stayed hidden")
	}
}

func TestJSONCodePairingDraftsAndCRLF(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		want         []components.CodeEditorFoldRange
	}{
		{"mismatch", "{\n[\n}\n]\n}", nil},
		{"truncated", "{\n[\n1", nil},
		{"unterminated string", "{\n\"value\": \"[\\\"}\n]}", nil},
		{"closed child", "{\n[\n1\n]", []components.CodeEditorFoldRange{{Header: 1, LastLine: 3}}},
		{"child before mismatch", "{\n[\n1\n]\n]", []components.CodeEditorFoldRange{{Header: 1, LastLine: 3}}},
		{"recovery after mismatch", "{\n]\n[\n1\n]", []components.CodeEditorFoldRange{{Header: 2, LastLine: 4}}},
		{"same header", "{\"a\": [{\n\"x\": 1\n}]}", []components.CodeEditorFoldRange{{Header: 0, LastLine: 2}}},
		{"CRLF", "{\r\n\"a\": [\r\n1\r\n]\r\n}\r\n", []components.CodeEditorFoldRange{{Header: 0, LastLine: 4}, {Header: 1, LastLine: 3}}},
		{"braces and escaped quotes", "{\n" + `"a": "} [ \" {", "b": "\\",` + "\n\"c\": [\n1\n]\n}", []components.CodeEditorFoldRange{{Header: 0, LastLine: 5}, {Header: 2, LastLine: 4}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var state jsonCodeState
			state.update(tc.source)
			var got []components.CodeEditorFoldRange
			for _, region := range state.regions {
				got = append(got, components.CodeEditorFoldRange{Header: region.Header, LastLine: region.LastLine})
				if region.End <= region.Start || tc.source[region.Start] != region.Kind[0] || tc.source[region.End-1] != region.Kind[1] {
					t.Fatalf("bad byte pair: %+v", region)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("regions = %v, want %v", got, tc.want)
			}
			lineStarts := []int{0}
			for i := range tc.source {
				if tc.source[i] == '\n' {
					lineStarts = append(lineStarts, i+1)
				}
			}
			if !slices.Equal(state.lineStarts, lineStarts) {
				t.Fatalf("line starts = %v, want %v", state.lineStarts, lineStarts)
			}
		})
	}
}

func TestJSONCodeSelectionWholeTokens(t *testing.T) {
	source := "{\r\n" + `"名称-key": "你好世界", "key:colon": "https://example.test/a-b?q=x:y", "escaped": "a\"b\\c\u4e2d", "n": -12.34e-56, "e": 6E+9, "z": -0, "yes": true, "no": false, "empty": "", "nil": null, "items": [{"x": 1}]` + "\r\n}"
	var state jsonCodeState
	state.update(source)
	state.toggleAll()
	for _, token := range []string{`"名称-key"`, `"你好世界"`, `"key:colon"`, `"https://example.test/a-b?q=x:y"`, `"a\"b\\c\u4e2d"`, "-12.34e-56", "6E+9", "-0", "true", "false", `""`, "null"} {
		t.Run(token, func(t *testing.T) {
			start := strings.Index(source, token)
			want := text.Span{Start: start, End: start + len(token)}
			if token[0] == '"' && len(token) > 2 {
				want.Start++
				want.End--
			}
			// Check every byte, including UTF-8 continuation bytes and quotes.
			for offset := start; offset < start+len(token); offset++ {
				got, ok := state.selection(offset)
				if !ok || got != want {
					t.Fatalf("selection(%d) = %+v, %t, want %+v", offset, got, ok, want)
				}
			}
		})
	}
	for _, offset := range []int{-1, len(source), len(source) + 1, 1, 2, strings.Index(source, ": "), strings.Index(source, ", "), strings.Index(source, ": ") + 1, len(source) - 1} {
		if span, ok := state.selection(offset); ok {
			t.Fatalf("punctuation/whitespace offset %d selected %+v", offset, span)
		}
	}
	for _, container := range []string{source, `[{"x": 1}]`, `{"x": 1}`} {
		start := strings.Index(source, container)
		span, ok := state.selection(start)
		if !ok || span != (text.Span{Start: start, End: start + len(container)}) {
			t.Fatalf("container %q selection = %+v, %t", container, span, ok)
		}
	}
	if state.source != source || !state.hasCollapsed() {
		t.Fatal("selection changed source or fold state")
	}
}

func TestJSONCodeSelectionDraftBoundaries(t *testing.T) {
	for _, source := range []string{"tru", "trueish", "nullish", "-", "01", "1e-", "12x", "1.", `"unfinished\"`, "{\n]"} {
		var state jsonCodeState
		state.update(source)
		for offset := range len(source) {
			if span, ok := state.selection(offset); ok {
				t.Fatalf("draft %q selection(%d) = %+v", source, offset, span)
			}
		}
	}
	var state jsonCodeState
	state.update(`{"ready": true, "next":`)
	span, ok := state.selection(strings.Index(state.source, "true") + 2)
	if !ok || state.source[span.Start:span.End] != "true" {
		t.Fatal("complete token in an unfinished document was not selectable")
	}
}

func TestJSONCodeAdjacentHeaderRangesDoNotOverlap(t *testing.T) {
	var state jsonCodeState
	state.update("[\n1\n], [\n2\n]")
	for i := range state.regions {
		state.regions[i].collapsed = true
	}
	jsonCodeTestRanges(t, jsonCodeTestDecorate(&state, nil), components.CodeEditorFoldRange{Header: 0, LastLine: 2})
	state.regions[0].collapsed = false
	jsonCodeTestRanges(t, jsonCodeTestDecorate(&state, nil), components.CodeEditorFoldRange{Header: 2, LastLine: 4})
}

func TestJSONCodeLargeInput(t *testing.T) {
	// Deep and wide inputs catch recursive scanners and per-container rescans.
	const count = 20000
	for _, tc := range []struct {
		name, source string
		regions      int
	}{
		{"deep", strings.Repeat("[\n", count) + "null\n" + strings.Repeat("]\n", count), count},
		{"wide", "[\n" + strings.Repeat("{\n\"name\": \"中文\", \"n\": -2.5e-9\n},\n", count) + "]", count + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var state jsonCodeState
			state.update(tc.source)
			if len(state.regions) != tc.regions {
				t.Fatalf("got %d regions, want %d", len(state.regions), tc.regions)
			}
			state.toggleAll()
			snapshot := jsonCodeTestDecorate(&state, nil)
			if snapshot.Value != tc.source || !state.hasCollapsed() {
				t.Fatal("large document was changed or not folded")
			}
			offset := strings.LastIndex(tc.source, "null")
			if offset < 0 {
				offset = strings.LastIndex(tc.source, "-2.5e-9")
			}
			for range 100 {
				if _, ok := state.selection(offset); !ok {
					t.Fatal("cached token lookup failed")
				}
				state.update(tc.source)
			}
			state.reveal(offset)
			line := strings.Count(tc.source[:offset], "\n")
			for _, r := range jsonCodeTestDecorate(&state, nil).FoldedLines {
				if r.Header < line && line <= r.LastLine {
					t.Fatal("large document search result stayed hidden")
				}
			}
		})
	}
}

func TestJSONCodePickKeyValueObjectAndArray(t *testing.T) {
	const source = `{
  "data": {
    "records": [
      {
        "constructionId": "c4ee",
        "inspectStatus": "正常"
      }
    ]
  }
}`
	var state jsonCodeState
	state.update(source)
	keyAt := strings.Index(source, `"constructionId"`)
	got, ok := state.pick(keyAt + 2)
	if !ok || got.key != "constructionId" || got.value != "c4ee" || !strings.Contains(got.object, `"inspectStatus"`) || got.hasArray {
		t.Fatalf("key pick = %+v ok=%t", got, ok)
	}
	if !strings.HasPrefix(got.object, "{") || !strings.Contains(got.object, "\n}") {
		t.Fatalf("object braces are not aligned:\n%s", got.object)
	}
	valAt := strings.Index(source, `"c4ee"`)
	got, ok = state.pick(valAt + 1)
	if !ok || got.key != "constructionId" || got.value != "c4ee" {
		t.Fatalf("value pick = %+v ok=%t", got, ok)
	}
	arrayAt := strings.Index(source, `"records"`)
	got, ok = state.pick(arrayAt + 2)
	if !ok || got.key != "records" || !strings.HasPrefix(got.value, "[") || !strings.Contains(got.array, `"constructionId"`) || !strings.Contains(got.object, `"records"`) {
		t.Fatalf("array property pick = %+v ok=%t", got, ok)
	}
	spaced := "{\n  \"total\": 218   ,\n  \"size\": 20\n}"
	var spacedState jsonCodeState
	spacedState.update(spaced)
	blank := strings.Index(spaced, "218") + len("218") + 2
	got, ok = spacedState.pick(blank)
	if !ok || got.key != "total" || got.value != "218" || strings.Contains(got.value, "size") {
		t.Fatalf("blank after value pick = %+v ok=%t", got, ok)
	}
	got, ok = spacedState.pick(strings.Index(spaced, "\n  \"size\""))
	if !ok || got.key != "total" || got.value != "218" || got.valueSpan.End-got.valueSpan.Start != len("218") {
		t.Fatalf("newline after value pick = %+v ok=%t", got, ok)
	}
	bracket := strings.Index(source, "[")
	got, ok = state.pick(bracket)
	if !ok || !got.hasArray || !strings.Contains(got.array, "c4ee") || got.key != "records" {
		t.Fatalf("bracket pick = %+v ok=%t", got, ok)
	}
}

func BenchmarkJSONCodeUpdate(b *testing.B) {
	for _, count := range []int{1000, 10000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			source := strings.Repeat("[\n", count) + "null\n" + strings.Repeat("]\n", count)
			var state jsonCodeState
			b.SetBytes(int64(len(source)))
			b.ReportAllocs()
			for b.Loop() {
				state.update(source)
				state.update("")
			}
		})
	}
}
