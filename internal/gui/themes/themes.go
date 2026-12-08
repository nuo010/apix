// Package themes defines apix's light and dark appearance.
package themes

import (
	"strings"

	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/ui"
)

const (
	FontSizeSmall  = "small"
	FontSizeMedium = "medium"
	FontSizeLarge  = "large"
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
		theme.Metrics.FontSizeS = 10
		theme.Metrics.FontSizeM = 11
		theme.Metrics.FontSizeL = 16
	case FontSizeLarge:
		theme.Metrics.FontSizeS = 13
		theme.Metrics.FontSizeM = 15
		theme.Metrics.FontSizeL = 22
	default:
		theme.Metrics.FontSizeS = 12
		theme.Metrics.FontSizeM = 13
		theme.Metrics.FontSizeL = 18
	}
	return theme
}

type Palette struct {
	Rail, Sidebar, Surface, RailActive, TableHeader ui.Color
	// Brand and BrandForeground paint the fixed brand mark (the {A} tile);
	// they do not follow the appearance so the mark stays recognizable.
	Brand, BrandForeground                                              ui.Color
	Get, Post, Put, Patch, Delete, Head, Options, Warning               ui.Color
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
	case model.MethodHead:
		return p.Head
	default:
		return p.Options
	}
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
