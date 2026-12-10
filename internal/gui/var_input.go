package gui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/vars"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const (
	varHoverOpenDelay  = 180 * time.Millisecond
	varHoverCloseDelay = 220 * time.Millisecond
)

type varStatus uint8

const (
	varStatusUnresolved varStatus = iota
	varStatusResolved
	varStatusDynamic
)

type varToken struct {
	Start int
	End   int
	Name  string
}

type varTokenLayout struct {
	token  varToken
	status varStatus
	rect   gfx.Rect
}

type varInfo struct {
	Name        string
	Status      varStatus
	RawValue    string
	Value       string
	Scope       string
	Description string
	HasEnv      bool
}

func parseVarTokens(s string, dst []varToken) []varToken {
	dst = dst[:0]
	for offset := 0; offset < len(s); {
		relStart := strings.Index(s[offset:], "{{")
		if relStart < 0 {
			break
		}
		start := offset + relStart
		relEnd := strings.Index(s[start+2:], "}}")
		if relEnd < 0 {
			break
		}
		end := start + 2 + relEnd + 2
		name := strings.TrimSpace(s[start+2 : end-2])
		if name != "" {
			dst = append(dst, varToken{Start: start, End: end, Name: name})
		}
		offset = end
	}
	return dst
}

func lookupKVEntry(list []model.KV, name string) (model.KV, bool) {
	for i := len(list) - 1; i >= 0; i-- {
		if !list[i].Disabled && list[i].Key == name {
			return list[i], true
		}
	}
	return model.KV{}, false
}

func (a *App) resolveVarInfo(t *Tab, name string) varInfo {
	var col model.Collection
	if t != nil && t.CollectionID != "" {
		col, _ = a.Svc.Collections.Get(t.CollectionID)
	}
	env, hasEnv := a.activeEnvironment(col)
	var allVars []model.KV
	if t != nil {
		allVars = a.VarsFor(t)
	} else {
		allVars = a.Vars()
	}

	if hasEnv {
		if kv, ok := lookupKVEntry(env.Variables, name); ok {
			return varInfo{
				Name:        name,
				Status:      varStatusResolved,
				RawValue:    kv.Value,
				Value:       vars.Expand(kv.Value, allVars),
				Scope:       fmt.Sprintf(a.S.Request.VarScopeEnv, env.Name),
				Description: kv.Description,
				HasEnv:      true,
			}
		}
	}
	if col.ID != "" {
		if kv, ok := lookupKVEntry(col.Variables, name); ok {
			return varInfo{
				Name:        name,
				Status:      varStatusResolved,
				RawValue:    kv.Value,
				Value:       vars.Expand(kv.Value, allVars),
				Scope:       fmt.Sprintf(a.S.Request.VarScopeCollection, col.Name),
				Description: kv.Description,
				HasEnv:      hasEnv,
			}
		}
	}
	if kv, ok := lookupKVEntry(a.globalVariables(), name); ok {
		return varInfo{
			Name:        name,
			Status:      varStatusResolved,
			RawValue:    kv.Value,
			Value:       vars.Expand(kv.Value, allVars),
			Scope:       a.S.Request.VarScopeGlobal,
			Description: kv.Description,
			HasEnv:      hasEnv,
		}
	}
	if vars.IsDynamic(name) {
		val, _ := vars.LookupDynamic(name)
		return varInfo{
			Name:   name,
			Status: varStatusDynamic,
			Value:  val,
			Scope:  a.S.Request.VarScopeDynamic,
			HasEnv: hasEnv,
		}
	}
	return varInfo{
		Name:   name,
		Status: varStatusUnresolved,
		Scope:  a.S.Request.VarScopeUnresolved,
		HasEnv: hasEnv,
	}
}

func (a *App) varTokenStatus(t *Tab, name string) varStatus {
	var allVars []model.KV
	if t != nil {
		allVars = a.VarsFor(t)
	} else {
		allVars = a.Vars()
	}
	if _, ok := vars.Lookup(allVars, name); ok {
		return varStatusResolved
	}
	if vars.IsDynamic(name) {
		return varStatusDynamic
	}
	return varStatusUnresolved
}

func varStatusColors(theme *ui.Theme, status varStatus) (fg, bg, border ui.Color) {
	switch status {
	case varStatusResolved:
		return theme.Primary, theme.Primary.WithAlpha(0.13), theme.Primary.WithAlpha(0.36)
	case varStatusDynamic:
		return theme.Success, theme.Success.WithAlpha(0.13), theme.Success.WithAlpha(0.36)
	default:
		return theme.Danger, theme.Danger.WithAlpha(0.13), theme.Danger.WithAlpha(0.42)
	}
}

type varFieldStyle struct {
	mono             bool
	placeholderColor ui.Color
	height           float32
	padX             float32
	radius           float32
	borderWidth      float32
	borderColor      ui.Color
	bgColor          ui.Color
	minWidth         float32
	grow             float32
	basis            float32
	hasBasis         bool
	fillWidth        bool
}

type varFieldState struct {
	tokenPress   gfx.Point
	tokenPressed bool
	native       app.TextInput
	input        ui.Handlers
	blink        base.CaretBlink
	id           gfx.ID
	synced       string
	committed    string
	changed      bool
	submitted    bool

	completionRange     text.Range
	completionQuery     string
	completions         []varCompletion
	completionIndex     int
	completionScroll    *ui.ScrollState
	completionDismissed bool
	expand              bool
	expandField         ui.Field

	// Paint configuration updated each frame before Draw runs.
	label         string
	placeholder   string
	style         varFieldStyle
	textBounds    gfx.Rect
	fieldRect     gfx.Rect
	viewLeft      float32
	viewWidth     float32
	scrollX       float32
	maxScroll     float32
	scrollCaret   int
	scrollCaretOn bool
	textStyleSize float32
	canvas        *gfx.Canvas
	paint         func(*ui.DrawContext)
	paintCard     func(*ui.DrawContext)

	// Token parsing & layout cache.
	parsedText string
	parsed     []varToken
	tokens     []varTokenLayout
	statuses   []varStatus

	// Hover card state.
	placement         varFieldPlacement
	hoveredIndex      int
	cardOpen          bool
	pendingOpen       bool
	pendingClose      bool
	hoverSince        time.Duration
	openToken         varTokenLayout
	cardRect          gfx.Rect
	dynamicCacheName  string
	dynamicCacheValue string
}

func (s *varFieldState) ensureEditor(initial string) *text.Editor {
	if s.native.Editor == nil {
		s.native = app.TextInput{Editor: text.NewEditor(initial), HideNativeOverlays: true}
		s.synced = initial
		s.committed = s.native.Editor.CommittedString()
		s.hoveredIndex = -1
		s.placement = varFieldPlacement{field: s}
		s.input = ui.Handlers{Role: gfx.RoleTextField, Text: s.textInput, Pointer: s.pointer, Key: s.completionKey, Scroll: s.scroll}
		s.paint = s.draw
		s.paintCard = s.drawCard
	}
	return s.native.Editor
}

func (s *varFieldState) Text() string {
	return s.ensureEditor("").CommittedString()
}

func (s *varFieldState) SetText(value string) {
	ed := s.ensureEditor(value)
	ed.SetSelection(text.Range{Start: 0, End: ed.RuneCount()})
	ed.Insert(value)
	s.synced = ed.String()
	s.committed = ed.CommittedString()
}

func (s *varFieldState) Changed() bool   { return s.changed }
func (s *varFieldState) Submitted() bool { return s.submitted }

func (s *varFieldState) textInput(ctx app.TextInputContext) *app.TextInput {
	s.native.Alignment = ctx.Alignment
	s.native.NavigationKeys = len(s.completions) > 0
	if s.textBounds.Width > 0 && s.textBounds.Height > 0 {
		s.native.Bounds = s.textBounds
	} else {
		s.native.Bounds = ctx.Bounds
	}
	return &s.native
}

func (s *varFieldState) pointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button == gfx.PointerButtonPrimary && event.ClickCount >= 2 && s.maxScroll > 0 {
			s.expandField.SetText(s.ensureEditor("").String())
			s.expand = true
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		s.tokenPress = gfx.Point{X: event.X, Y: event.Y}
		s.tokenPressed = event.Button == gfx.PointerButtonPrimary && event.ClickCount <= 1 && s.tokenAt(s.tokenPress) >= 0
	case gfx.PointerUp:
		pressed := s.tokenPressed
		s.tokenPressed = false
		point := gfx.Point{X: event.X, Y: event.Y}
		if pressed && point.X >= s.tokenPress.X-Space1 && point.X <= s.tokenPress.X+Space1 && point.Y >= s.tokenPress.Y-Space1 && point.Y <= s.tokenPress.Y+Space1 {
			if idx := s.tokenAt(point); idx >= 0 {
				s.openToken, s.cardOpen = s.tokens[idx], true
				s.pendingOpen, s.pendingClose = false, false
				return gfx.EventResult{Repaint: true}
			}
		}
	case gfx.PointerMove:
		if event.Captured && s.scrollToward(event.X) {
			if offset, ok := s.placement.OffsetAt(gfx.Point{X: event.X, Y: event.Y}); ok && s.native.Editor != nil {
				s.native.Editor.MoveTo(s.native.Editor.RuneIndex(offset), true)
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		idx := s.tokenAt(gfx.Point{X: event.X, Y: event.Y})
		if idx != s.hoveredIndex {
			s.hoveredIndex = idx
			return gfx.EventResult{Repaint: true}
		}
	case gfx.PointerExit:
		if s.hoveredIndex != -1 {
			s.hoveredIndex = -1
			return gfx.EventResult{Repaint: true}
		}
	}
	return gfx.EventResult{}
}

func (s *varFieldState) tokenAt(p gfx.Point) int {
	for i := range s.tokens {
		if rectContains(s.tokens[i].rect, p) {
			return i
		}
	}
	return -1
}

type varFieldPlacement struct {
	field *varFieldState
}

func (p varFieldPlacement) OffsetAt(point gfx.Point) (int, bool) {
	field := p.field
	if field == nil || field.native.Editor == nil || field.textBounds.Width <= 0 {
		return 0, false
	}
	value := field.native.Editor.String()
	canvas := field.canvas
	if canvas == nil {
		return 0, false
	}
	style := gfx.TextStyle{Size: field.textStyleSize, Mono: field.style.mono}
	local := point.X - field.viewLeft + field.scrollX
	if local < 0 {
		local = 0
	}
	return canvas.TextOffsetAtStyle(value, style, local), true
}

func (s *varFieldState) scroll(event gfx.ScrollEvent) gfx.EventResult {
	delta := event.StepX(48)
	if delta == 0 && event.Modifiers&gfx.ModifierShift != 0 {
		delta = event.StepY(48)
	}
	if delta == 0 || s.maxScroll <= 0 {
		return gfx.EventResult{}
	}
	before := s.scrollX
	s.scrollX += delta
	s.clampScroll()
	if s.scrollX == before {
		return gfx.EventResult{Handled: true}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (s *varFieldState) clampScroll() {
	if s.scrollX < 0 {
		s.scrollX = 0
	}
	if s.scrollX > s.maxScroll {
		s.scrollX = s.maxScroll
	}
}

// scrollToward moves a long value when a drag sits on either edge, so the
// hidden characters can be selected.
func (s *varFieldState) scrollToward(x float32) bool {
	if s.maxScroll <= 0 || s.viewWidth <= 0 {
		return false
	}
	const edge = float32(18)
	before := s.scrollX
	switch {
	case x >= s.viewLeft+s.viewWidth-edge:
		s.scrollX += 24
	case x <= s.viewLeft+edge:
		s.scrollX -= 24
	}
	s.clampScroll()
	return s.scrollX != before
}

func (s *varFieldState) layoutScroll(canvas *gfx.Canvas, value string, style gfx.TextStyle, caret int, focused bool) {
	if s.viewWidth <= 0 || canvas == nil {
		s.scrollX, s.maxScroll = 0, 0
		return
	}
	width := float32(0)
	if value != "" {
		width = canvas.TextWidthStyle(value, style)
	}
	s.maxScroll = max(0, width-s.viewWidth)
	// Follow the caret only when it moves. A wheel gesture must keep its
	// offset instead of being pulled back to a caret that did not move.
	if focused && value != "" && (!s.scrollCaretOn || caret != s.scrollCaret) {
		s.scrollCaretOn, s.scrollCaret = true, caret
		caretX := canvas.TextCaretStyle(value, style, caret)
		const pad = float32(12)
		if caretX < s.scrollX+pad {
			s.scrollX = caretX - pad
		} else if caretX > s.scrollX+s.viewWidth-pad {
			s.scrollX = caretX - s.viewWidth + pad
		}
	}
	if !focused {
		s.scrollCaretOn = false
	}
	s.clampScroll()
}

func (p varFieldPlacement) CaretBounds() (gfx.Rect, bool) {
	return gfx.Rect{}, false
}

func rectContains(r gfx.Rect, p gfx.Point) bool {
	return r.Width > 0 && r.Height > 0 && p.X >= r.X && p.Y >= r.Y && p.X < r.X+r.Width && p.Y < r.Y+r.Height
}

func (a *App) varTextField(c ui.C, t *Tab, s *varFieldState, source *string, label, placeholder string, st varFieldStyle) *varFieldState {
	ed := s.ensureEditor(*source)
	if *source != s.synced && *source != ed.CommittedString() {
		ed.SetSelection(text.Range{Start: 0, End: ed.RuneCount()})
		ed.Insert(*source)
		s.synced = *source
		s.committed = ed.CommittedString()
	}
	value := ed.CommittedString()
	s.changed = value != s.committed
	if s.changed {
		*source = value
		s.synced = value
		s.committed = value
	}

	display := ed.String()
	if display != s.parsedText {
		s.parsed = parseVarTokens(display, s.parsed)
		s.parsedText = display
	}
	s.statuses = s.statuses[:0]
	for _, tok := range s.parsed {
		s.statuses = append(s.statuses, a.varTokenStatus(t, tok.Name))
	}

	s.label = label
	s.placeholder = placeholder
	s.style = st
	s.placement.field = s

	box := ui.Control(c, label, &s.input)
	id := box.N().ID
	s.id = id
	theme := c.Theme()
	s.canvas = c.Canvas()
	s.textStyleSize = theme.Metrics.FontSizeM
	hitOpts := gfx.HitOptions{
		Role:               gfx.RoleTextField,
		Cursor:             gfx.PointerCursorText,
		Value:              display,
		TextBounds:         s.textBounds,
		TextSize:           theme.Metrics.FontSizeM,
		TextColor:          gfx.Color{},
		HideNativeOverlays: true,
		Placement:          s.placement,
	}
	box.HitWith(id, label, hitOpts)
	if st.fillWidth {
		box.FillWidth()
	}
	if st.hasBasis {
		box.Basis(st.basis)
	}
	if st.grow > 0 {
		box.Grow(st.grow)
	}
	if st.minWidth > 0 {
		box.MinWidth(st.minWidth)
	}
	if st.height > 0 {
		box.Height(st.height)
	}
	box.Draw(s.paint)

	// Report submission for this paint only (matching ui.TextField.Submitted).
	s.submitted = c.Canvas().ClickedByKey(id)

	// Settle hover card timing and declare popup if open.
	if a.declareVarCompletion(c, t, s) {
		s.cardOpen, s.pendingOpen, s.pendingClose = false, false, false
	} else {
		a.settleVarHover(c, t, s)
	}
	if s.expand {
		ui.ModalWith(c, &s.expand, label, ui.ModalSpec{Width: Space6 * 24, Height: Space6 * 14}, func() {
			ui.TextArea(c, &s.expandField, label, "").FillWidth().Grow(1)
		}, func() {
			if ui.Button(c, a.S.Common.Cancel).Outline().Clicked() {
				s.expand = false
			}
			if ui.Button(c, a.S.Common.OK).Clicked() {
				s.SetText(s.expandField.Text())
				*source = s.Text()
				s.expand = false
			}
		})
	}
	return s
}

func (s *varFieldState) draw(d *ui.DrawContext) {
	s.fieldRect = d.Rect
	theme := d.Theme
	focused := d.State.Focused || (!s.id.IsZero() && d.Canvas.Focused() == s.id)
	st := s.style

	// Paint field background and border.
	bg := st.bgColor
	borderColor := st.borderColor
	borderWidth := st.borderWidth
	if focused && borderWidth > 0 {
		borderColor = theme.Primary
	}
	if borderWidth > 0 && borderColor.Alpha > 0 && bg.Alpha == 0 {
		d.Canvas.RoundedOutline(d.Rect.Inset(gfx.All(1)), st.radius, borderWidth, borderColor)
	} else if borderWidth > 0 && borderColor.Alpha > 0 {
		d.Canvas.RoundedBorder(d.Rect, st.radius, borderWidth, borderColor, bg)
	} else if bg.Alpha > 0 {
		d.Canvas.Rounded(d.Rect, st.radius, bg)
	}

	padX := st.padX
	if padX <= 0 {
		padX = theme.Metrics.TextInsetX()
	}
	content := gfx.Rect{
		X:      d.Rect.X + padX,
		Y:      d.Rect.Y,
		Width:  max(0, d.Rect.Width-2*padX),
		Height: d.Rect.Height,
	}

	ed := s.native.Editor
	display := ed.String()
	selection := ed.Selection()
	caretByte := ed.ByteOffset(ed.Caret())
	selStart := ed.ByteOffset(selection.Start)
	selEnd := ed.ByteOffset(selection.End)
	if selStart > selEnd {
		selStart, selEnd = selEnd, selStart
	}
	var compStart, compEnd int
	if marked, ok := ed.Composition(); ok {
		compStart = ed.ByteOffset(marked.Start)
		compEnd = ed.ByteOffset(marked.End)
	}

	fontSize := theme.Metrics.FontSizeM
	s.textStyleSize = fontSize
	s.canvas = d.Canvas
	lineHeight := max(0, min(fontSize+6, content.Height))
	lineTop := content.Y + (content.Height-lineHeight)/2
	s.viewLeft, s.viewWidth = content.X, content.Width
	s.textBounds = gfx.Rect{X: content.X, Y: lineTop, Width: content.Width, Height: lineHeight}
	textStyle := gfx.TextStyle{Size: fontSize, Color: theme.Foreground, Mono: st.mono}
	s.layoutScroll(d.Canvas, display, textStyle, caretByte, focused)
	shifted := content
	shifted.X -= s.scrollX
	shifted.Width += s.scrollX

	bandHeight := max(0, min(fontSize+10, content.Height-8))
	if bandHeight <= 0 {
		bandHeight = lineHeight
	}
	bandTop := content.Y + (content.Height-bandHeight)/2

	// Compute token rects for text-color highlighting and hover hit-testing.
	s.tokens = s.tokens[:0]
	if len(s.parsed) > 0 && content.Width > 0 && content.Height > 0 {
		origin := d.Canvas.LabelOrigin(display, shifted, textStyle, gfx.AlignStart)
		var spans [4]gfx.TextSpan
		for i, tok := range s.parsed {
			if tok.End > len(display) {
				continue
			}
			status := varStatusUnresolved
			if i < len(s.statuses) {
				status = s.statuses[i]
			}
			got := d.Canvas.TextSelectionStyle(spans[:0], display, textStyle, tok.Start, tok.End)
			if len(got) == 0 {
				continue
			}
			x := origin + got[0].X
			w := got[0].Width
			for _, sp := range got[1:] {
				endX := origin + sp.X + sp.Width
				if endX > x+w {
					w = endX - x
				}
			}
			// Clamp to content rect.
			visX := max(x, content.X)
			visEnd := min(x+w, content.X+content.Width)
			if visEnd <= visX {
				continue
			}
			tokenRect := gfx.Rect{
				X:      visX,
				Y:      bandTop,
				Width:  visEnd - visX,
				Height: bandHeight,
			}
			s.tokens = append(s.tokens, varTokenLayout{token: tok, status: status, rect: tokenRect})
		}
	}

	// Paint the native-parity text, selection, composition, and blinking caret.
	snap := components.InputSnapshot{
		Label:            s.label,
		Value:            display,
		Placeholder:      s.placeholder,
		Focused:          focused,
		HideEditorText:   true,
		ShowCaret:        focused && selStart == selEnd,
		Caret:            caretByte,
		SelectionStart:   selStart,
		SelectionEnd:     selEnd,
		CompositionStart: compStart,
		CompositionEnd:   compEnd,
		Blink:            &s.blink,
	}
	snap.Text.Mono = st.mono
	inputTheme := *theme
	if st.placeholderColor.Alpha > 0 {
		inputTheme.MutedForeground = st.placeholderColor
	}
	d.Canvas.Clip(content)
	if len(s.tokens) > 0 {
		for _, item := range s.tokens {
			d.Canvas.Rounded(item.rect, gfx.RadiusFull, theme.Primary.WithAlpha(0.13))
		}
	}
	components.PaintInputContent(d.Canvas, inputTheme, d.Rect, shifted, snap)
	d.Canvas.Unclip()

	// Repaint variable token text in its semantic accent color when not overlapped
	// by an active selection or caret, keeping editing and selection crisp.
	if len(s.tokens) > 0 && content.Width > 0 && content.Height > 0 {
		lineRect := gfx.Rect{X: shifted.X, Y: lineTop, Width: shifted.Width, Height: lineHeight}
		d.Canvas.Clip(content)
		for i, item := range s.tokens {
			tok := item.token
			if focused {
				// Skip colored text overlay on tokens touching the caret or active selection
				// so the native caret and selection highlight remain 100% unobstructed.
				if selEnd > selStart && selStart < tok.End && selEnd > tok.Start {
					continue
				}
				if caretByte >= tok.Start && caretByte <= tok.End {
					continue
				}
			}
			fg, _, _ := varStatusColors(theme, item.status)
			d.Canvas.Clip(item.rect)
			coloredStyle := textStyle
			coloredStyle.Color = fg
			d.Canvas.LabelAligned(display, lineRect, coloredStyle, gfx.AlignStart)
			if i == s.hoveredIndex || (s.cardOpen && s.openToken.token.Start == tok.Start && s.openToken.token.End == tok.End) {
				d.Canvas.Fill(gfx.Rect{X: item.rect.X, Y: lineTop + lineHeight - 1, Width: item.rect.Width, Height: 1}, fg.WithAlpha(0.75))
			}
			d.Canvas.Unclip()
		}
		d.Canvas.Unclip()
	}
}

type varCompletion struct {
	name, detail, badge string
	color               ui.Color
}

func (s *varFieldState) completionKey(event gfx.KeyEvent) gfx.EventResult {
	if len(s.completions) == 0 || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyEscape:
		s.completionDismissed = true
		s.completions = nil
	case gfx.KeyEnter, gfx.KeyTab:
		s.insertCompletion(s.completions[s.completionIndex].name)
	case gfx.KeyUp, gfx.KeyDown:
		step := 1
		if event.Key == gfx.KeyUp {
			step = -1
		}
		s.completionIndex = min(max(s.completionIndex+step, 0), len(s.completions)-1)
		if scroll := s.completionScroll; scroll != nil {
			rowHeight := scroll.Content / float32(len(s.completions))
			top := float32(s.completionIndex) * rowHeight
			scroll.Offset = min(top, max(scroll.Offset, top+rowHeight-scroll.Viewport))
		}
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (s *varFieldState) insertCompletion(name string) {
	s.native.Editor.SetSelection(s.completionRange)
	s.native.Editor.Insert("{{" + name + "}}")
	s.completions = nil
	s.completionDismissed = true
}

func (a *App) declareVarCompletion(c ui.C, t *Tab, s *varFieldState) bool {
	ed := s.native.Editor
	wasOpen := len(s.completions) > 0
	s.completions = nil
	if c.Canvas().Focused() != s.id || ed.Selection().Start != ed.Selection().End {
		return false
	}
	if _, composing := ed.Composition(); composing {
		return false
	}
	if s.changed {
		s.completionDismissed = false
	}
	if s.completionDismissed || !wasOpen && !s.changed {
		return false
	}
	value := ed.String()
	caret := ed.ByteOffset(ed.Caret())
	start := strings.LastIndex(value[:caret], "{{")
	if start < 0 {
		return false
	}
	query := value[start+2 : caret]
	if strings.ContainsAny(query, "{}\r\n") {
		return false
	}
	end := caret
	if close := strings.Index(value[caret:], "}}"); close >= 0 && !strings.ContainsAny(value[caret:caret+close], "{}\r\n/?:&=\"'") {
		end = caret + close + 2
	}
	rangeToReplace := text.Range{Start: utf8.RuneCountInString(value[:start]), End: utf8.RuneCountInString(value[:end])}
	if !wasOpen || query != s.completionQuery || rangeToReplace != s.completionRange {
		s.completionIndex = 0
		if s.completionScroll != nil {
			s.completionScroll.Offset = 0
		}
	}
	s.completionQuery, s.completionRange = query, rangeToReplace
	theme := c.Theme()
	seen := make(map[string]bool)
	prefix := strings.ToLower(strings.TrimSpace(query))
	add := func(rows []model.KV, badge string, color ui.Color) {
		for i := len(rows) - 1; i >= 0; i-- {
			row := rows[i]
			if row.Disabled || strings.TrimSpace(row.Key) == "" || strings.ContainsAny(row.Key, "{}\r\n") || seen[row.Key] || !strings.HasPrefix(strings.ToLower(row.Key), prefix) {
				continue
			}
			seen[row.Key] = true
			s.completions = append(s.completions, varCompletion{row.Key, row.Value, badge, color})
		}
	}
	if t == nil {
		t = a.Active()
	}
	col, _ := a.Svc.Collections.Get(t.CollectionID)
	env, _ := a.activeEnvironment(col)
	add(env.Variables, "E", theme.Success)
	add(col.Variables, "C", theme.Primary)
	add(a.globalVariables(), "G", a.palette.Warning)
	add(a.builtinVariableDescriptions(), "$", a.palette.CodeLiteral)
	if len(s.completions) == 0 {
		return false
	}
	s.completionIndex = min(s.completionIndex, len(s.completions)-1)
	rowHeight := theme.Metrics.ControlHeight
	anchor := s.fieldRect
	if s.canvas != nil {
		anchor.X = max(s.textBounds.X, min(s.textBounds.X+s.textBounds.Width, s.textBounds.X+s.canvas.TextCaretStyle(value, gfx.TextStyle{Size: s.textStyleSize}, start)))
		anchor.Width = 0
	}
	c.GetF().Popup().Below(anchor, Space1, ui.Start).Within(c.Bounds().Inset(gfx.All(Space2))).
		Width(min(Space6*17, c.Bounds().Width-2*Space2)).Pad(Space1).Background(theme.Popover).
		Border(1, theme.Border).Radius(theme.Metrics.RadiusSurface).Children(func() {
		scroll := ui.Scroll(c.Part("var-completion-scroll")).FillWidth().Height(float32(min(8, len(s.completions))) * rowHeight).AlwaysScrollbars()
		s.completionScroll = scroll.ScrollState()
		scroll.Children(func() {
			for i, candidate := range s.completions {
				id := ui.ID(c.Key(candidate.name))
				key := c.KeyInt(i)
				row := ui.Row(key).FillWidth().Height(rowHeight).PadX(Space2).Gap(Space2).Items(ui.Center).
					HitWith(id, candidate.name, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true}).
					Hover(ui.Look{}.Background(theme.Hover))
				if i == s.completionIndex {
					row.Background(theme.Accent)
				}
				row.Children(func() {
					a.varBadge(key, candidate.badge, candidate.color)
					ui.Text(key, candidate.name).Mono().Width(Space6 * 6).Ellipsis()
					ui.Text(key, candidate.detail).Grow(1).MinWidth(0).Muted().Ellipsis()
				})
				if row.Clicked() {
					c.After(func() { s.insertCompletion(candidate.name) })
				}
			}
		})
	})
	return true
}

func (a *App) settleVarHover(c ui.C, t *Tab, s *varFieldState) {
	canvas := c.Canvas()
	page := c.GetPage()
	pointerIn, pointer := page.GetPointerIn(), page.GetPointer()
	cardID := ui.ID(c.Part("var-hover-card"))

	// If the currently open token no longer exists in the text, close the card.
	if s.cardOpen {
		found := false
		for _, tok := range s.parsed {
			if tok.Name == s.openToken.token.Name {
				found = true
				break
			}
		}
		if !found {
			s.cardOpen = false
			s.pendingOpen = false
			s.pendingClose = false
			s.cardRect = gfx.Rect{}
		}
	}

	var hovered *varTokenLayout
	if pointerIn && (canvas.Hovered() == s.id || (s.hoveredIndex >= 0 && rectContains(s.fieldRect, pointer))) {
		if idx := s.tokenAt(pointer); idx >= 0 {
			hovered = &s.tokens[idx]
			s.hoveredIndex = idx
		} else {
			s.hoveredIndex = -1
		}
	} else {
		s.hoveredIndex = -1
	}

	onCard := s.cardOpen && pointerIn && (canvas.Hovered() == cardID || rectContains(s.cardRect, pointer))
	now := canvas.Now()

	if hovered != nil {
		s.pendingClose = false
		if s.cardOpen {
			if s.openToken.token.Name != hovered.token.Name {
				s.dynamicCacheName = ""
			}
			s.openToken = *hovered
			s.pendingOpen = false
		} else {
			if !s.pendingOpen || s.openToken.token.Name != hovered.token.Name {
				s.pendingOpen = true
				s.hoverSince = now
				s.openToken = *hovered
				s.dynamicCacheName = ""
			}
			if wait := varHoverOpenDelay - (now - s.hoverSince); wait > 0 {
				canvas.RequestFrameIn(wait)
			} else {
				s.pendingOpen = false
				s.cardOpen = true
			}
		}
	} else if onCard {
		s.pendingClose = false
		s.pendingOpen = false
	} else {
		s.pendingOpen = false
		if s.cardOpen {
			if !s.pendingClose {
				s.pendingClose = true
				s.hoverSince = now
			}
			if wait := varHoverCloseDelay - (now - s.hoverSince); wait > 0 {
				canvas.RequestFrameIn(wait)
			} else {
				s.pendingClose = false
				s.cardOpen = false
				s.cardRect = gfx.Rect{}
				s.dynamicCacheName = ""
			}
		} else {
			s.pendingClose = false
		}
	}

	if !s.cardOpen {
		return
	}
	a.declareVarHoverCard(c, t, s, cardID)
}

func (s *varFieldState) drawCard(d *ui.DrawContext) {
	s.cardRect = d.Rect
	if d.Rect.Width <= 0 || d.Rect.Height <= 0 {
		return
	}
	pad := float32(8)
	viewport := gfx.Rect{
		X: d.Rect.X - pad, Y: d.Rect.Y - pad,
		Width: d.Rect.Width + 2*pad, Height: d.Rect.Height + 2*pad,
	}
	components.BeginHoverCard(d.Canvas, *d.Theme, viewport, gfx.Rect{X: viewport.X, Y: viewport.Y}, components.HoverCardOptions{
		ContentSize: gfx.Size{Width: d.Rect.Width, Height: d.Rect.Height},
	}).Paint("", "")
}

func (a *App) declareVarHoverCard(c ui.C, t *Tab, s *varFieldState, cardID gfx.ID) {
	info := a.resolveVarInfo(t, s.openToken.token.Name)
	if info.Status == varStatusDynamic {
		if s.dynamicCacheName == info.Name && s.dynamicCacheValue != "" {
			info.Value = s.dynamicCacheValue
		} else {
			s.dynamicCacheName = info.Name
			s.dynamicCacheValue = info.Value
		}
	}

	theme := c.Theme()
	labels := &a.S.Request
	fg, badgeBg, _ := varStatusColors(theme, info.Status)

	popup := c.GetF().Popup().
		Below(s.openToken.rect, Space1, ui.Start).
		Width(Space6 * 12).
		Pad(Space3).
		Gap(Space2).
		Within(c.Bounds().Inset(gfx.All(Space2)))
	popup.HitWith(cardID, "{{"+info.Name+"}}", gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	popup.Draw(s.paintCard)
	popup.Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ui.Text(c, "{{"+info.Name+"}}").Mono().Bold().Color(fg).Grow(1).Ellipsis()
			ui.Text(c, info.Scope).FontSize(theme.Metrics.FontSizeS).Color(fg).Background(badgeBg).
				PadX(Space2).PadY(Space1 / 2).Radius(theme.Metrics.RadiusControl).Shrink(0)
		})
		ui.Divider(c)
		if info.Status == varStatusUnresolved {
			hint := labels.VarUnresolvedHint
			if !info.HasEnv {
				hint = labels.VarUnresolvedNoEnv
			}
			ui.Wrap(c, hint).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger).FillWidth()
			return
		}
		ui.Column(c).FillWidth().Gap(Space1).Children(func() {
			ui.Text(c, labels.VarValue).FontSize(theme.Metrics.FontSizeS).Muted()
			if info.Value == "" {
				ui.Text(c, labels.VarEmptyValue).FontSize(theme.Metrics.FontSizeS).Muted()
			} else {
				ui.Wrap(c, info.Value).Mono().FontSize(theme.Metrics.FontSizeS).Color(theme.PopoverForeground).FillWidth()
			}
		})
		if info.RawValue != "" && info.RawValue != info.Value {
			ui.Column(c).FillWidth().Gap(Space1).Children(func() {
				ui.Text(c, labels.VarRawValue).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Wrap(c, info.RawValue).Mono().FontSize(theme.Metrics.FontSizeS).Muted().FillWidth()
			})
		}
		if info.Description != "" {
			ui.Column(c).FillWidth().Gap(Space1).Children(func() {
				ui.Text(c, labels.Description).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Wrap(c, info.Description).FontSize(theme.Metrics.FontSizeS).Muted().FillWidth()
			})
		}
	})
}
