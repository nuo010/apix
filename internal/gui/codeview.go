package gui

import (
	"github.com/apix/apix/internal/format"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type responseCodeView struct {
	view                   components.CodeEditor
	editor                 *text.Editor
	input                  ui.Handlers
	snapshot               components.CodeEditorSnapshot
	tokens                 [][]format.Token
	palette                Palette
	paint                  func(*ui.DrawContext)
	dragging               bool
	flat                   bool
	json                   bool
	structure              jsonCodeState
	foldLabel, unfoldLabel string
	marks                  []text.Span
	cellWidth              float32
	frame                  bool
}

func (v *responseCodeView) set(value string, tokens [][]format.Token) {
	if v.editor != nil && v.snapshot.Value == value {
		return
	}
	v.editor = text.NewEditor(value)
	v.editor.MoveTo(0, false)
	v.tokens = tokens
	v.view = components.CodeEditor{}
	v.structure = jsonCodeState{}
	if v.paint == nil {
		v.paint = v.draw
		v.input.Key = v.key
		v.input.Pointer = v.pointer
		v.input.Scroll = v.view.Scroll
		v.snapshot.HighlightLine = v.highlight
	}
	v.snapshot.Value = value
	v.snapshot.ReadOnly = true
	v.snapshot.LineNumbers = true
	v.snapshot.ShowIndentGuides = true
}

func (v *responseCodeView) declare(c ui.C, label string, palette Palette, wrap bool, marks []text.Span) {
	v.palette = palette
	v.snapshot.Wrap = wrap
	v.marks = marks
	if v.json {
		v.structure.update(v.snapshot.Value)
	}
	b := ui.Control(c, label, &v.input).FillWidth().Grow(1).MinHeight(Space6 * 3)
	v.snapshot.ScrollbarID = v.input.Parts().At(0)
	v.snapshot.HorizontalScrollbarID = v.input.Parts().At(1)
	b.Draw(v.paint).Focus(ui.Look{}.Ring(2, c.Theme().Ring)).Transition()
	if v.frame {
		// The editor fills its rectangle, which covers a border painted underneath.
		b.DrawOver(func(d *ui.DrawContext) {
			d.Canvas.RoundedOutline(d.Rect, d.Theme.Metrics.RadiusControl, 1, d.Theme.Border)
		})
	}
}

func (v *responseCodeView) draw(d *ui.DrawContext) {
	selection := v.editor.Selection()
	v.snapshot.SelectionStart = v.editor.ByteOffset(selection.Start)
	v.snapshot.SelectionEnd = v.editor.ByteOffset(selection.End)
	v.snapshot.Caret = v.editor.ByteOffset(v.editor.Caret())
	v.snapshot.Focused = d.State.Focused
	theme := *d.Theme
	v.cellWidth, _ = d.Canvas.MonoCellSize(theme.Metrics.FontSizeM, v.snapshot.MonoFace)
	theme.MutedForeground = d.Fade(v.palette.CodeLineNo)
	theme.Input = theme.Border
	if v.flat {
		theme.Background = theme.Card
		theme.Input = theme.Card.WithAlpha(0)
		theme.Metrics.RadiusControl = 0
	}
	theme.Primary = theme.Input // Viva uses Primary for the focused editor border.
	v.snapshot.MarkLayers = []components.CodeEditorMarkLayer{{Spans: v.marks, Color: theme.Selection}}
	if v.json {
		v.structure.reveal(v.snapshot.Caret)
		v.structure.decorate(&v.snapshot, &v.input, v.foldLabel, v.unfoldLabel)
	} else {
		v.snapshot.FoldGutter = false
		v.snapshot.FoldedLines, v.snapshot.FoldMarkers = nil, nil
	}
	v.view.Paint(d.Canvas, theme, d.Rect, v.snapshot)
	if d.State.FocusVisible {
		d.Canvas.RoundedOutline(d.Rect.Inset(gfx.All(1)), d.Theme.Metrics.RadiusControl, 2, d.Theme.Ring)
	}
}

func (v *responseCodeView) highlight(_ string, line int, _ string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	if line >= len(v.tokens) {
		return dst
	}
	for _, token := range v.tokens[line] {
		var color ui.Color
		switch token.Kind {
		case format.Key:
			color = v.palette.CodeKey
		case format.String:
			color = v.palette.CodeString
		case format.Number:
			color = v.palette.CodeNumber
		case format.Literal:
			color = v.palette.CodeLiteral
		case format.Punctuation:
			color = v.palette.CodePunct
		case format.Comment:
			color = v.palette.CodeLineNo
		default:
			continue
		}
		dst = append(dst, components.CodeEditorRun{Start: token.Start, End: token.End, Color: color})
	}
	return dst
}

func (v *responseCodeView) pointer(event gfx.PointerEvent) gfx.EventResult {
	if v.json && event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		if result := v.toggleFold(event.Target); result.Handled {
			return result
		}
	}
	if result := v.view.Pointer(event); result.Handled {
		return result
	}
	if event.Kind == gfx.PointerUp {
		v.dragging = false
		return gfx.EventResult{}
	}
	if event.Kind != gfx.PointerDown && (event.Kind != gfx.PointerMove || !v.dragging) {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown && event.Button != gfx.PointerButtonPrimary {
		return gfx.EventResult{}
	}
	offset, ok := v.view.OffsetAt(gfx.Point{X: event.X, Y: event.Y})
	if !ok {
		return gfx.EventResult{}
	}
	if v.json && event.Kind == gfx.PointerDown && event.ClickCount == 2 {
		// Token hits use the character cell, not its nearest insertion point.
		offset, _ = v.view.OffsetAt(gfx.Point{X: event.X - v.cellWidth/2, Y: event.Y})
		if span, ok := v.structure.selection(offset); ok {
			v.editor.SetSelection(text.Range{Start: v.editor.RuneIndex(span.Start), End: v.editor.RuneIndex(span.End)})
			v.dragging = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	extend := v.dragging || event.Modifiers&gfx.ModifierShift != 0
	v.editor.MoveTo(v.editor.RuneIndex(offset), extend)
	v.dragging = true
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (v *responseCodeView) toggleFold(target gfx.ID) gfx.EventResult {
	if offset, ok := v.structure.toggle(target, &v.input); ok {
		v.editor.MoveTo(v.editor.RuneIndex(offset), false)
		v.dragging = false
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (v *responseCodeView) key(event gfx.KeyEvent) gfx.EventResult {
	if event.Release {
		return gfx.EventResult{}
	}
	if v.json && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		if result := v.toggleFold(event.Target); result.Handled {
			return result
		}
	}
	movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
	if movement == components.TextareaMoveNone {
		return gfx.EventResult{}
	}
	offset := v.view.Move(v.snapshot.Value, v.editor.ByteOffset(v.editor.Caret()), movement)
	v.editor.MoveTo(v.editor.RuneIndex(offset), extend)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (v *responseCodeView) selectMatch(match text.Span) {
	v.structure.reveal(match.Start)
	v.structure.reveal(match.End)
	v.editor.SetSelection(text.Range{Start: v.editor.RuneIndex(match.Start), End: v.editor.RuneIndex(match.End)})
	v.view.Reveal(match.Start)
}

func (v *responseCodeView) selectedText() string {
	selection := v.editor.Selection()
	return v.snapshot.Value[v.editor.ByteOffset(selection.Start):v.editor.ByteOffset(selection.End)]
}
