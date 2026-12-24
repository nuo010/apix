package gui

import (
	"fmt"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type studioSettingsSection int

const (
	studioAppearance studioSettingsSection = iota
	studioGeneral
	studioRequests
	studioResponses
	studioData
	studioIntegrations
	studioAbout
)

func (a *App) studioSettingsPage(c ui.C, mode string, appearance, general, requests, responses, data, integrations, about func()) {
	theme, labels := c.Theme(), a.S.Settings
	sections := [...]struct {
		label string
		icon  gfx.Icon
		view  func()
	}{
		{labels.Appearance, icons.Sun, appearance},
		{labels.General, icons.Settings, general},
		{labels.Requests, icons.Send, requests},
		{a.S.Response.Title, icons.Download, responses},
		{labels.Data, icons.HardDrive, data},
		{labels.Integrations, icons.SquareTerminal, integrations},
		{labels.About, icons.Info, about},
	}
	// The dialog header already names the panel. This row is the section list
	// and the selected section; only the section scrolls.
	row := ui.Row(c).FillWidth().MinHeight(0).Gap(Space2)
	if a.settings.dialogBody > 0 {
		row = row.Height(a.settings.dialogBody)
	} else {
		row = row.Fill()
	}
	row.Children(func() {
		ui.Column(c).Width(settingsNavWidth).Shrink(0).FillHeight().PadY(Space1).Gap(Space1).
			FocusGroup(ui.FocusVertical).Children(func() {
			for index, section := range sections {
				selected := a.settings.section == studioSettingsSection(index)
				color := theme.MutedForeground
				text := theme.Foreground
				button := ui.ButtonBase(c.KeyInt(index), section.label).FillWidth().Height(theme.Metrics.ControlHeight).
					Justify(ui.Start).Gap(Space2).PadX(Space2).Radius(theme.Metrics.RadiusControl).
					Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Muted)).
					Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
				if selected {
					button.Background(theme.Accent)
					button.Hover(ui.Look{}.Background(theme.Accent))
					button.Pressed(ui.Look{}.Background(theme.Accent))
					color = theme.Primary
					text = theme.AccentForeground
				}
				button.Children(func() {
					ui.Icon(c, section.icon).Size(Space4, Space4).Color(color)
					ui.Text(c, section.label).Color(text).Ellipsis()
				})
				if button.Clicked() {
					c.After(func() { a.settings.section = studioSettingsSection(index) })
				}
			}
		})
		ui.Divider(c).Vertical()
		section := a.settings.section
		content := ui.Scroll(c.KeyInt(int(section))).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Scrollbars()
		if a.settings.dialogBody > 0 {
			content = content.Height(a.settings.dialogBody)
		}
		content.Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Pad(settingsContentPad).Gap(Space4).Children(func() {
				ui.Text(c, sections[section].label).Weight(themes.WeightSemibold).FontSize(theme.Metrics.FontSizeL).Ellipsis()
				sections[section].view()
			})
		})
	})
}

func (a *App) studioThemePreview(c ui.C, mode string) {
	theme, labels := c.Theme(), a.S.Settings
	lightLabel, darkLabel := a.settingsThemeLabel(settingsThemes[0]), a.settingsThemeLabel(settingsThemes[1])
	if a.settings.previewFormat != labels.PreviewTheme || a.settings.previewLight != lightLabel || a.settings.previewDark != darkLabel {
		a.settings.previewFormat, a.settings.previewLight, a.settings.previewDark = labels.PreviewTheme, lightLabel, darkLabel
		a.settings.previewLabels = [2]string{
			fmt.Sprintf(labels.PreviewTheme, lightLabel),
			fmt.Sprintf(labels.PreviewTheme, darkLabel),
		}
	}
	ui.Column(c).FillWidth().Gap(Space2).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
			ui.Icon(c, icons.Eye).Size(Space4, Space4).Color(theme.MutedForeground)
			ui.Text(c, labels.ThemePreview).Bold()
		})
		ui.Row(c).FillWidth().Gap(Space3).FocusGroup(ui.FocusHorizontal).Children(func() {
			for index, option := range settingsThemes[:2] {
				label := a.settingsThemeLabel(option)
				previewTheme, palette := themes.Resolve(option == "dark")
				selected := mode == option || mode == "system" && a.Dark() == (option == "dark")
				kc := c.KeyInt(index)
				tile := ui.Column(kc).Basis(0).Grow(1).MinWidth(0).Pad(Space2).Gap(Space1).Items(ui.Center).
					Radius(theme.Metrics.RadiusControl).Border(1, theme.Border).
					HitWith(ui.ID(kc), a.settings.previewLabels[index], gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).
					Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Muted)).
					Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
				if selected {
					tile.Border(1, theme.Primary).Background(theme.Accent)
					tile.Hover(ui.Look{}.Background(theme.Accent))
					tile.Pressed(ui.Look{}.Background(theme.Accent))
				}
				tile.Children(func() {
					ui.Slot(c).FillWidth().Height(Space6 * 2).Radius(theme.Metrics.RadiusControl).Clip().
						Draw(func(context *ui.DrawContext) { drawStudioThemePreview(context, previewTheme, palette) })
					ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Bold().Ellipsis()
				})
				if tile.Clicked() {
					current := a.Svc.Settings.Get()
					current.Theme = option
					a.saveSettingsAfter(c, current)
				}
			}
		})
	})
}

func drawStudioThemePreview(context *ui.DrawContext, theme ui.Theme, palette Palette) {
	frame := context.Rect
	fill := func(left, top, width, height float32, color ui.Color) {
		context.Canvas.Fill(gfx.Rect{X: frame.X + left, Y: frame.Y + top, Width: width, Height: height}, color)
	}
	fill(0, 0, frame.Width, frame.Height, theme.Background)
	fill(0, 0, frame.Width, Space4, theme.Card)
	fill(Space1, Space1, Space2, Space2, theme.Primary)
	fill(Space4, Space1, frame.Width*0.36, Space2, theme.Secondary)
	fill(0, Space4, Space6*2, frame.Height-Space4, palette.Sidebar)
	fill(0, Space4, Space4, frame.Height-Space4, palette.Rail)
	for index := range 3 {
		fill(Space1, Space6+float32(index)*Space3, Space2, Space1, theme.MutedForeground.WithAlpha(0.6))
		fill(Space6, Space6+float32(index)*Space3, Space4, Space1, theme.Input)
	}
	left := Space6*2 + Space1
	width := max(0, frame.Width-left-Space1)
	fill(left, Space6, width, Space2, theme.Secondary)
	fill(left+width*0.76, Space6, width*0.24, Space2, theme.Primary)
	fill(left, Space6+Space3, width, Space4, theme.Card)
	fill(left, Space6*2+Space1, width, Space6+Space3, theme.Card)
	fill(left+width*0.10, Space6*2+Space2, width*0.30, Space1, palette.CodeKey)
	fill(left+width*0.16, Space6*2+Space4, width*0.48, Space1, palette.CodeString)
	fill(left+width*0.10, Space6*3, width*0.24, Space1, palette.CodeNumber)
}
