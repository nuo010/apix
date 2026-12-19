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
	"github.com/vivaui/viva/gfx"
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
		PadLeft(leading + Space1).PadRight(trailing + Space1).Gap(Space2).Items(ui.Center).
		Children(func() {
			a.declareSettingsEffects(c)
			a.titlebarMenus(c.Key("menus"))
			ui.Row(c).Grow(1).MinWidth(Space4).FillHeight().MovesWindow()
			a.envSelector(c)
			if a.hasAvailableUpdate() {
				a.titlebarUpdateButton(c.Key("update"))
			}
			a.titlebarSettingsButton(c.Key("settings"))
		})
}

func (a *App) titlebarUpdateButton(c ui.C) {
	theme := c.Theme()
	label := a.S.Settings.DownloadUpdate
	tooltip := a.S.Settings.UpdateAvailable + " v" + a.settings.latest.Version
	button := ui.Row(c).Size(Space6+Space1, Space6+Space1).Shrink(0).Center().Radius(themes.RadiusControl).
		HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton}).Tooltip(tooltip).
		Hover(ui.Look{}.Background(a.palette.Sidebar.Mix(theme.Success, 0.08))).
		Pressed(ui.Look{}.Background(a.palette.Sidebar.Mix(theme.Success, 0.14))).
		Focus(ui.Look{}.Ring(2, theme.Ring))
	button.Children(func() {
		ui.Icon(c, icons.Download).Size(Space4, Space4).Color(theme.Success)
	})
	if button.Clicked() {
		c.After(a.openUpdateDialog)
	}
}

func (a *App) titlebarSettingsButton(c ui.C) {
	theme := c.Theme()
	color := theme.MutedForeground
	button := ui.Row(c).Size(Space6+Space1, Space6+Space1).Shrink(0).Center().Radius(themes.RadiusControl).
		HitWith(ui.ID(c), a.S.Settings.Title, gfx.HitOptions{Role: gfx.RoleButton, Selected: a.settings.open}).Tooltip(a.S.Settings.Title).
		Hover(ui.Look{}.Background(a.palette.Sidebar.Mix(theme.Foreground, 0.08))).
		Pressed(ui.Look{}.Background(a.palette.Sidebar.Mix(theme.Foreground, 0.14))).
		Focus(ui.Look{}.Ring(2, theme.Ring))
	if a.settings.open {
		color = theme.Primary
	}
	button.Children(func() {
		ui.Icon(c, icons.Settings).Size(Space4, Space4).Color(color)
	})
	if button.Clicked() {
		c.After(func() {
			a.commitVariableEditor()
			a.openSettings()
		})
	}
}
