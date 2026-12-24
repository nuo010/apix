// Package themes defines apix's light and dark appearance.
package themes

import (
	"strings"

	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	FontSizeSmall  = "small"
	FontSizeMedium = "medium"
	FontSizeLarge  = "large"

	RadiusControl = 6
	RadiusSurface = 10
	RadiusCard    = 12

	ShadowControl = gfx.ShadowXS
	ShadowCard    = gfx.ShadowSM

	FontCaption = 12
	FontAux     = 13
	FontBody    = 14
	FontTitle   = 16
	FontDisplay = 20

	WeightRegular  = gfx.WeightRegular
	WeightMedium   = gfx.WeightMedium
	WeightSemibold = gfx.WeightSemibold
)

// Mode preserves the appearance in settings saved with a layout prefix.
func Mode(value string) string {
	if _, mode, qualified := strings.Cut(value, ":"); qualified {
		value = mode
	}
	switch value {
	case "dark", "system":
		return value
	default:
		return "light"
	}
}

// FontSize normalizes a stored font-size preference to small, medium, or large.
func FontSize(value string) string {
	switch value {
	case FontSizeSmall, FontSizeLarge:
		return value
	default:
		return FontSizeMedium
	}
}

// ApplyFontSize returns theme with its typography metrics set for size.
func ApplyFontSize(theme ui.Theme, size string) ui.Theme {
	switch FontSize(size) {
	case FontSizeSmall:
		theme.Metrics.FontSizeS = 11
		theme.Metrics.FontSizeM = 12
		theme.Metrics.FontSizeL = 18
	case FontSizeLarge:
		theme.Metrics.FontSizeS = 14
		theme.Metrics.FontSizeM = 16
		theme.Metrics.FontSizeL = 22
	default:
		theme.Metrics.FontSizeS = FontCaption
		theme.Metrics.FontSizeM = FontAux
		theme.Metrics.FontSizeL = FontDisplay
	}
	return theme
}

// FontSection is the card and section title size. Viva's metrics step from body
// text (M) straight to page titles (L), so the role in between is derived from
// the chosen tier and stays put at the default one.
func FontSection(m gfx.Metrics) float32 {
	return m.FontSizeM + 3
}

type Palette struct {
	Rail, Sidebar, Surface, RailActive, TableHeader, TreeSelected, Placeholder ui.Color
	// Brand and BrandForeground paint the fixed brand mark (the {A} tile);
	// they do not follow the appearance so the mark stays recognizable.
	Brand, BrandForeground                                              ui.Color
	Get, Post, Put, Patch, Delete, Head, WS, Options, Warning           ui.Color
	CodeKey, CodeString, CodeNumber, CodeLiteral, CodePunct, CodeLineNo ui.Color
}

func (p *Palette) MethodColor(method model.Method) ui.Color {
	switch method {
	case model.MethodGet:
		return p.Get
	case model.MethodPost:
		return p.Post
	case model.MethodPut:
		return p.Put
	case model.MethodPatch:
		return p.Patch
	case model.MethodDelete:
		return p.Delete
	case "WS":
		return p.WS
	case model.MethodHead:
		return p.Head
	default:
		return p.Options
	}
}

func (p *Palette) MethodBackground(method model.Method) ui.Color {
	return p.MethodColor(method).WithAlpha(0.10)
}

func (p *Palette) StatusColor(theme *ui.Theme, code int) ui.Color {
	switch {
	case code >= 200 && code < 300:
		return theme.Success
	case code >= 300 && code < 400:
		return p.Options
	case code >= 400 && code < 500:
		return p.Warning
	default:
		return theme.Danger
	}
}
