package gui

import (
	"fmt"
	"strings"

	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/update"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/menubar"
)

type titlebarMenu uint8

const (
	titlebarFile titlebarMenu = iota
	titlebarLanguage
	titlebarTheme
	titlebarSettings
	titlebarHelp
	titlebarAbout
	titlebarMenuCount
)

type titlebarState struct {
	bar menubar.State
}

func (a *App) titlebarMenus(c ui.C) {
	s, bar := &a.S.Titlebar, &a.titlebar.bar
	bar.Reset()
	bar.Layer = defaultModalLayer
	bar.Scope = ui.ID(c.Key("scope"))
	bar.DismissID = ui.ID(c.Key("dismiss"))
	bar.Viewport = c.Bounds()
	bar.Viewport.Y += TitlebarHeight
	bar.Viewport.Height = max(0, bar.Viewport.Height-TitlebarHeight)
	var currentMenu gfx.ID
	var actions []struct {
		id, menu gfx.ID
		run      func()
		disabled bool
	}
	item := func(label string, action func()) *menubar.State {
		id := ui.ID(c.Key(fmt.Sprintf("action-%d", len(actions))))
		actions = append(actions, struct {
			id, menu gfx.ID
			run      func()
			disabled bool
		}{id, currentMenu, action, false})
		return bar.Item(id, label)
	}
	disable := func() { bar.Disabled(); actions[len(actions)-1].disabled = true }
	labels := [...]string{s.File, s.Language, s.Theme, s.Settings, s.Help, s.About}
	width := float32(4)
	var triggerIDs [titlebarMenuCount]gfx.ID
	for id, label := range labels {
		width += max(Space6+Space4, c.Canvas().TextWidthWeight(label, c.Theme().Metrics.FontSizeM, gfx.WeightMedium)+Space4) + Space1
		menuID := ui.ID(c.Key(fmt.Sprintf("menu-%d", id)))
		triggerIDs[id] = menuID
		currentMenu = menuID
		bar.Trigger(menuID, label)
		switch titlebarMenu(id) {
		case titlebarFile:
			busy := a.menuExport.effect != nil
			item(s.ExportAllCollections, func() { a.openMenuExport(false) })
			if busy || bar.Open == menuID && len(a.Svc.Collections.List()) == 0 {
				disable()
			}
			item(s.ExportAllEnvironments, func() { a.openMenuExport(true) })
			if busy || bar.Open == menuID && !a.hasExportEnvironments() {
				disable()
			}
			bar.Separator()
			item(s.Logs, func() { a.Main = PageHistory; a.p1.historyTab = historyTabNetLog })
			item(s.Quit, a.settings.quit)
			if a.settings.quit == nil {
				disable()
			}
		case titlebarLanguage:
			for _, lang := range []i18n.Lang{i18n.En, i18n.Zh} {
				item(a.settingsLanguageLabel(lang), func() {
					settings := a.Svc.Settings.Get()
					settings.Language = string(lang)
					a.saveSearchSettings(settings)
				}).Radio(a.S.Lang == lang)
			}
		case titlebarTheme:
			for index, mode := range settingsThemes {
				label := []string{s.LightAppearance, s.DarkAppearance, a.S.Settings.System}[index]
				item(label, func() {
					settings := a.Svc.Settings.Get()
					settings.Theme = mode
					a.saveSearchSettings(settings)
				}).Radio(a.themeMode == mode)
			}
		case titlebarSettings:
			item(a.S.Settings.Title, a.openSettings)
			bar.Separator()
			for _, entry := range []struct {
				label   string
				section studioSettingsSection
			}{
				{s.GeneralSettings, studioGeneral}, {s.RequestSettings, studioRequests},
				{s.ResponseSettings, studioResponses}, {s.DataSettings, studioData}, {s.IntegrationSettings, studioIntegrations},
			} {
				item(entry.label, func() { a.openSettingsSection(entry.section) })
			}
		case titlebarHelp:
			item(a.S.Settings.CheckUpdates, func() { a.openSettingsSection(studioAbout); a.startUpdateCheck(false) })
			if a.settings.checking != nil {
				disable()
			}
			item(s.Changelog, func() {
				if err := app.OpenURL(strings.TrimSuffix(update.Feed, "/update.json") + "/changelog.html"); err != nil {
					a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
				}
			})
		case titlebarAbout:
			item(s.AboutApp, func() { a.openSettingsSection(studioAbout) })
		}
	}
	bar.View(c, s.Title).Width(width).Height(TitlebarHeight - Space1).Shrink(0).DrawOver(func(d *ui.DrawContext) {
		canvas, theme := d.Canvas, d.Theme
		fill := a.palette.Sidebar.Mix(theme.Foreground, 0.02)
		// Display scaling snaps painted edges independently of logical layout bounds.
		within := func(paint, bounds gfx.Rect) bool {
			return paint.X >= bounds.X-Space1/4 && paint.Y >= bounds.Y-Space1/4 &&
				paint.Right() <= bounds.Right()+Space1/4 && paint.Bottom() <= bounds.Bottom()+Space1/4
		}
		rectangles := canvas.Rectangles()
		for index, rectangle := range rectangles {
			if rectangle.Layer != 0 || !within(rectangle.Bounds, d.Rect) {
				continue
			}
			// Blend the group's outline into its fill so the menu reads as plain items
			// on the titlebar rather than a bordered pill.
			if rectangle.Color == theme.Border || rectangle.Color == theme.Background {
				rectangles[index].Color = fill
			}
		}
		shadows := canvas.Shadows()
		for index, shadow := range shadows {
			if shadow.Layer == 0 && within(shadow.Bounds, d.Rect) {
				shadows[index].Color.Alpha = 0
			}
		}
		hits := canvas.Hits()
		for _, hit := range hits {
			if hit.Role != gfx.RoleMenuItem || hit.Bounds.Y < d.Rect.Y || hit.Bounds.Bottom() > d.Rect.Bottom() {
				continue
			}
			open := bar.Open == hit.ID
			ink, feedback := theme.Foreground, fill
			switch {
			case open:
				ink, feedback = theme.Primary, a.palette.Sidebar.Mix(theme.Primary, 0.08)
			case canvas.Pressed() == hit.ID:
				feedback = fill.Mix(theme.Primary, 0.08)
			case canvas.Hovered() == hit.ID:
				feedback = fill.Mix(theme.Primary, 0.04)
			}
			for index, rectangle := range rectangles {
				if rectangle.Layer == 0 && within(rectangle.Bounds, hit.Bounds) && rectangle.Color == theme.Muted {
					rectangles[index].Color, rectangles[index].Radius = feedback, theme.Metrics.RadiusControl
				}
			}
			if canvas.FocusVisible() == hit.ID {
				canvas.RoundedOutline(hit.Bounds, theme.Metrics.RadiusControl, 1, theme.Ring.WithAlpha(0.65))
			}
			texts := canvas.Texts()
			for index, text := range texts {
				if text.Layer == 0 && text.Value == hit.Label && text.Bounds.Y >= hit.Bounds.Y && text.Bounds.Bottom() <= hit.Bounds.Bottom() {
					texts[index].Style.Color, texts[index].Style.Size = ink, themes.FontAux
					texts[index].Bounds.X = canvas.LabelOrigin(hit.Label, hit.Bounds, texts[index].Style, gfx.AlignCenter)
				}
			}
			if !bar.Open.IsZero() {
				// The popup's focus trap must also admit its sibling triggers.
				canvas.PushLayer(bar.Layer)
				canvas.PushFocusScope(bar.Scope)
				canvas.HitWithOptions(hit.ID, hit.Bounds, hit.Label, gfx.HitOptions{Role: hit.Role, Selected: open, Expanded: open, Expandable: true})
				canvas.PopFocusScope()
				canvas.PopLayer()
			}
		}
		// Viva floors every popup at a fixed minimum width, so a short menu reads as a
		// wide box with a ragged gap on both sides once its labels are centred. Trim
		// the surface, its rows, hit areas and drop shadow to the width the content
		// actually needs, blend the border into the fill, and centre plain labels in
		// the snug rows (radio menus keep their markers, so their rows stay left-aligned).
		if !bar.Open.IsZero() {
			compactTitlebarPopup(canvas, theme, bar.Layer, d.Rect,
				bar.Open == triggerIDs[titlebarLanguage] || bar.Open == triggerIDs[titlebarTheme])
		}
	})
	if !bar.Open.IsZero() {
		a.env.picker = false
	}
	if !bar.Selected.IsZero() {
		for _, action := range actions {
			if bar.Selected == action.id && action.run != nil {
				action.run()
				break
			}
		}
		bar.Selected, bar.Open = gfx.ID{}, gfx.ID{}
	}
	if !bar.Open.IsZero() {
		for _, step := range []struct {
			key    string
			offset int
		}{{"down", 1}, {"up", -1}} {
			if ui.Shortcut(c, 0, step.key) {
				var options []gfx.ID
				for _, action := range actions {
					if action.menu == bar.Open && !action.disabled && action.run != nil {
						options = append(options, action.id)
					}
				}
				if len(options) > 0 {
					index := -1
					for i, id := range options {
						if id == bar.Focus {
							index = i
							break
						}
					}
					if index < 0 && step.offset < 0 {
						index = 0
					}
					next := options[(index+step.offset+len(options))%len(options)]
					c.After(func() { bar.Focus = next; c.Canvas().RequestFocus(next) })
				}
			}
		}
		if ui.Shortcut(c, 0, "enter") {
			for _, action := range actions {
				if action.menu == bar.Open && action.id == bar.Focus && !action.disabled && action.run != nil {
					c.After(func() { bar.Selected = action.id })
					break
				}
			}
		}
		for _, step := range []struct {
			key    string
			offset int
		}{{"left", -1}, {"right", 1}} {
			if ui.Shortcut(c, 0, step.key) {
				for index, id := range triggerIDs {
					if id == bar.Open {
						next := triggerIDs[(index+step.offset+len(triggerIDs))%len(triggerIDs)]
						c.After(func() { bar.Open, bar.Focus = next, next; c.Canvas().RequestFocus(next) })
						break
					}
				}
			}
		}
	}
	if ui.Shortcut(c, ui.Primary, "q") && a.settings.quit != nil {
		c.After(a.settings.quit)
	}
}

// compactTitlebarPopup trims a freshly painted menubar popup to the width its
// content needs. Viva hard-floors the surface at 144px and cannot be told
// otherwise through the public API, so this adjusts the already-painted geometry
// in place: the panel fill and its border, drop shadow, row hit areas, and
// separators all shrink from the right, trailing shortcut text slides to the new
// right edge, and plain labels are centred in the tighter rows. It only ever
// narrows the panel; a menu wide enough for the floor is left untouched. The
// border rectangle is recoloured to the popover fill so the panel reads as one
// clean floating surface instead of a framed box.
func compactTitlebarPopup(canvas *gfx.Canvas, theme *gfx.Theme, layer uint16, bar gfx.Rect, radio bool) {
	rectangles := canvas.Rectangles()
	panel := gfx.Rect{}
	for _, rectangle := range rectangles {
		if rectangle.Layer == layer && rectangle.Bounds.Y >= bar.Bottom()-Space1 &&
			rectangle.Bounds.Width*rectangle.Bounds.Height > panel.Width*panel.Height {
			panel = rectangle.Bounds
		}
	}
	if panel.Width <= 0 {
		return
	}
	hits := canvas.Hits()
	texts := canvas.Texts()
	left := Space2
	if radio {
		left = Space6 + Space2
	}
	overlaps := func(a, b gfx.Rect) bool { return a.Y < b.Bottom() && a.Bottom() > b.Y }
	inside := func(b gfx.Rect) bool { return b.Y >= panel.Y && b.Bottom() <= panel.Bottom()+Space1 }

	// Measure the widest row: its label, plus a shortcut column when one shares the row.
	fit := Space6 * 4
	for _, hit := range hits {
		if hit.Layer != layer || hit.Role != gfx.RoleMenuItem || !inside(hit.Bounds) {
			continue
		}
		var label, shortcut float32
		for _, text := range texts {
			if text.Layer != layer || !overlaps(text.Bounds, hit.Bounds) {
				continue
			}
			width := canvas.TextWidth(text.Value, text.Style.Size)
			switch {
			case text.Value == hit.Label:
				label = max(label, width)
			case text.Bounds.X > hit.Bounds.X+hit.Bounds.Width/2:
				shortcut = max(shortcut, width)
			}
		}
		need := left + label + Space2 + 2*Space1
		if shortcut > 0 {
			need = max(need, left+label+Space3+shortcut+Space2+2*Space1)
		}
		fit = max(fit, need)
	}
	delta := panel.Width - fit
	if delta <= 0 {
		return
	}
	for index, rectangle := range rectangles {
		if rectangle.Layer != layer || !inside(rectangle.Bounds) {
			continue
		}
		if rectangle.Color == theme.Border && rectangle.Bounds.Height > Space1/2 {
			rectangles[index].Color = theme.Popover
		}
		rectangles[index].Bounds.Width -= delta
	}
	shadows := canvas.Shadows()
	for index, shadow := range shadows {
		if shadow.Layer == layer && inside(shadow.Bounds) {
			shadows[index].Bounds.Width -= delta
		}
	}
	for index, hit := range hits {
		if hit.Layer == layer && hit.Role == gfx.RoleMenuItem && inside(hit.Bounds) {
			hits[index].Bounds.Width -= delta
		}
	}
	// Trailing shortcuts stay pinned to the right edge; left-hand labels are untouched.
	for index, text := range texts {
		if text.Layer == layer && text.Bounds.Y >= panel.Y && text.Bounds.X > panel.X+panel.Width/2 {
			texts[index].Bounds.X -= delta
		}
	}
	if radio {
		return
	}
	for _, hit := range hits {
		if hit.Layer != layer || hit.Role != gfx.RoleMenuItem || !inside(hit.Bounds) {
			continue
		}
		for index, text := range texts {
			if text.Layer == layer && text.Value == hit.Label && overlaps(text.Bounds, hit.Bounds) {
				texts[index].Bounds.X = canvas.LabelOrigin(hit.Label, hit.Bounds, text.Style, gfx.AlignCenter)
			}
		}
	}
}

func (a *App) openSettingsSection(section studioSettingsSection) {
	a.settings.section = section
	a.openSettings()
}

func (a *App) hasExportEnvironments() bool {
	if len(a.Svc.Environments.List()) > 0 {
		return true
	}
	for _, collection := range a.Svc.Collections.List() {
		if collection.EnvironmentScope != nil && len(collection.EnvironmentScope.Local) > 0 {
			return true
		}
	}
	return false
}
