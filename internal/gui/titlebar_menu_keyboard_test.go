package gui

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestTitlebarMenuKeyboardNavigatesAndChooses(t *testing.T) {
	h := newHarness(t)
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
	authMust(t, h.D.Key(gfx.KeyEscape, 0))
	if !h.App.titlebar.bar.Open.IsZero() {
		t.Fatal("Escape did not dismiss menu")
	}
}
