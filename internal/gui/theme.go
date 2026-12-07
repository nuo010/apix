package gui

import (
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	Space1 float32 = 4
	Space2 float32 = 8
	Space3 float32 = 12
	Space4 float32 = 16
	Space6 float32 = 24
)

const (
	TitlebarHeight      float32 = 42
	RailWidth           float32 = 48
	rightRailWidth      float32 = 40
	SidebarWidth        float32 = 248
	TabBarHeight        float32 = 30
	compactIconSize     float32 = 14
	collectionRowHeight float32 = 24
	collectionIndent    float32 = 14
	railButtonSize      float32 = 36
)

type Palette = themes.Palette

func (a *App) Palette() *Palette { return &a.palette }

const studioInspectorWidth = Space6 * 11

func (a *App) studioInspectorFits(c ui.C, reserved float32) bool {
	return c.Bounds().Width-a.sideSplit.Pos-RailWidth-reserved >= studioInspectorWidth+Space6*31+Space3
}

func (a *App) MethodBadge(c ui.C, method model.Method) ui.Box {
	theme := c.Theme()
	color := a.palette.MethodColor(method)
	width := max(Space6+Space4, float32(len(method))*theme.Metrics.FontSizeS*0.7+Space2)
	return ui.Row(c).Width(width).Shrink(0).Items(ui.Center).Children(func() {
		ui.Text(c, string(method)).FillWidth().Mono().FontSize(theme.Metrics.FontSizeS).Bold().Color(color).
			Background(color.WithAlpha(0.10)).Radius(theme.Metrics.RadiusControl).PadX(Space1).Ellipsis()
	})
}

func statusDot(c ui.C, color ui.Color) {
	ui.Slot(c).Size(Space2, Space2).Radius(gfx.RadiusFull).Background(color).Shrink(0)
}
