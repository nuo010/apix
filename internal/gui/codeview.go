package gui

import (
	"strings"
	"unicode/utf8"

	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/gui/icons"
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
	hTrack, hThumb         gfx.Rect
	dragH                  bool
	jsonMenu               bool
	jsonMenuAt             gfx.Point
	jsonHit                jsonPick
	jsonCopyKey            string
	jsonCopyValue          string
	jsonCopyObject         string
	jsonCopyArray          string
	jsonCopyAll            string
	jsonFoldObject         string
	jsonUnfoldObject       string
	jsonFoldArray          string
	jsonUnfoldArray        string
	copyText               func(string)
}

func guiDisplayText(value string) string {
	if !strings.ContainsRune(value, 0) && utf8.ValidString(value) {
		return value
	}
	// Windows text rendering rejects NUL; editor byte offsets require valid UTF-8.
	return strings.Map(func(r rune) rune {
		if r == 0 {
			return '␀'
		}
		return r
	}, value)
}

func (v *responseCodeView) set(value string, tokens [][]format.Token) {
	if safe := guiDisplayText(value); safe != value {
		value, tokens = safe, nil
	}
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
	b.Draw(v.paint).Transition()
	if v.frame {
		// The editor fills its rectangle, which covers a border painted underneath.
		b.DrawOver(func(d *ui.DrawContext) {
			d.Canvas.RoundedOutline(d.Rect, d.Theme.Metrics.RadiusControl, 1, d.Theme.Border)
		})
	}
	if v.json && v.jsonMenu {
		ui.ContextMenuAt(c, b, &v.jsonMenu, v.jsonMenuAt, func(menu *ui.MenuItems) {
			var width, trim float32
			var rowIcons = make(map[string]gfx.Icon, 7)
			item := func(label string, icon gfx.Icon) bool {
				rowIcons[label] = icon
				width = max(width, components.ContextMenuItemWidth(c.Canvas(), *c.Theme(), components.ContextMenuItem{Label: label, Icon: icon})+Space1)
				return menu.Item(label).Icon(icon).Clicked()
			}
			hit := v.jsonHit
			if hit.hasKey && item(v.jsonCopyKey, icons.Hash) && v.copyText != nil {
				v.copyText(hit.key)
				v.selectSource(hit.keySpan)
			}
			if hit.hasValue && item(v.jsonCopyValue, icons.Variable) && v.copyText != nil {
				v.copyText(hit.value)
				v.selectSource(hit.valueSpan)
			}
			if hit.hasObject && item(v.jsonCopyObject, icons.Braces) && v.copyText != nil {
				v.copyText(hit.object)
				v.selectSource(hit.objectSpan)
			}
			if hit.hasArray && item(v.jsonCopyArray, icons.ListChecks) && v.copyText != nil {
				v.copyText(hit.array)
				v.selectSource(hit.arraySpan)
			}
			v.jsonFoldItem(item, hit.objectSpan, v.jsonFoldObject, v.jsonUnfoldObject)
			v.jsonFoldItem(item, hit.arraySpan, v.jsonFoldArray, v.jsonUnfoldArray)
			if v.jsonCopyAll != "" && item(v.jsonCopyAll, icons.Copy) && v.copyText != nil {
				v.copyText(v.snapshot.Value)
				v.selectSource(text.Span{Start: 0, End: len(v.snapshot.Value)})
			}
			menu.WidthRange(width, width)
			menu.Unpainted().DrawPanel(func(canvas *gfx.Canvas, bounds gfx.Rect, theme gfx.Theme) {
				// Viva reapplies its minimum during painting, after placement.
				trim = max(0, bounds.Width-width)
				bounds.Width -= trim
				hits := canvas.Hits()
				for i := len(hits) - 1; i >= 0; i-- {
					if hits[i].Role == gfx.RoleMenu || hits[i].BlockSurface {
						hits[i].Bounds.Width = bounds.Width
					}
					if hits[i].BlockSurface {
						break
					}
				}
				radius := theme.Metrics.RadiusSurface
				canvas.Elevate(bounds, radius, gfx.ShadowSM)
				canvas.RoundedBorder(bounds, radius, 1, theme.Border, theme.Popover)
			}).DrawItem(func(parts ui.MenuItemParts) {
				row := parts.Rect
				row.Width -= trim
				hits := parts.Canvas.Hits()
				if len(hits) != 0 && hits[len(hits)-1].Role == gfx.RoleMenuItem {
					hits[len(hits)-1].Bounds.Width = row.Width
				}
				if parts.Active {
					parts.Canvas.Rounded(row, parts.Theme.Metrics.RadiusControl, parts.Theme.Accent)
				}
				icon := gfx.Rect{X: row.X + Space2, Y: row.Y + (row.Height-Space4)/2, Width: Space4, Height: Space4}
				parts.Canvas.DrawIcon(rowIcons[parts.Label], icon, parts.Foreground)
				x := icon.Right() + Space2
				parts.Canvas.Label(parts.Label, gfx.Rect{X: x, Y: row.Y, Width: max(0, row.Right()-x-Space2), Height: row.Height}, gfx.TextStyle{
					Size: parts.Theme.Metrics.FontSizeM, Color: parts.Foreground,
				})
			})
		})
	}
}

func (v *responseCodeView) draw(d *ui.DrawContext) {
	selection := v.editor.Selection()
	v.snapshot.SelectionStart = v.editor.ByteOffset(selection.Start)
	v.snapshot.SelectionEnd = v.editor.ByteOffset(selection.End)
	v.snapshot.Caret = v.editor.ByteOffset(v.editor.Caret())
	v.snapshot.Focused = d.State.Focused
	v.snapshot.ShowCaret = v.snapshot.CurrentLine && d.State.Focused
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
	if v.frame && !v.snapshot.Wrap {
		// The built-in bar starts after the line numbers, so at scroll 0 the
		// thumb looks like it can still move left. Draw our own across the box.
		v.snapshot.HorizontalScrollbarID = gfx.ID{}
	}
	v.snapshot.MarkLayers = []components.CodeEditorMarkLayer{{Spans: v.marks, Color: theme.Selection}}
	if v.json {
		v.structure.reveal(v.snapshot.Caret)
		v.structure.decorate(&v.snapshot, &v.input, v.foldLabel, v.unfoldLabel)
	} else {
		v.snapshot.FoldGutter = false
		v.snapshot.FoldedLines, v.snapshot.FoldMarkers = nil, nil
	}
	if v.frame {
		v.paintSnippetChrome(d, &theme)
		theme.Background = theme.Card
		theme.Background.Alpha = 0
		theme.Background.Red = 1
	}
	v.view.Paint(d.Canvas, theme, d.Rect, v.snapshot)
	if v.frame && !v.snapshot.Wrap {
		v.paintSnippetScrollbar(d)
	} else {
		v.hTrack, v.hThumb = gfx.Rect{}, gfx.Rect{}
	}
}

func (v *responseCodeView) paintSnippetChrome(d *ui.DrawContext, theme *ui.Theme) {
	d.Canvas.Fill(d.Rect, d.Fade(theme.Card))
	gw := v.snippetGutterWidth(theme)
	if gw <= 0 {
		return
	}
	if gw > d.Rect.Width {
		gw = d.Rect.Width
	}
	d.Canvas.Fill(gfx.Rect{X: d.Rect.X, Y: d.Rect.Y, Width: gw, Height: d.Rect.Height}, d.Fade(theme.Muted))
	d.Canvas.Fill(gfx.Rect{X: d.Rect.X + gw - 1, Y: d.Rect.Y, Width: 1, Height: d.Rect.Height}, d.Fade(theme.Border))
}

func (v *responseCodeView) snippetGutterWidth(theme *ui.Theme) float32 {
	if !v.snapshot.LineNumbers || v.cellWidth <= 0 {
		return 0
	}
	lines := strings.Count(v.snapshot.Value, "\n") + 1
	digits := 1
	for n := lines; n >= 10; n /= 10 {
		digits++
	}
	if digits < 2 {
		digits = 2
	}
	return theme.Metrics.TextInsetX() + float32(digits+2)*v.cellWidth
}

func (v *responseCodeView) paintSnippetScrollbar(d *ui.DrawContext) {
	maxX := v.view.MaxScrollX()
	v.hTrack, v.hThumb = gfx.Rect{}, gfx.Rect{}
	if maxX <= 0 || d.Rect.Width <= 4 || d.Rect.Height <= 10 {
		return
	}
	track := gfx.Rect{X: d.Rect.X + 2, Y: d.Rect.Y + d.Rect.Height - 8, Width: d.Rect.Width - 4, Height: 6}
	viewW := d.Rect.Width
	thumbW := track.Width * (viewW / (viewW + maxX))
	if thumbW < 18 {
		thumbW = 18
	}
	if thumbW > track.Width {
		thumbW = track.Width
	}
	travel := track.Width - thumbW
	pos := float32(0)
	if travel > 0 {
		pos = v.view.ScrollX() / maxX * travel
	}
	thumb := gfx.Rect{X: track.X + pos, Y: track.Y, Width: thumbW, Height: track.Height}
	d.Canvas.Rounded(track, 3, d.Fade(d.Theme.Muted))
	d.Canvas.Rounded(thumb, 3, d.Fade(d.Theme.Border))
	v.hTrack, v.hThumb = track, thumb
}

func (v *responseCodeView) selectSource(span text.Span) {
	if v.editor == nil || span.End <= span.Start {
		return
	}
	v.structure.reveal(span.Start)
	v.structure.reveal(span.End - 1)
	v.editor.SetSelection(text.Range{Start: v.editor.RuneIndex(span.Start), End: v.editor.RuneIndex(span.End)})
}

func (v *responseCodeView) scrubSnippet(x float32) {
	maxX := v.view.MaxScrollX()
	travel := v.hTrack.Width - v.hThumb.Width
	if maxX <= 0 || travel <= 0 {
		return
	}
	pos := x - v.hTrack.X - v.hThumb.Width/2
	if pos < 0 {
		pos = 0
	}
	if pos > travel {
		pos = travel
	}
	v.view.SetScrollX(pos / travel * maxX)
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
	point := gfx.Point{X: event.X, Y: event.Y}
	if v.frame && v.hTrack.Width > 0 {
		switch event.Kind {
		case gfx.PointerDown:
			if event.Button == gfx.PointerButtonPrimary && rectContains(v.hTrack, point) {
				v.dragH = true
				v.scrubSnippet(event.X)
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		case gfx.PointerMove:
			if v.dragH {
				v.scrubSnippet(event.X)
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		case gfx.PointerUp:
			if v.dragH {
				v.dragH = false
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
	}
	if v.json && event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary {
		offset, ok := v.view.OffsetAt(point)
		if !ok {
			offset, ok = v.view.OffsetAt(gfx.Point{X: event.X - v.cellWidth/2, Y: event.Y})
		}
		if ok {
			if hit, found := v.structure.pick(offset); found {
				v.jsonMenu = true
				v.jsonMenuAt = point
				v.jsonHit = hit
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
	}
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

func (v *responseCodeView) jsonFoldItem(item func(string, gfx.Icon) bool, span text.Span, foldLabel, unfoldLabel string) {
	_, collapsed, ok := v.structure.regionAt(span)
	if !ok {
		return
	}
	label, icon := foldLabel, icons.ChevronUp
	if collapsed {
		label, icon = unfoldLabel, icons.ChevronDown
	}
	if label == "" || !item(label, icon) {
		return
	}
	offset, ok := v.structure.setCollapsed(span, !collapsed)
	if !ok || v.editor == nil {
		return
	}
	v.editor.MoveTo(v.editor.RuneIndex(offset), false)
	v.dragging = false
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
