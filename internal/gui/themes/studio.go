package themes

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func Resolve(dark bool) (ui.Theme, Palette) {
	theme := ui.LightTheme()
	palette := Palette{}
	if dark {
		theme = ui.DarkTheme()
	}
	theme.Metrics = ApplyFontSize(ui.Theme{Metrics: theme.Metrics.WithDensity(gfx.DensityCompact)}, FontSizeMedium).Metrics
	theme.Metrics.RadiusSurface = RadiusSurface
	theme.Metrics.RadiusControl = RadiusControl
	if dark {
		theme.Background = ui.RGB(15, 22, 32)
		theme.Card = ui.RGB(29, 39, 53)
		theme.CardElevated = ui.RGB(36, 48, 64)
		theme.Popover = ui.RGB(36, 48, 64)
		theme.Foreground = ui.RGB(234, 240, 249)
		theme.Primary = ui.RGB(96, 165, 250)
		theme.PrimaryForeground = ui.RGB(12, 20, 33)
		theme.MutedForeground = ui.RGB(158, 174, 196)
		theme.Accent = ui.RGB(29, 52, 86)
		theme.AccentForeground = theme.Foreground
		theme.Border = ui.RGB(48, 62, 81)
		theme.Input = ui.RGB(72, 89, 115)
		theme.Muted = ui.RGB(24, 33, 46)
		theme.Hover = ui.RGB(37, 49, 67)
		theme.Secondary = ui.RGB(49, 62, 82)
		theme.Selection = theme.Primary.WithAlpha(0.28)
		theme.Success = ui.RGB(72, 222, 162)
		theme.Danger = ui.RGB(255, 143, 143)
		theme.DangerForeground = ui.RGB(12, 20, 33)
		palette.Rail = ui.RGB(11, 17, 25)
		palette.Sidebar = ui.RGB(24, 31, 43)
		palette.RailActive = ui.RGB(29, 52, 86)
		palette.TableHeader = ui.RGB(37, 49, 66)
		palette.TreeSelected = ui.RGB(30, 49, 72)
		palette.Post = ui.RGB(251, 170, 92)
		palette.Put = ui.RGB(135, 187, 255)
		palette.Patch = ui.RGB(102, 230, 210)
		palette.Delete = ui.RGB(255, 143, 143)
		palette.Head = ui.RGB(175, 186, 212)
		palette.WS = ui.RGB(200, 171, 255)
		palette.Placeholder = ui.RGB(132, 149, 173)
		palette.Warning = ui.RGB(245, 198, 76)
		palette.CodeKey = ui.RGB(255, 148, 134)
		palette.CodeString = ui.RGB(126, 186, 255)
		palette.CodeNumber = ui.RGB(94, 218, 224)
		palette.CodeLiteral = ui.RGB(204, 174, 255)
		palette.CodePunct = ui.RGB(214, 192, 140)
		palette.CodeLineNo = ui.RGB(130, 146, 170)
	} else {
		theme.Background = ui.RGB(249, 250, 252)
		theme.Card = ui.RGB(255, 255, 255)
		theme.CardElevated = ui.RGB(255, 255, 255)
		theme.Popover = ui.RGB(255, 255, 255)
		theme.Foreground = ui.RGB(26, 35, 52)
		theme.Primary = ui.RGB(31, 88, 214)
		theme.PrimaryForeground = ui.RGB(255, 255, 255)
		theme.MutedForeground = ui.RGB(82, 96, 116)
		theme.Accent = ui.RGB(224, 235, 255)
		theme.AccentForeground = ui.RGB(20, 48, 96)
		theme.Border = ui.RGB(190, 200, 212)
		theme.Input = ui.RGB(212, 220, 230)
		theme.Muted = ui.RGB(238, 241, 245)
		theme.Hover = ui.RGB(230, 237, 247)
		theme.Secondary = ui.RGB(213, 222, 235)
		theme.Selection = theme.Primary.WithAlpha(0.20)
		theme.Success = ui.RGB(12, 106, 53)
		theme.Danger = ui.RGB(183, 28, 28)
		theme.DangerForeground = ui.RGB(255, 255, 255)
		// The rail sits one step darker than the sidebar, as in dark mode, so the
		// two columns read as separate zones instead of one flat sheet.
		palette.Rail = ui.RGB(222, 229, 239)
		palette.Sidebar = ui.RGB(230, 235, 242)
		palette.RailActive = ui.RGB(224, 235, 255)
		palette.TableHeader = ui.RGB(241, 244, 248)
		palette.TreeSelected = ui.RGB(229, 238, 250)
		palette.Post = ui.RGB(162, 66, 7)
		palette.Put = ui.RGB(28, 86, 206)
		palette.Patch = ui.RGB(10, 103, 98)
		palette.Delete = ui.RGB(183, 28, 28)
		palette.Head = ui.RGB(79, 88, 122)
		palette.WS = ui.RGB(107, 49, 190)
		palette.Placeholder = ui.RGB(95, 105, 121)
		palette.Warning = ui.RGB(146, 78, 4)
		palette.CodeKey = ui.RGB(168, 36, 46)
		palette.CodeString = ui.RGB(20, 82, 184)
		palette.CodeNumber = ui.RGB(11, 108, 100)
		palette.CodeLiteral = ui.RGB(109, 40, 217)
		palette.CodePunct = ui.RGB(71, 85, 105)
		palette.CodeLineNo = ui.RGB(100, 116, 139)
	}
	theme.Ring = theme.Primary
	theme.CardForeground = theme.Foreground
	theme.PopoverForeground = theme.Foreground
	theme.SecondaryForeground = theme.Foreground
	theme.SelectionForeground = theme.Foreground
	palette.Get = theme.Success
	palette.Options = theme.MutedForeground
	palette.Surface = theme.Background
	palette.Brand = ui.RGB(31, 88, 214)
	palette.BrandForeground = ui.RGB(255, 255, 255)
	return theme, palette
}
