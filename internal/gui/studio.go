package gui

import (
	"strconv"
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type railItemID int

const (
	railItemEnvironments railItemID = iota
	railItemHistory
	railItemMockServer
	railItemFunctional
	railItemLoadTest
	railItemLoadStudio
	railItemCount
)

func (id railItemID) key() string {
	switch id {
	case railItemEnvironments:
		return "environments"
	case railItemHistory:
		return "history"
	case railItemMockServer:
		return "mockserver"
	case railItemFunctional:
		return "functional"
	case railItemLoadTest:
		return "loadtest"
	case railItemLoadStudio:
		return "loadstudio"
	default:
		return ""
	}
}

func (id railItemID) label(s *i18n.Strings) string {
	switch id {
	case railItemEnvironments:
		return s.Shell.Environments
	case railItemHistory:
		return s.Shell.History
	case railItemMockServer:
		return s.MockServer.Title
	case railItemFunctional:
		return s.Functional.Title
	case railItemLoadTest:
		return s.P3.LoadTestTitle
	case railItemLoadStudio:
		return s.LoadTestPro.Title
	default:
		return ""
	}
}

func (id railItemID) icon() gfx.Icon {
	switch id {
	case railItemEnvironments:
		return icons.Layers
	case railItemHistory:
		return icons.History
	case railItemMockServer:
		return icons.Radio
	// Activity already means WebSocket (timeline, netlog, connect), so the two
	// test pages need their own glyphs or the rail shows the same icon twice.
	case railItemFunctional:
		return icons.ListChecks
	case railItemLoadTest:
		return icons.Gauge
	case railItemLoadStudio:
		return icons.Rocket
	default:
		return icons.Settings
	}
}

func (id railItemID) experimental() bool {
	switch id {
	case railItemMockServer, railItemFunctional, railItemLoadTest:
		return true
	case railItemLoadStudio:
		return false
	default:
		return false
	}
}

func (id railItemID) hidden(h model.RailHidden) bool {
	switch id {
	case railItemEnvironments:
		return h.Environments
	case railItemHistory:
		return h.History
	case railItemMockServer:
		return !h.ShowMockServer
	case railItemFunctional:
		return !h.ShowFunctional
	case railItemLoadTest:
		return !h.ShowLoadTest
	case railItemLoadStudio:
		return h.HideLoadStudio
	default:
		return false
	}
}

func (id railItemID) setHidden(h *model.RailHidden, hidden bool) {
	switch id {
	case railItemEnvironments:
		h.Environments = hidden
	case railItemHistory:
		h.History = hidden
	case railItemMockServer:
		h.ShowMockServer = !hidden
	case railItemFunctional:
		h.ShowFunctional = !hidden
	case railItemLoadTest:
		h.ShowLoadTest = !hidden
	case railItemLoadStudio:
		h.HideLoadStudio = hidden
	}
}

func (id railItemID) selected(a *App) bool {
	if a.settings.open {
		return false
	}
	switch id {
	case railItemEnvironments:
		return a.Main == PageWorkbench && a.Section == SectionEnvironments
	case railItemHistory:
		return a.Main == PageHistory
	case railItemMockServer:
		return a.Main == PageMockServer
	case railItemFunctional:
		return a.Main == PageFunctional
	case railItemLoadTest:
		return a.Main == PageLoadTest
	case railItemLoadStudio:
		return a.Main == PageLoadStudio
	default:
		return false
	}
}

func (id railItemID) open(a *App) {
	switch id {
	case railItemEnvironments:
		a.openEnvironments()
	case railItemHistory:
		a.Main = PageHistory
	case railItemMockServer:
		a.Main = PageMockServer
	case railItemFunctional:
		a.Main = PageFunctional
	case railItemLoadTest:
		a.Main = PageLoadTest
	case railItemLoadStudio:
		a.Main = PageLoadStudio
	}
}

func (a *App) ensureVisibleMain() {
	for id := range railItemCount {
		if id.hidden(a.hiddenRail) && id.selected(a) {
			a.SelectSection(SectionAPIs)
			return
		}
	}
}

func (a *App) setRailItemHidden(c ui.C, id railItemID, hidden bool) {
	current := a.Svc.Settings.Get()
	id.setHidden(&current.HiddenRail, hidden)
	a.saveSettingsAfter(c, current)
}

func (a *App) resetRailVisibility(c ui.C) {
	current := a.Svc.Settings.Get()
	current.HiddenRail = model.RailHidden{}
	a.saveSettingsAfter(c, current)
}

func (a *App) studioRailContextMenu(c ui.C, menu *ui.MenuItems) {
	for id := range railItemCount {
		visible := !id.hidden(a.hiddenRail)
		item := menu.Item(id.label(a.S))
		if visible {
			item.Icon(icons.Check)
		}
		if item.Clicked() {
			a.setRailItemHidden(c, id, visible)
		}
	}
	menu.Separator()
	if menu.Item(a.S.Settings.ResetRail).Disabled(!a.hiddenRail.AnyHidden()).Clicked() {
		a.resetRailVisibility(c)
	}
	if menu.Item(a.S.Settings.CustomizeRail).Icon(icons.Settings).Clicked() {
		c.After(func() {
			a.settings.section = studioAppearance
			a.openSettings()
		})
	}
}

func (a *App) studioRail(c ui.C) {
	theme := c.Theme()
	rail := ui.Column(c).Width(RailWidth).FillHeight().Shrink(0).Background(a.palette.Rail).PadY(Space3).
		Gap(Space2).Items(ui.Center).FocusGroup(ui.FocusVertical).
		Hit(ui.ID(c.Key("rail")), a.S.Shell.RailLabel)
	rail.Children(func() {
		a.studioRailButton(c.Key("requests"), a.S.Shell.APIs, a.S.Shell.APIs, icons.Send, !a.settings.open && a.Main == PageWorkbench && a.Section == SectionAPIs, false, func() { a.SelectSection(SectionAPIs) })
		for id := range railItemCount {
			if id.hidden(a.hiddenRail) {
				continue
			}
			itemID := id
			label := itemID.label(a.S)
			experimental := itemID.experimental()
			tooltip := label
			if experimental {
				tooltip = label + " (" + a.S.Settings.Experimental + ")"
			}
			a.studioRailButton(c.Key(itemID.key()), label, tooltip, itemID.icon(), itemID.selected(a), experimental, func() { itemID.open(a) })
		}
		a.studioRailButton(c.Key("settings"), a.S.Settings.Title, a.S.Settings.Title, icons.Settings, a.settings.open, false, a.openSettings)
		if ui.Shortcut(c, ui.Primary, ",") {
			c.After(a.openSettings)
		}
		ui.Spacer(c)
		if a.showRailUpdateButton() {
			a.studioRailUpdateButton(c.Key("update"))
		}
		ui.Row(c).Radius(themes.RadiusControl).Border(1, theme.Border.WithAlpha(0.5)).Children(func() { a.titlebarThemeButton(c) })
	})
	ui.ContextMenu(c, rail, func(menu *ui.MenuItems) { a.studioRailContextMenu(c, menu) })
}

func (a *App) studioRailUpdateButton(c ui.C) {
	theme := c.Theme()
	label := a.S.Settings.DownloadUpdate
	tooltip := label
	if version := a.settings.latest.Version; version != "" {
		tooltip = a.S.Settings.UpdateAvailable + " v" + version
	}
	button := ui.Row(c).Size(railButtonSize, railButtonSize).Center().Radius(themes.RadiusControl).
		Background(theme.Success.WithAlpha(0.18)).Border(1, theme.Success.WithAlpha(0.55)).
		HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton}).Tooltip(tooltip).
		Hover(ui.Look{}.Background(theme.Success.WithAlpha(0.28)).Border(theme.Success)).
		Pressed(ui.Look{}.Background(theme.Success.WithAlpha(0.36))).
		Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
	button.Children(func() {
		ui.Icon(c, icons.Download).Size(compactIconSize, compactIconSize).Color(theme.Success)
	})
	if button.Clicked() {
		c.After(a.openUpdateDialog)
	}
}

func (a *App) studioRailButton(c ui.C, label, tooltip string, icon gfx.Icon, selected, experimental bool, action func()) {
	theme := c.Theme()
	color := theme.MutedForeground
	hover := ui.Look{}.Background(theme.Hover).Border(theme.Border.WithAlpha(0.7))
	pressed := ui.Look{}.Background(theme.Secondary)
	if selected {
		color = theme.PrimaryForeground
		hover = ui.Look{}.Background(theme.Primary.Mix(theme.PrimaryForeground, 0.14)).Border(theme.Primary)
		pressed = ui.Look{}.Background(theme.Primary.Mix(theme.Foreground, 0.16)).Border(theme.Primary)
	}
	button := ui.Row(c).Size(railButtonSize, railButtonSize).Center().Radius(themes.RadiusControl).
		HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).Tooltip(tooltip).
		Hover(hover).Pressed(pressed).Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
	if selected {
		button.Background(theme.Primary).Border(1, theme.Primary)
	}
	button.Children(func() {
		glyph := ui.Icon(c, icon).Size(compactIconSize, compactIconSize).Color(color)
		if !selected {
			glyph.StateFrom(button).Hover(ui.Look{}.Color(theme.Foreground)).Focus(ui.Look{}.Color(theme.Foreground))
		}
		if experimental {
			ui.Slot(c).Size(Space2, Space2).Radius(gfx.RadiusFull).Background(a.palette.Warning).
				Absolute().Top(Space1).Right(Space1)
		}
	})
	if button.Clicked() {
		c.After(func() {
			a.commitVariableEditor()
			action()
		})
	}
	ui.ContextMenu(c, button, func(menu *ui.MenuItems) { a.studioRailContextMenu(c, menu) })
}

// studioSidePanel is the open right-rail sheet: one width, one border, one header row.
func studioSidePanel(c ui.C, body func()) {
	theme := c.Theme()
	ui.Column(c).Width(studioInspectorWidth).Shrink(0).FillHeight().Background(theme.Card).
		Border(1, theme.Border).Pad(Space2).Gap(Space2).Children(body)
}

// studioSidebarHeader is the one sidebar title row: rail icon, one title size, optional trailing action.
func (a *App) studioSidebarHeader(c ui.C, icon gfx.Icon, title string, trailing func()) {
	theme := c.Theme()
	ui.Row(c).FillWidth().Height(theme.Metrics.ControlHeight).Items(ui.Center).Gap(Space2).Children(func() {
		ui.Icon(c, icon).Size(compactIconSize, compactIconSize).Color(theme.Foreground).Shrink(0)
		ui.Text(c, title).Weight(themes.WeightSemibold).FontSize(theme.Metrics.FontSizeL).Grow(1).MinWidth(0).Ellipsis()
		if trailing != nil {
			trailing()
		}
	})
}

// studioSearchField is the shared sidebar search: muted fill and a hairline border.
func studioSearchField(c ui.C, value *string, label, placeholder string) ui.Box {
	theme := c.Theme()
	return ui.TextField(c, value, label, placeholder).Icon(icons.Search).FillWidth().Background(theme.Muted).Border(1, theme.Border)
}

func studioCard(c ui.C, title string, icon gfx.Icon, body func()) {
	studioCardWithAction(c, title, icon, nil, body)
}

func studioCardWithAction(c ui.C, title string, icon gfx.Icon, action, body func()) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Pad(Space4).Gap(Space2).Background(theme.Card).
		Border(1, theme.Border.WithAlpha(0.5)).Radius(themes.RadiusCard).Shadow(themes.ShadowCard).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
			ui.Icon(c, icon).Size(compactIconSize, compactIconSize).Color(theme.Foreground)
			ui.Text(c, title).Weight(themes.WeightSemibold).FontSize(themes.FontTitle).Grow(1).Ellipsis()
			if action != nil {
				action()
			}
		})
		ui.Divider(c)
		body()
	})
}

func studioDetail(c ui.C, label, value string) {
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, label).Width(Space6 * 4).Shrink(0).Muted().Ellipsis()
		ui.Text(c, value).Grow(1).MinWidth(0).Ellipsis()
	})
}

func (a *App) studioRequestInspector(c ui.C, tab *Tab) {
	theme, labels := c.Theme(), a.S.Request
	studioSidePanel(c, func() {
		ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
			ui.Text(c, labels.Details).Bold().Grow(1).Ellipsis()
			if ui.Button(c, labels.HideDetails).Icon(icons.X).IconOnly().Ghost().Height(theme.Metrics.ControlHeight - 4).Tooltip(labels.HideDetails).Shrink(0).Clicked() {
				current := a.Svc.Settings.Get()
				a.inspectorOverlay = false
				current.ShowRequestInspector = false
				a.saveSettingsAfter(c, current)
			}
		})
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Gap(Space2).Children(func() {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(Space1).Children(func() {
					a.MethodBadge(c, tab.Request.Method)
					ui.Text(c, a.requestTabTitle(tab)).Bold().Grow(1).Ellipsis()
				})
				if collection, found := a.Svc.Collections.Get(tab.CollectionID); found {
					studioDetail(c, a.S.Collections.Collection, collection.Name)
				}
				if env, found := a.activeEnvironment(a.environmentCollection()); found {
					studioDetail(c, a.S.Env.Title, env.Name)
				}
				studioDetail(c, labels.Params, strconv.Itoa(len(tab.Request.Params)))
				studioDetail(c, labels.Headers, strconv.Itoa(len(tab.Request.Headers)))
				response := a.response.views[tab.ID]
				if tab.Response == nil || response == nil || response.source != tab.Response || tab.Sending || tab.Err != "" {
					return
				}
				ui.Divider(c)
				ui.Text(c, a.S.Response.Title).Bold().FontSize(theme.Metrics.FontSizeS)
				statusColor := a.palette.StatusColor(theme, tab.Response.StatusCode)
				ui.Text(c, tab.Response.Status).Bold().Color(statusColor).Ellipsis()
				studioDetail(c, a.S.Response.Duration, response.duration)
				studioDetail(c, a.S.Response.Size, response.size)
				if response.json && response.pretty != "" {
					ui.Paragraph(c, studioResponseExcerpt(response.pretty), 10).Mono().FillWidth().Pad(Space2).
						FontSize(theme.Metrics.FontSizeS).Background(theme.Muted).Radius(theme.Metrics.RadiusControl)
				}
			})
		})
	})
}

func studioResponseExcerpt(value string) string {
	lines := 0
	for index, char := range value {
		if char == '\n' {
			lines++
		}
		if lines >= 8 || index >= 480 {
			return strings.TrimSpace(value[:index]) + "…"
		}
	}
	return value
}
