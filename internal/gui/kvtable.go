package gui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// kvTableState preserves field identities through structural edits.
type kvTableState struct {
	rows               []*kvRowState
	next               int
	bulk               bool
	bulkText           ui.Field
	bulkOriginal       []model.KV
	defaultOpen        bool
	defaults           []model.KV
	inherited          []model.KV
	foldDefaultHeaders bool
	headers            bool
	highlightVars      bool
	requestStyle       bool
	removedRow         gfx.Rect
	removeAnimation    int
	// Optional per-table search and zebra striping. Filtering only skips rows
	// while painting, so hidden rows keep their identity and edits.
	searchable               bool
	search                   string
	searchHint, clearTip     string
	noMatches                string
	caseTip, wordTip         string
	caseSensitive, wholeWord bool
	zebra                    bool
	onCommit                 func()
	// onGhostToggle lets a table make its read-only inherited/auto rows
	// sendable or not, keyed by their column (header name or param key).
	onGhostToggle            func(key string, enabled bool)
	focusCell, lastFocusCell int
}

// matchText is the shared substring/whole-word matcher of the table and
// history searches; it uses the editor's search semantics.
func matchText(hay, needle string, caseSensitive, wholeWord bool) bool {
	return needle == "" || len(editorMatchBytes(hay, needle, caseSensitive, wholeWord)) > 0
}

func (s *kvTableState) rowMatches(r model.KV) bool {
	return matchText(r.Key, s.search, s.caseSensitive, s.wholeWord) ||
		matchText(r.Value, s.search, s.caseSensitive, s.wholeWord) ||
		matchText(r.Description, s.search, s.caseSensitive, s.wholeWord)
}

type kvRowState struct {
	id                                        int
	bounds                                    gfx.Rect
	enabled                                   bool
	key, value, description                   ui.Field
	varKey, varValue                          varFieldState
	syncedKey, syncedValue, syncedDescription string
}

func (s *kvTableState) sync(rows []model.KV) bool {
	s.resize(len(rows))
	changed := false
	for i := range rows {
		r, state := &rows[i], s.rows[i]
		if s.highlightVars {
			for _, cell := range []struct {
				field          *varFieldState
				stored, synced *string
			}{
				{&state.varKey, &r.Key, &state.syncedKey},
				{&state.varValue, &r.Value, &state.syncedValue},
			} {
				if text := cell.field.Text(); text != *cell.synced {
					*cell.stored, *cell.synced, changed = text, text, true
				} else if *cell.stored != *cell.synced {
					cell.field.SetText(*cell.stored)
					*cell.synced = *cell.stored
				}
			}
			if text := state.description.Text(); text != state.syncedDescription {
				r.Description, state.syncedDescription, changed = text, text, true
			} else if r.Description != state.syncedDescription {
				state.description.SetText(r.Description)
				state.syncedDescription = r.Description
			}
			continue
		}
		for _, cell := range []struct {
			field          *ui.Field
			stored, synced *string
		}{
			{&state.key, &r.Key, &state.syncedKey},
			{&state.value, &r.Value, &state.syncedValue},
			{&state.description, &r.Description, &state.syncedDescription},
		} {
			if text := cell.field.Text(); text != *cell.synced {
				*cell.stored, *cell.synced, changed = text, text, true
			} else if *cell.stored != *cell.synced {
				cell.field.SetText(*cell.stored)
				*cell.synced = *cell.stored
			}
		}
	}
	return changed
}

func kvBlank(row model.KV) bool {
	return row.Key == "" && row.Value == "" && row.Description == "" && !row.Disabled
}

func formBlank(row model.FormField) bool {
	return row == (model.FormField{})
}

// syncForm copies editor text into the form rows before they are declared.
// Typing does not run AfterPaint, so a draft row's key cannot be appended from
// the paint that observed the keystroke; the next frame would otherwise reset
// the editor from the still-empty model. File paths are edited by a text
// field bound at the row, not by varValue, and are left alone while File is set.
func (s *kvTableState) syncForm(rows *[]model.FormField) bool {
	display := slices.Clone(*rows)
	virtual := len(display) == 0 || !formBlank(display[len(display)-1])
	if virtual {
		display = append(display, model.FormField{})
	}
	s.resize(len(display))
	changed := false
	for i := range display {
		r, state := &display[i], s.rows[i]
		if text := state.varKey.Text(); text != state.syncedKey {
			r.Key, state.syncedKey, changed = text, text, true
		} else if r.Key != state.syncedKey {
			state.varKey.SetText(r.Key)
			state.syncedKey = r.Key
		}
		if r.File {
			continue
		}
		if text := state.varValue.Text(); text != state.syncedValue {
			r.Value, state.syncedValue, changed = text, text, true
		} else if r.Value != state.syncedValue {
			state.varValue.SetText(r.Value)
			state.syncedValue = r.Value
		}
	}
	if virtual && formBlank(display[len(display)-1]) {
		display = display[:len(display)-1]
	}
	if !changed {
		return false
	}
	*rows = display
	return true
}

func (s *kvTableState) syncRows(rows *[]model.KV) bool {
	display := slices.Clone(*rows)
	virtual := len(display) == 0 || !kvBlank(display[len(display)-1])
	if virtual {
		display = append(display, model.KV{})
	}
	if !s.sync(display) {
		return false
	}
	if virtual && kvBlank(display[len(display)-1]) {
		display = display[:len(display)-1]
	}
	*rows = display
	return true
}

func (s *kvTableState) resize(n int) {
	if len(s.rows) > n {
		s.rows = s.rows[:n]
	}
	for len(s.rows) < n {
		s.next++
		s.rows = append(s.rows, &kvRowState{id: s.next})
	}
}

func requestBulkText(rows []model.KV) string {
	var out strings.Builder
	for _, row := range rows {
		if row.Disabled || kvBlank(row) {
			continue
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(row.Key)
		out.WriteString(": ")
		out.WriteString(row.Value)
	}
	return out.String()
}

func requestParseBulk(text string, previous []model.KV) []model.KV {
	original := previous
	previous = slices.DeleteFunc(slices.Clone(previous), func(row model.KV) bool { return row.Disabled || kvBlank(row) })
	var rows []model.KV
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#") {
			continue
		}
		key, value := line, ""
		if at := strings.IndexAny(line, ":="); at >= 0 {
			key, value = line[:at], line[at+1:]
		}
		if key = strings.TrimSpace(key); key != "" {
			rows = append(rows, model.KV{Key: key, Value: strings.TrimSpace(value)})
		}
	}
	// Match all surviving keys first, so inserting a new row cannot take a
	// later row's note. Duplicate keys retain their notes in occurrence order.
	used, matched := make([]bool, len(previous)), make([]bool, len(rows))
	for index := range rows {
		for i, old := range previous {
			if !used[i] && !old.Disabled && old.Key == rows[index].Key {
				rows[index].Description, used[i], matched[index] = old.Description, true, true
				break
			}
		}
	}
	// A renamed key at an otherwise unchanged position keeps that row's note.
	for index := range rows {
		if !matched[index] && index < len(previous) && !used[index] {
			rows[index].Description = previous[index].Description
		}
	}
	for index, old := range original {
		if old.Disabled {
			rows = slices.Insert(rows, min(index, len(rows)), old)
		}
	}
	return rows
}

// kvTable reports edits, including deferred insertions and deletions. Callers
// deriving the URL also schedule their update with c.After.
func (a *App) kvTable(c ui.C, s *kvTableState, rows *[]model.KV) bool {
	labels := &a.S.Request
	title := ""
	key, value, add := labels.ParamName, labels.ParamValue, labels.AddParam
	if s.headers {
		title = labels.Headers
		key, value, add = labels.HeaderName, labels.HeaderValue, labels.AddHeader
	}
	return a.kvTableWithLabels(c, s, rows, title, key, value, labels.Description, add)
}

func (a *App) kvTableWithLabels(c ui.C, s *kvTableState, rows *[]model.KV, title, key, value, description, add string, tools ...func(ui.C)) bool {
	changed := s.syncRows(rows)
	commit := false
	display := *rows
	if len(display) == 0 || !kvBlank(display[len(display)-1]) {
		display = append(slices.Clone(display), model.KV{})
	}
	s.resize(len(display))
	theme, labels := c.Theme(), &a.S.Request
	rowHeight := theme.Metrics.ControlHeight
	// the checkbox hit is a quarter wider than the box, so the cell needs the slack
	// or it reaches into the key field's hit area.
	checkWidth := rowHeight + Space2
	const valueWeight = 1
	divider := func(vertical bool) {
		if !s.requestStyle {
			line := ui.Divider(c)
			if vertical {
				line.Vertical()
			}
		}
	}
	ui.Column(c).FillWidth().Gap(Space1).Children(func() {
		toggle := labels.BulkEdit
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			if s.searchable && !s.bulk {
				field := ui.TextField(c, &s.search, s.searchHint, s.searchHint).Icon(icons.Search).
					Action(icons.X, s.clearTip).Grow(1).Background(theme.Muted)
				if field.ActionClicked() {
					s.search = ""
				}
				a.editorFindToggle(c, "Cc", s.caseTip, s.caseSensitive, func() { s.caseSensitive = !s.caseSensitive })
				a.editorFindToggle(c, "W", s.wordTip, s.wholeWord, func() { s.wholeWord = !s.wholeWord })
			} else if title != "" {
				ui.Text(c, title).Shrink(0)
				for _, tool := range tools {
					tool(c)
				}
				if s.foldDefaultHeaders {
					if n := len(s.defaults); n > 0 {
						label := labels.HiddenHeaders
						if s.defaultOpen {
							label = labels.VisibleHeaders
						}
						ui.Text(c, fmt.Sprintf(label, n)).Muted().FontSize(theme.Metrics.FontSizeS).Shrink(0)
					}
				} else {
					count := 0
					for _, row := range *rows {
						if row.Key != "" && !row.Disabled {
							count++
						}
					}
					ui.Text(c, "("+strconv.Itoa(count)+")").Muted().Shrink(0)
				}
			}
			bulk := ui.Button(c, toggle).Ghost().Height(rowHeight).Tooltip(toggle).Shrink(0)
			if !s.requestStyle {
				bulk.Icon(icons.Pencil).IconOnly().Width(rowHeight)
			}
			if bulk.Clicked() {
				s.bulkOriginal = slices.Clone(*rows)
				s.bulkText.SetText(requestBulkText(*rows))
				s.bulk = true
			}
		})
		table := ui.Column(c).FillWidth().Background(theme.Card).Radius(theme.Metrics.RadiusControl).Clip()
		if !s.requestStyle {
			table.Border(1, theme.Border)
		}
		if s.requestStyle && s.removeAnimation != 0 {
			id := ui.ID(c.Part("removed-row"))
			slot := uint8(s.removeAnimation)
			table.DrawOver(func(d *ui.DrawContext) {
				if progress, playing := d.Canvas.PlayOnce(id, slot, true, d.Theme.Transition.Duration); playing {
					remaining := 1 - progress
					d.Canvas.Rounded(s.removedRow, d.Theme.Metrics.RadiusControl, d.Theme.Danger.WithAlpha(0.12*remaining*remaining))
				}
			})
		}
		table.Children(func() {
			ui.Row(c).FillWidth().Height(rowHeight).Items(ui.Center).Background(a.palette.TableHeader).Children(func() {
				if s.requestStyle {
					ui.Slot(c).Absolute().Left(0).Right(0).Bottom(0).Height(1).Background(theme.Border)
				}
				ui.Row(c).Width(checkWidth).Shrink(0)
				divider(true)
				ui.Text(c, key).Basis(0).Grow(1).PadX(Space2).FontSize(theme.Metrics.FontSizeS).Muted().Weight(gfx.WeightMedium)
				divider(true)
				ui.Text(c, value).Basis(0).Grow(valueWeight).PadX(Space2).FontSize(theme.Metrics.FontSizeS).Muted().Weight(gfx.WeightMedium)
				divider(true)
				ui.Text(c, description).Basis(0).Grow(1).PadX(Space2).FontSize(theme.Metrics.FontSizeS).Muted().Weight(gfx.WeightMedium).Ellipsis()
				ui.Row(c).Width(rowHeight).Shrink(0)
			})
			shown := 0
			ghostRow := func(rc ui.C, header model.KV) {
				divider(false)
				row := ui.Row(rc).FillWidth().Height(rowHeight).Items(ui.Center)
				row.Background(theme.Muted.WithAlpha(0.5))
				description := header.Description
				if description == "" {
					description = labels.DefaultHeadersHelp
				}
				row.Children(func() {
					enabled := !header.Disabled
					if s.onGhostToggle == nil {
						ui.Row(c).Width(checkWidth).Shrink(0)
					} else {
						ui.Row(c).Width(checkWidth).Shrink(0).Center().Children(func() {
							if ui.Checkbox(c, &enabled, "").Label(a.S.Common.Key).Changed() {
								s.onGhostToggle(header.Key, enabled)
							}
						})
					}
					divider(true)
					ui.Text(c, header.Key).Basis(0).Grow(1).PadX(Space2).Muted().Ellipsis()
					divider(true)
					ui.Text(c, header.Value).Basis(0).Grow(valueWeight).PadX(Space2).Muted().Ellipsis()
					divider(true)
					ui.Text(c, description).Basis(0).Grow(1).PadX(Space2).Muted().Ellipsis()
					ui.Row(c).Width(rowHeight).Shrink(0)
				})
			}
			for i, header := range s.inherited {
				ghostRow(c.Key(fmt.Sprintf("inherited-%d", i)), header)
			}
			if s.foldDefaultHeaders && s.defaultOpen {
				for _, header := range s.defaults {
					ghostRow(c.Key(header.Key), header)
				}
			}
			for i := range display {
				r, state := &display[i], s.rows[i]
				if i < len(*rows) {
					r = &(*rows)[i]
				}
				if s.searchable && !s.rowMatches(*r) {
					continue
				}
				shown++
				state.enabled = !r.Disabled
				cellBg := theme.Card
				if s.zebra && shown%2 == 0 {
					cellBg = a.palette.TableHeader
				}
				divider(false)
				rowContext := c.KeyInt(state.id)
				row := ui.Row(rowContext).FillWidth().Height(rowHeight).Items(ui.Center).Background(cellBg).
					Hit(ui.ID(rowContext.Part("row")), key).Hover(ui.Look{}.Background(theme.Hover))
				var hovered bool
				if s.requestStyle {
					page := c.GetPage()
					row.Draw(func(d *ui.DrawContext) {
						state.bounds = d.Rect
						d.Canvas.Fill(gfx.Rect{X: d.Rect.X, Y: d.Rect.Y + d.Rect.Height - 1, Width: d.Rect.Width, Height: 1}, d.Theme.Border.WithAlpha(0.5))
						hovered = page.GetPointerIn() && rectContains(d.Rect, page.GetPointer())
						if hovered {
							d.Canvas.Rounded(d.Rect, theme.Metrics.RadiusControl, theme.Hover)
						}
					})
					cellBg = ui.Color{}
				}
				row.Children(func() {
					ui.Row(c).Width(checkWidth).Shrink(0).Center().Children(func() {
						if i >= len(*rows) {
							return
						}
						if ui.Checkbox(c, &state.enabled, "").Label(a.S.Common.Key).Changed() {
							r.Disabled = !state.enabled
							changed, commit = true, true
						}
					})
					divider(true)
					if s.highlightVars {
						cellStyle := varFieldStyle{
							height:   rowHeight,
							padX:     Space2,
							bgColor:  cellBg,
							grow:     1,
							hasBasis: true,
							basis:    0,
						}
						if s.requestStyle {
							cellStyle.borderWidth = 1
							cellStyle.radius = theme.Metrics.RadiusControl
							cellStyle.placeholderColor = a.palette.Placeholder
						}
						placeholder := key
						if i >= len(*rows) && s.requestStyle && key == labels.ParamName {
							placeholder = labels.EnterParam
						}
						if a.varTextField(c.Part("kv-key"), a.Active(), &state.varKey, &r.Key, a.S.Common.Key, placeholder, cellStyle).Changed() {
							state.syncedKey = r.Key
							changed = true
						}
						divider(true)
						cellStyle.grow = valueWeight
						cellStyle.mono = s.requestStyle
						if a.varTextField(c.Part("kv-val"), a.Active(), &state.varValue, &r.Value, a.S.Common.Value, value, cellStyle).Changed() {
							state.syncedValue = r.Value
							changed = true
						}
					} else {
						keyField := ui.TextField(c, &state.key, a.S.Common.Key, key).Basis(0).Grow(1).Height(rowHeight).Border(0, theme.Border).Radius(0).Background(cellBg).PadX(Space2)
						if s.onCommit != nil {
							ui.FocusBind(keyField, &s.focusCell, state.id*3+0)
							commit = keyField.Submitted() || commit
						}
						if keyField.Changed() {
							r.Key, state.syncedKey = state.key.Text(), state.key.Text()
							changed = true
						}
						divider(true)
						valueField := ui.TextField(c, &state.value, a.S.Common.Value, value).Basis(0).Grow(valueWeight).Height(rowHeight).Border(0, theme.Border).Radius(0).Background(cellBg).PadX(Space2)
						if s.onCommit != nil {
							ui.FocusBind(valueField, &s.focusCell, state.id*3+1)
							commit = valueField.Submitted() || commit
						}
						if valueField.Changed() {
							r.Value, state.syncedValue = state.value.Text(), state.value.Text()
							changed = true
						}
					}
					divider(true)
					descriptionField := ui.TextField(c, &state.description, labels.Description, labels.Description).Basis(0).Grow(1).Height(rowHeight).Border(0, theme.Border).Radius(0).Background(cellBg).PadX(Space2)
					if s.onCommit != nil {
						ui.FocusBind(descriptionField, &s.focusCell, state.id*3+2)
						commit = descriptionField.Submitted() || commit
					}
					if s.requestStyle {
						descriptionField.Radius(theme.Metrics.RadiusControl).Shadow(gfx.ShadowNone).DrawOver(func(d *ui.DrawContext) {
							if d.State.Focused {
								d.Canvas.RoundedOutline(d.Rect.Inset(gfx.All(1)), d.Theme.Metrics.RadiusControl, 1, d.Theme.Ring)
							}
						})
					}
					if descriptionField.Changed() {
						r.Description, state.syncedDescription = state.description.Text(), state.description.Text()
						changed = true
					}
					if i < len(*rows) {
						var remove ui.Box
						if s.requestStyle {
							remove = ui.ButtonBase(c, a.S.Common.Delete).Size(rowHeight, rowHeight).Shrink(0).
								Radius(theme.Metrics.RadiusControl).Tooltip(a.S.Common.Delete).
								Pressed(ui.Look{}.Background(theme.Secondary)).Focus(ui.Look{}.Ring(2, theme.Ring)).Transition().Draw(func(d *ui.DrawContext) {
								if hovered || d.State.FocusVisible {
									color := d.Theme.MutedForeground
									if d.State.Hovered {
										color = d.Theme.Danger
									}
									d.Canvas.DrawIcon(icons.Trash2, d.Rect.Inset(gfx.All((rowHeight-compactIconSize)/2)), color)
								}
							})
						} else {
							remove = ui.Button(c, a.S.Common.Delete).Icon(icons.Trash2).IconOnly().Ghost().Size(rowHeight, rowHeight).Shrink(0)
						}
						if remove.Clicked() {
							changed = true
							c.After(func() {
								*rows = slices.Delete(*rows, i, i+1)
								s.rows = slices.Delete(s.rows, i, i+1)
								if s.onCommit != nil {
									s.onCommit()
								}
							})
						}
					} else {
						ui.Row(c).Width(rowHeight).Shrink(0)
					}
				})
				if i == len(*rows) && !kvBlank(*r) {
					newRow := *r
					changed = true
					c.After(func() { *rows = append(*rows, newRow) })
				}
			}
			if s.searchable && shown == 0 && len(*rows) > 0 {
				ui.Text(c, s.noMatches).Muted().PadX(Space2).PadY(Space2)
			}
		})
	})
	ui.ModalWith(c, &s.bulk, labels.BulkEdit, ui.ModalSpec{Width: Space6 * 28, Height: Space6 * 17}, func() {
		ui.Text(c, labels.BulkHelp).Muted().FontSize(theme.Metrics.FontSizeS)
		ui.TextArea(c, &s.bulkText, labels.BulkContent, "").Mono().FillWidth().Grow(1).AutoFocus()
	}, func() {
		if ui.Button(c, a.S.Common.Cancel).Outline().Clicked() {
			s.bulk = false
		}
		if ui.Button(c, labels.BulkApply).Clicked() {
			s.bulk = false
			if s.bulkText.Text() != requestBulkText(s.bulkOriginal) {
				changed = true
				c.After(func() {
					*rows = requestParseBulk(s.bulkText.Text(), s.bulkOriginal)
					s.rows = nil
					if s.onCommit != nil {
						s.onCommit()
					}
				})
			}
		}
	})
	if s.onCommit != nil {
		focused := ui.FocusedValue(c, &s.focusCell)
		if commit || s.lastFocusCell != 0 && focused != s.lastFocusCell {
			s.onCommit()
		}
		s.lastFocusCell = focused
	}
	return changed
}
