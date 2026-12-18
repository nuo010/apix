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
			item(s.Quit, a.settings.quit).Shortcut(a.titlebarShortcut("Q"))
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
			item(a.S.Settings.Title, a.openSettings).Shortcut(a.titlebarShortcut(","))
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
	ui.Row(c).Width(width).Height(TitlebarHeight - Space1).Shrink(0).Draw(func(d *ui.DrawContext) {
		x := d.Rect.X + Space1
		for index, label := range labels {
			bounds := gfx.Rect{
				X: x, Y: d.Rect.Y + Space1,
				Width:  max(Space6+Space4, d.Canvas.TextWidthWeight(label, d.Theme.Metrics.FontSizeM, gfx.WeightMedium)+Space4),
				Height: d.Rect.Height - 2*Space1,
			}
			fill := a.palette.Sidebar.Mix(d.Theme.Foreground, 0.02)
			border := a.palette.Sidebar.Mix(d.Theme.Border, 0.65)
			switch id := triggerIDs[index]; {
			case bar.Open == id:
				fill, border = a.palette.Sidebar.Mix(d.Theme.Primary, 0.08), d.Theme.Primary.WithAlpha(0.45)
			case d.Canvas.Pressed() == id:
				fill = fill.Mix(d.Theme.Primary, 0.08)
			case d.Canvas.Hovered() == id:
				fill = fill.Mix(d.Theme.Primary, 0.04)
			}
			d.Canvas.RoundedBorder(bounds, d.Theme.Metrics.RadiusControl, 1, border, fill)
			x = bounds.Right() + Space1
		}
	}).Children(func() {
		bar.View(c, s.Title).Fill().DrawOver(func(d *ui.DrawContext) {
			// Keep the menubar's keyboard routing, but replace its shared surface with individual controls.
			canvas, theme := d.Canvas, d.Theme
			rectangles := canvas.Rectangles()
			inner := gfx.Rect{X: d.Rect.X + 1, Y: d.Rect.Y + 1, Width: d.Rect.Width - 2, Height: d.Rect.Height - 2}
			for index, rectangle := range rectangles {
				if rectangle.Layer == 0 && (rectangle.Bounds == d.Rect || rectangle.Bounds == inner) {
					rectangles[index].Color.Alpha = 0
				}
			}
			shadows := canvas.Shadows()
			for index, shadow := range shadows {
				if shadow.Layer == 0 && shadow.Bounds == d.Rect {
					shadows[index].Color.Alpha = 0
				}
			}
			hits := canvas.Hits()
			for _, hit := range hits {
				if hit.Role != gfx.RoleMenuItem || hit.Bounds.Y < d.Rect.Y || hit.Bounds.Bottom() > d.Rect.Bottom() {
					continue
				}
				open := bar.Open == hit.ID
				ink := theme.Foreground
				if open {
					ink = theme.Primary
				}
				for index, rectangle := range rectangles {
					if rectangle.Layer == 0 && rectangle.Bounds == hit.Bounds && rectangle.Color == theme.Muted {
						rectangles[index].Color.Alpha = 0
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
		})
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

func (a *App) titlebarShortcut(key string) string {
	if a.Platform == "darwin" {
		return "⌘" + key
	}
	return "Ctrl+" + key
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
