package gui

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"runtime"
	"sync"

	"github.com/apix/apix/assets"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

var (
	windowIconOnce sync.Once
	windowIconVal  app.WindowIcon
)

func appWindowIcon() app.WindowIcon {
	windowIconOnce.Do(func() {
		img, err := png.Decode(bytes.NewReader(assets.IconPNG))
		if err != nil {
			return
		}
		b := img.Bounds()
		if b.Dx() == 0 || b.Dx() != b.Dy() {
			return
		}
		nrgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(nrgba, nrgba.Bounds(), img, b.Min, draw.Src)
		windowIconVal = app.WindowIcon{Size: b.Dx(), RGBA: nrgba.Pix}
	})
	return windowIconVal
}

// SystemTrayIcon returns the application icon in the format Viva's status area
// uses. The window icon is already decoded once and shared by both.
func SystemTrayIcon() app.StatusIcon {
	icon := appWindowIcon()
	return app.StatusIcon{Size: icon.Size, RGBA: icon.RGBA}
}

// windowConfig sets the window chrome on base: a custom titlebar apix paints
// itself. Owned by the titlebar PR.
func (a *App) windowConfig(base app.Config) app.Config {
	base.Icon = appWindowIcon()
	base.WindowMode = app.WindowCustomTitlebar
	base.TitlebarHeight = TitlebarHeight
	base.WindowControls = func() app.WindowControlsStyle {
		theme, s := a.theme, a.S.Titlebar
		// The titlebar is the sidebar color. The shared hover tone sits on the
		// page surface and disappears here, so these two are mixed from the bar.
		hover, pressed := windowControlFeedback(a.palette.Sidebar, theme.Foreground)
		return app.WindowControlsStyle{
			Foreground: theme.MutedForeground, Hover: hover, Pressed: pressed,
			Close: theme.Danger, CloseForeground: theme.DangerForeground,
			Minimize: s.Minimize, Maximize: s.Maximize, Restore: s.Restore, CloseName: s.Close,
		}
	}
	return base
}

// windowControlFeedback is the minimize and maximize fill. The page hover
// color is nearly the titlebar color, so the fill is mixed from the bar.
func windowControlFeedback(bar, ink ui.Color) (hover, pressed ui.Color) {
	return bar.Mix(ink, 0.14), bar.Mix(ink, 0.22)
}

// titlebarInsets uses Viva on the host and its v0.6.0 constants when previewing
// another platform. macOS reserves 70 px; Windows and Linux reserve three buttons.
func (a *App) titlebarInsets() (leading, trailing float32) {
	if a.Platform == runtime.GOOS {
		return app.TitlebarInsets()
	}
	if a.Platform == "darwin" {
		return 70, 0
	}
	return 0, 3 * app.WindowControlWidth
}

// titlebarStrip keeps content clear of native controls. Only the flexible empty
// space moves the window; Viva supplies dragging and double-click maximize/zoom.
func (a *App) titlebarStrip(c ui.C) {
	leading, trailing := a.titlebarInsets()
	ui.Row(c).FillWidth().Height(TitlebarHeight).Shrink(0).Background(a.palette.Sidebar).
		PadLeft(leading + Space4).PadRight(trailing + Space4).Gap(Space3).Items(ui.Center).
		Children(func() {
			a.titlebarBrand(c)
			ui.Row(c).Grow(1).MinWidth(Space4).FillHeight().MovesWindow()
			a.envSelector(c)
			a.declareSettingsEffects(c)
		})
}

func (a *App) titlebarBrand(c ui.C) {
	ui.Row(c).Gap(Space2).Items(ui.Center).Shrink(0).Children(func() {
		ui.Row(c).Size(Space6+Space1, Space6+Space1).Radius(themes.RadiusSurface).
			Background(a.palette.Brand).Shadow(themes.ShadowControl).
			Center().Children(func() {
			ui.Icon(c, icons.Apix).Size(Space4, Space4).Color(a.palette.BrandForeground)
		})
		ui.Text(c, a.S.Common.AppName).Weight(themes.WeightSemibold).FontSize(themes.FontTitle)
	})
}

func (a *App) titlebarThemeButton(c ui.C) {
	label, icon := a.S.Titlebar.DarkTheme, icons.Moon
	if a.Dark() {
		label, icon = a.S.Titlebar.LightTheme, icons.Sun
	}
	if ui.Button(c, label).Icon(icon).IconOnly().Ghost().Tooltip(label).Clicked() {
		c.After(a.toggleTheme)
	}
}
