package gui

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestTitlebarMenuKeyboardNavigatesAndChooses(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Theme = mode
			authMust(t, h.Svc.Settings.Save(settings))
			h.App.ApplySettings(settings)
			h.pump()
			titlebarOpenMenu(t, h, h.App.S.Titlebar.Language)
			authMust(t, h.D.Key(gfx.KeyDown, 0))
			authMust(t, h.D.Key(gfx.KeyEnter, 0))
			h.pump()
			if !h.App.titlebar.bar.Open.IsZero() || h.App.S.Lang != "en" {
				t.Fatalf("Enter did not choose English and close the menu: lang=%s open=%v focus=%v selected=%v", h.App.S.Lang, h.App.titlebar.bar.Open, h.App.titlebar.bar.Focus, h.App.titlebar.bar.Selected)
			}
			titlebarOpenMenu(t, h, h.App.S.Titlebar.Language)
			authMust(t, h.D.Key(gfx.KeyRight, 0))
			h.pump()
			if h.App.titlebar.bar.Open.IsZero() || !h.shows(h.App.S.Titlebar.DarkAppearance) {
				t.Fatal("Right arrow did not switch to theme menu")
			}
			authMust(t, h.D.Key(gfx.KeyLeft, 0))
			h.pump()
			if !h.shows(h.App.S.Settings.Chinese) || !h.shows(h.App.S.Settings.English) {
				t.Fatal("Left arrow did not return to language menu")
			}
			authMust(t, h.D.Key(gfx.KeyEscape, 0))
			if !h.App.titlebar.bar.Open.IsZero() {
				t.Fatal("Escape did not dismiss menu")
			}
			titlebarOpenMenu(t, h, h.App.S.Titlebar.Language)
			authMust(t, h.D.Key(gfx.KeyUp, 0))
			authMust(t, h.D.Key(gfx.KeyEnter, 0))
			h.pump()
			if !h.App.titlebar.bar.Open.IsZero() || h.App.S.Lang != "zh" {
				t.Fatal("Up/Enter did not wrap to and choose Chinese")
			}
		})
	}
}
