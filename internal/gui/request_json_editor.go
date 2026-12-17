package gui

import (
	"github.com/apix/apix/internal/format"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type requestJSONEditor struct {
	focusOnOpen            bool
	view                   components.CodeEditor
	native                 app.TextInput
	input                  ui.Handlers
	snapshot               components.CodeEditorSnapshot
	tokens                 [][]format.Token
	palette                Palette
	theme                  ui.Theme
	app                    *App
	tab                    *Tab
	paint                  func(*ui.DrawContext)
	synced                 string
	committed              string
	dragging               bool
	syntax                 editorSyntax
	varScratch             []varToken
	structure              jsonCodeState
	marks                  []text.Span
	cellWidth              float32
	foldLabel, unfoldLabel string
}

type editorSyntax uint8

const (
	syntaxJSON editorSyntax = iota
	syntaxXML
	syntaxPlain
)

func (editor *requestJSONEditor) declare(c ui.C, a *App, t *Tab, source *string, label string, palette Palette) bool {
	return editor.declareWithSyntax(c, a, t, source, label, palette, syntaxJSON, "json-body")
}

// declareRaw edits a raw body: XML gets markup colors, other text stays plain.
func (editor *requestJSONEditor) declareRaw(c ui.C, a *App, t *Tab, source *string, label string, palette Palette, xml bool) bool {
	syntax := syntaxPlain
	if xml {
		syntax = syntaxXML
	}
	return editor.declareWithSyntax(c, a, t, source, label, palette, syntax, "raw-body")
}

func (editor *requestJSONEditor) declareWithSyntax(c ui.C, a *App, t *Tab, source *string, label string, palette Palette, syntax editorSyntax, part string) bool {
	if editor.native.Editor == nil {
		editor.native = app.TextInput{Editor: text.NewEditor(*source), HideNativeOverlays: true, NavigationKeys: true}
		editor.native.Editor.MoveTo(0, false)
		editor.input = ui.Handlers{Role: gfx.RoleTextField, Text: editor.textInput, Pointer: editor.pointer, Key: editor.key, Scroll: editor.view.Scroll}
		editor.snapshot = components.CodeEditorSnapshot{LineNumbers: true, CurrentLine: true, Wrap: true, HighlightLine: editor.highlight}
		editor.synced, editor.committed = *source, editor.native.Editor.CommittedString()
		editor.paint = editor.draw
	}
	doc := editor.native.Editor
	if *source != editor.synced {
		doc.SetSelection(text.Range{End: doc.RuneCount()})
		doc.Paste(*source)
		editor.synced, editor.committed = *source, doc.CommittedString()
	}
	value := doc.CommittedString()
	changed := value != editor.committed
	if changed {
		*source, editor.synced, editor.committed = value, value, value
	}
	if display := doc.String(); display != editor.snapshot.Value || editor.syntax != syntax {
		editor.syntax = syntax
		switch syntax {
		case syntaxXML:
			editor.tokens = format.TokenizeXMLDraft(display)
		case syntaxPlain:
			editor.tokens = nil
		default:
			editor.tokens = format.TokenizeJSONDraft(display)
		}
		editor.snapshot.Value = display
	}
	if syntax == syntaxJSON {
		editor.structure.update(doc.String())
	}
	editor.foldLabel, editor.unfoldLabel = a.S.P3.EditorFoldLine, a.S.P3.EditorUnfoldLine
	editor.palette = palette
	editor.theme = *c.Theme()
	editor.app = a
	editor.tab = t
	if st := a.request.tabs[t.ID]; st != nil {
		editor.snapshot.Wrap = !st.editorEnhance.WrapOff
		editor.marks = editor.marks[:0]
		if st.editorEnhance.FindOpen && st.editorEnhance.FindQuery != "" {
			for _, m := range editorMatchBytes(*source, st.editorEnhance.FindQuery, st.editorEnhance.CaseSensitive, st.editorEnhance.WholeWord) {
				editor.marks = append(editor.marks, text.Span{Start: m[0], End: m[1]})
			}
		}
		if st.editorEnhance.revealSet {
			r := st.editorEnhance.reveal
			doc.SetSelection(text.Range{Start: r[0], End: r[1]})
			editor.structure.reveal(doc.ByteOffset(r[0]))
			editor.view.Reveal(doc.ByteOffset(r[0]))
			st.editorEnhance.revealSet = false
		}
	}
	id := ui.ID(c.Part(part))
	box := ui.Control(c.Part(part), label, &editor.input).
		HitWith(id, label, gfx.HitOptions{
			Role: gfx.RoleTextField, Cursor: gfx.PointerCursorText, Value: editor.snapshot.Value,
			Multiline: true, Placement: &editor.view, HideNativeOverlays: true,
		}).FillWidth().Grow(1).MinHeight(Space6 * 4)
	editor.snapshot.ScrollbarID = editor.input.Parts().At(0)
	editor.snapshot.HorizontalScrollbarID = editor.input.Parts().At(1)
	if editor.focusOnOpen {
		c.Canvas().RequestFocus(id)
		editor.focusOnOpen = false
	}
	box.Draw(editor.paint)
	return changed
}

func (editor *requestJSONEditor) draw(d *ui.DrawContext) {
	doc := editor.native.Editor
	selection := doc.Selection()
	editor.snapshot.Caret = doc.ByteOffset(doc.Caret())
	editor.snapshot.SelectionStart = doc.ByteOffset(selection.Start)
	editor.snapshot.SelectionEnd = doc.ByteOffset(selection.End)
	editor.snapshot.Focused, editor.snapshot.ShowCaret = d.State.Focused, d.State.Focused
	editor.snapshot.CompositionStart, editor.snapshot.CompositionEnd = 0, 0
	if marked, ok := doc.Composition(); ok {
		editor.snapshot.CompositionStart = doc.ByteOffset(marked.Start)
		editor.snapshot.CompositionEnd = doc.ByteOffset(marked.End)
	}
	theme := *d.Theme
	editor.cellWidth, _ = d.Canvas.MonoCellSize(theme.Metrics.FontSizeM, editor.snapshot.MonoFace)
	theme.MutedForeground = d.Fade(editor.palette.CodeLineNo)
	theme.Background = theme.Card
	theme.Input = theme.Border.WithAlpha(0.4)
	theme.Primary = theme.Input // Viva uses Primary for the focused editor border.
	editor.snapshot.MarkLayers = []components.CodeEditorMarkLayer{{Spans: editor.marks, Color: theme.Selection}}
	if editor.syntax == syntaxJSON {
		editor.structure.reveal(editor.snapshot.Caret)
		editor.structure.decorate(&editor.snapshot, &editor.input, editor.foldLabel, editor.unfoldLabel)
	}
	editor.view.Paint(d.Canvas, theme, d.Rect, editor.snapshot)
}

func (editor *requestJSONEditor) textInput(context app.TextInputContext) *app.TextInput {
	editor.native.Bounds = context.Bounds
	if caret, ok := editor.view.CaretBounds(); ok {
		editor.native.Bounds = caret
	}
	return &editor.native
}

func (editor *requestJSONEditor) highlight(_ string, line int, lineText string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	varToks := parseVarTokens(lineText, editor.varScratch)
	editor.varScratch = varToks
	colors := [...]ui.Color{
		format.Key: editor.palette.CodeKey, format.String: editor.palette.CodeString,
		format.Number: editor.palette.CodeNumber, format.Literal: editor.palette.CodeLiteral,
		format.Punctuation: editor.palette.CodePunct, format.Comment: editor.palette.CodeLineNo,
	}
	if line < len(editor.tokens) {
		for _, token := range editor.tokens[line] {
			if token.Kind == format.Plain {
				continue
			}
			if len(varToks) == 0 {
				dst = append(dst, components.CodeEditorRun{Start: token.Start, End: token.End, Color: colors[token.Kind]})
				continue
			}
			// Split JSON token around any overlapping {{var}} placeholders so variable
			// colors take precedence cleanly without overlapping runs.
			pos := token.Start
			for _, vt := range varToks {
				if vt.End <= pos || vt.Start >= token.End {
					continue
				}
				if vt.Start > pos {
					dst = append(dst, components.CodeEditorRun{Start: pos, End: vt.Start, Color: colors[token.Kind]})
				}
				if vt.End > pos {
					pos = min(vt.End, token.End)
				}
			}
			if pos < token.End {
				dst = append(dst, components.CodeEditorRun{Start: pos, End: token.End, Color: colors[token.Kind]})
			}
		}
	}
	for _, vt := range varToks {
		status := varStatusUnresolved
		if editor.app != nil {
			status = editor.app.varTokenStatus(editor.tab, vt.Name)
		}
		fg, _, _ := varStatusColors(&editor.theme, status)
		dst = append(dst, components.CodeEditorRun{Start: vt.Start, End: vt.End, Color: fg})
	}
	return dst
}

func (editor *requestJSONEditor) pointer(event gfx.PointerEvent) gfx.EventResult {
	if editor.syntax == syntaxJSON && event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		if result := editor.toggleFold(event.Target); result.Handled {
			return result
		}
	}
	if result := editor.view.Pointer(event); result.Handled {
		return result
	}
	switch event.Kind {
	case gfx.PointerUp:
		editor.dragging = false
		return gfx.EventResult{}
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
	case gfx.PointerMove:
		if !editor.dragging {
			return gfx.EventResult{}
		}
	default:
		return gfx.EventResult{}
	}
	offset, ok := editor.view.OffsetAt(gfx.Point{X: event.X, Y: event.Y})
	if !ok {
		return gfx.EventResult{}
	}
	doc := editor.native.Editor
	if editor.syntax == syntaxJSON && event.Kind == gfx.PointerDown && event.ClickCount == 2 {
		// Token hits use the character cell, not its nearest insertion point.
		offset, _ = editor.view.OffsetAt(gfx.Point{X: event.X - editor.cellWidth/2, Y: event.Y})
		if span, ok := editor.structure.selection(offset); ok {
			doc.SetSelection(text.Range{Start: doc.RuneIndex(span.Start), End: doc.RuneIndex(span.End)})
			editor.dragging = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	doc.MoveTo(doc.RuneIndex(offset), editor.dragging || event.Modifiers&gfx.ModifierShift != 0)
	editor.dragging = true
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (editor *requestJSONEditor) toggleFold(target gfx.ID) gfx.EventResult {
	if offset, ok := editor.structure.toggle(target, &editor.input); ok {
		editor.native.Editor.MoveTo(editor.native.Editor.RuneIndex(offset), false)
		editor.dragging = false
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (editor *requestJSONEditor) key(event gfx.KeyEvent) gfx.EventResult {
	if event.Release {
		return gfx.EventResult{}
	}
	if editor.syntax == syntaxJSON && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		if result := editor.toggleFold(event.Target); result.Handled {
			return result
		}
	}
	movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
	if movement == components.TextareaMoveNone {
		return gfx.EventResult{}
	}
	doc := editor.native.Editor
	offset := editor.view.Move(doc.String(), doc.ByteOffset(doc.Caret()), movement)
	doc.MoveTo(doc.RuneIndex(offset), extend)
	return gfx.EventResult{Handled: true, Repaint: true}
}
