package gui

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type EditorEnhanceState struct {
	FindOpen      bool
	FindQuery     string
	ReplaceText   string
	CaseSensitive bool
	WholeWord     bool
	ReplaceOpen   bool
	FindIndex     int
	WrapOff       bool
	reveal        [2]int
	revealSet     bool
	findSync      *ui.EffectState[struct{}, string]
	navSeq        int
	findField     ui.Field
	findEd        *text.Editor
	replaceField  ui.Field
	replaceEd     *text.Editor
}

// editorMatchBytes locates every match as byte offsets into src.
func editorMatchBytes(src, query string, caseSensitive, wholeWord bool) [][2]int {
	if query == "" {
		return nil
	}
	pattern := regexp.QuoteMeta(query)
	if !caseSensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}
	var out [][2]int
	for _, m := range re.FindAllStringIndex(src, -1) {
		if wholeWord {
			before, _ := utf8.DecodeLastRuneInString(src[:m[0]])
			after, _ := utf8.DecodeRuneInString(src[m[1]:])
			if isWordRune(before) || isWordRune(after) {
				continue
			}
		}
		out = append(out, [2]int{m[0], m[1]})
	}
	return out
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// EditorMatches locates every match as rune offsets, for editor selections.
func EditorMatches(src, query string, caseSensitive, wholeWord bool) [][2]int {
	byteMatches := editorMatchBytes(src, query, caseSensitive, wholeWord)
	out := make([][2]int, len(byteMatches))
	for i, m := range byteMatches {
		out[i] = [2]int{utf8.RuneCountInString(src[:m[0]]), utf8.RuneCountInString(src[:m[1]])}
	}
	return out
}

// CountEditorMatches counts occurrences of query in src.
func CountEditorMatches(src, query string, caseSensitive bool) int {
	return len(editorMatchBytes(src, query, caseSensitive, false))
}

// ReplaceEditorMatches replaces either the first match (all=false) or all matches (all=true).
func ReplaceEditorMatches(src, query, replacement string, caseSensitive, all bool) (string, int) {
	return replaceEditorMatches(src, query, replacement, caseSensitive, false, all)
}

func replaceEditorMatches(src, query, replacement string, caseSensitive, wholeWord, all bool) (string, int) {
	matches := editorMatchBytes(src, query, caseSensitive, wholeWord)
	if len(matches) == 0 {
		return src, 0
	}
	if !all {
		matches = matches[:1]
	}
	var out strings.Builder
	pos := 0
	for _, m := range matches {
		out.WriteString(src[pos:m[0]])
		out.WriteString(replacement)
		pos = m[1]
	}
	out.WriteString(src[pos:])
	return out.String(), len(matches)
}

func (a *App) editorEnhanceButtons(c ui.C, state *EditorEnhanceState) {
	l := a.S.P3
	if ui.Shortcut(c, ui.Primary, "f") {
		state.FindOpen = true
	}
	if ui.Button(c, l.EditorFind).Icon(icons.Search).IconOnly().Ghost().Height(c.Theme().Metrics.ControlHeight - 4).Tooltip(l.EditorFind).Clicked() {
		state.FindOpen = !state.FindOpen
	}
	wrapLabel := l.EditorWrap
	wrapBg := ui.Color{}
	if !state.WrapOff {
		wrapBg = c.Theme().Accent
	}
	if ui.Button(c, wrapLabel).Icon(icons.WrapText).IconOnly().Ghost().Height(c.Theme().Metrics.ControlHeight - 4).Tooltip(wrapLabel).
		Background(wrapBg).Clicked() {
		state.WrapOff = !state.WrapOff
	}
}

func (a *App) codeFoldButton(c ui.C, state *jsonCodeState, moveCaret func()) {
	label, icon := a.S.P3.EditorFoldAll, icons.ChevronDown
	if state.hasCollapsed() {
		label, icon = a.S.P3.EditorUnfoldAll, icons.ChevronUp
	}
	if ui.Button(c, label).Icon(icon).IconOnly().Ghost().Height(c.Theme().Metrics.ControlHeight - Space1).
		Tooltip(label).Disabled(!state.hasRegions()).Clicked() {
		c.After(func() {
			state.toggleAll()
			moveCaret()
		})
	}
}

// editorEnhanceFindPanel floats over the editor's top-right corner, the way
// EasyPostman's find bar does. nav enables match jumping (code editors only).
func (a *App) editorEnhanceFindPanel(c ui.C, state *EditorEnhanceState, source *string, onChange func(), nav bool) {
	theme, l := c.Theme(), a.S.P3
	if !state.FindOpen {
		return
	}
	if ui.Shortcut(c, 0, "escape") {
		state.FindOpen = false
		return
	}
	// Typing commits into the field's own editor; the bound string of a plain
	// TextField only syncs after the paint pass, so the count would lag a frame
	// behind with no further paint scheduled. Owning the editor lets the panel
	// read the committed query during declare, and the effect keyed on it
	// guarantees the follow-up paint that shows the new count and marks.
	if state.findEd == nil {
		state.findEd = text.NewEditor(state.FindQuery)
		state.findField.Bind(state.findEd)
		state.replaceEd = text.NewEditor(state.ReplaceText)
		state.replaceField.Bind(state.replaceEd)
	}
	queryChanged := state.FindQuery != state.findEd.CommittedString()
	state.FindQuery = state.findEd.CommittedString()
	state.ReplaceText = state.replaceEd.CommittedString()
	if state.findSync == nil {
		state.findSync = ui.NewEffectKeyed(func(context.Context, string) (struct{}, error) { return struct{}{}, nil })
	}
	ui.Effect(c, state.findSync, state.FindQuery+"|"+strconv.Itoa(state.navSeq))
	matches := EditorMatches(*source, state.FindQuery, state.CaseSensitive, state.WholeWord)
	state.FindIndex = max(0, min(state.FindIndex, len(matches)-1))
	jump := func(delta int) {
		if len(matches) == 0 {
			return
		}
		state.FindIndex = (state.FindIndex + delta + len(matches)) % len(matches)
		state.reveal, state.revealSet = matches[state.FindIndex], true
	}
	if queryChanged {
		state.FindIndex = 0
		if nav {
			jump(0)
		}
	}
	repaint := func(event gfx.KeyEvent) gfx.EventResult {
		state.navSeq++
		if command, ok := components.FindBarCommandForKey(event, true); ok {
			switch command {
			case components.FindBarNext:
				if nav {
					jump(1)
					return gfx.EventResult{Handled: true, Repaint: true}
				}
			case components.FindBarPrevious:
				if nav {
					jump(-1)
					return gfx.EventResult{Handled: true, Repaint: true}
				}
			case components.FindBarCloseCommand:
				state.FindOpen = false
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
		return gfx.EventResult{}
	}
	ui.Column(c).Width(Space6*15).Absolute().Top(Space2).Right(Space2).
		Background(theme.Card).Border(1, theme.Border).Radius(theme.Metrics.RadiusSurface).
		Pad(Space2).Gap(Space2).Children(func() {
		ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
			expand := icons.ChevronRight
			if state.ReplaceOpen {
				expand = icons.ChevronDown
			}
			if ui.Button(c, l.EditorReplaceToggle).Icon(expand).IconOnly().Ghost().Height(c.Theme().Metrics.ControlHeight - 4).Tooltip(l.EditorReplaceToggle).Clicked() {
				state.ReplaceOpen = !state.ReplaceOpen
			}
			ui.TextFieldID(c, ui.ID(c.Part("find-query")), &state.findField, l.EditorFindHint, l.EditorFindHint).
				Icon(icons.Search).Grow(1).AutoFocus().OnKey(repaint)
			if state.FindQuery != "" {
				ui.Text(c, fmt.Sprintf(l.EditorMatchCount, min(state.FindIndex+1, len(matches)), len(matches))).
					FontSize(theme.Metrics.FontSizeS).Muted().Shrink(0)
			}
			a.editorFindToggle(c, "Cc", l.EditorCase, state.CaseSensitive, func() { state.CaseSensitive = !state.CaseSensitive })
			a.editorFindToggle(c, "W", l.EditorWord, state.WholeWord, func() { state.WholeWord = !state.WholeWord })
			if nav {
				if ui.Button(c, l.EditorPrevMatch).Icon(icons.ChevronUp).IconOnly().Ghost().Height(c.Theme().Metrics.ControlHeight - 4).Tooltip(l.EditorPrevMatch).Disabled(len(matches) == 0).Clicked() {
					jump(-1)
				}
				if ui.Button(c, l.EditorNextMatch).Icon(icons.ChevronDown).IconOnly().Ghost().Height(c.Theme().Metrics.ControlHeight - 4).Tooltip(l.EditorNextMatch).Disabled(len(matches) == 0).Clicked() {
					jump(1)
				}
			}
			if ui.Button(c, l.EditorCloseFind).Icon(icons.X).IconOnly().Ghost().Height(c.Theme().Metrics.ControlHeight - 4).Tooltip(l.EditorCloseFind).Clicked() {
				state.FindOpen = false
			}
		})
		if state.ReplaceOpen {
			ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
				ui.TextFieldID(c, ui.ID(c.Part("find-replace")), &state.replaceField, l.EditorReplace, l.EditorReplace).Grow(1).MinWidth(0).OnKey(repaint)
				if ui.Button(c, l.EditorReplaceOne).Small().Outline().Disabled(len(matches) == 0).Clicked() {
					c.After(func() {
						next, n := replaceEditorMatches(*source, state.FindQuery, state.ReplaceText, state.CaseSensitive, state.WholeWord, false)
						if n > 0 {
							*source = next
							onChange()
						}
					})
				}
				if ui.Button(c, l.EditorReplaceAll).Small().Outline().Disabled(len(matches) == 0).Clicked() {
					c.After(func() {
						next, n := replaceEditorMatches(*source, state.FindQuery, state.ReplaceText, state.CaseSensitive, state.WholeWord, true)
						if n > 0 {
							*source = next
							onChange()
						}
					})
				}
			})
		}
	})
}

func (a *App) editorFindToggle(c ui.C, label, tip string, active bool, flip func()) {
	theme := c.Theme()
	bg, fg := ui.Color{}, theme.MutedForeground
	if active {
		bg, fg = theme.Accent, theme.AccentForeground
	}
	button := ui.ButtonBase(c, tip).Size(Space6, theme.Metrics.ControlHeight-Space1).
		Radius(theme.Metrics.RadiusControl).Background(bg).
		Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).Focus(ui.Look{}.Ring(2, theme.Ring)).Transition().Children(func() {
		ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Color(fg).Bold()
	})
	if button.Clicked() {
		flip()
	}
}

// AttachDroppedFiles is a clean file-drop handler hook for Binary and Form-Data
// request bodies. It attaches local file paths and marks the tab dirty.
func (a *App) AttachDroppedFiles(t *Tab, paths []string) int {
	if t == nil || len(paths) == 0 {
		return 0
	}
	attached := 0
	switch t.Request.Body.Mode {
	case model.BodyBinary:
		if p := strings.TrimSpace(paths[0]); p != "" {
			t.Request.Body.FilePath = p
			t.Dirty = true
			attached = 1
		}
	case model.BodyFormData:
		for _, p := range paths {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			t.Request.Body.Form = append(t.Request.Body.Form, model.FormField{
				Key:   filepath.Base(p),
				Value: p,
				File:  true,
			})
			attached++
		}
		if attached > 0 {
			t.Dirty = true
		}
	}
	return attached
}

// requestFileDropBar renders a drop-zone / file-picker bar for file uploads.
func (a *App) requestFileDropBar(c ui.C, t *Tab) {
	theme, l := c.Theme(), a.S.P3
	ui.Row(c).FillWidth().Pad(Space2).Gap(Space2).Items(ui.Center).
		Background(theme.Muted).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Children(func() {
		ui.Icon(c, icons.Upload).Size(Space4, Space4).Color(theme.Primary)
		ui.Text(c, l.EditorDropHint).FontSize(theme.Metrics.FontSizeS).Muted().Grow(1)
		if ui.Button(c, l.EditorDropFiles).Icon(icons.FolderOpen).Small().Outline().Clicked() {
			c.After(func() {
				paths, err := app.OpenFiles(app.OpenFileOptions{Title: l.EditorDropFiles})
				if err == nil && len(paths) > 0 {
					if n := a.AttachDroppedFiles(t, paths); n > 0 {
						a.Toast(l.EditorFileAttached, filepath.Base(paths[0]), ui.ToastSuccess)
					}
				}
			})
		}
	})
}
