package gui

import (
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestWorkbenchTabPaths(t *testing.T) {
	for raw, want := range map[string]string{
		"https://example.test/users?id=123":              "/users",
		"https://example.test/api/users/detail#fragment": "…/detail",
		"https://example.test/":                          "example.test",
		"{{base}}/users?token={{secret}}":                "{{base}}/users",
	} {
		if got := compactTabURL(raw); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}

func TestWorkbenchSplitterResetAndRestore(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	h.App.EnableSessionRestore()
	h.pump()
	bar := collectionLayoutHit(t, h, h.App.S.Shell.SplitLabel).Bounds
	x, y := bar.X+bar.Width/2, bar.Y+bar.Height/2
	authMust(t, h.D.Press(x, y, gfx.PointerButtonPrimary))
	authMust(t, h.D.Move(x, y+64))
	authMust(t, h.D.Release(x, y+64, gfx.PointerButtonPrimary))
	h.pump()
	ratio := h.App.mainSplit.Ratio
	if ratio <= 0.5 {
		t.Fatalf("drag did not move split: %v", ratio)
	}
	h.App.persistSession()
	h.App.mainSplit.Ratio = 0.5
	h.App.restoreSession()
	if h.App.mainSplit.Ratio != ratio {
		t.Fatal("split ratio lost on restore")
	}
	bar = collectionLayoutHit(t, h, h.App.S.Shell.SplitLabel).Bounds
	authMust(t, h.D.DoubleClick(x, bar.Y+bar.Height/2))
	h.pump()
	if h.App.mainSplit.Ratio != 0.5 {
		t.Fatalf("double click did not reset split: %v", h.App.mainSplit.Ratio)
	}
}

func TestWorkbenchParamTabOrder(t *testing.T) {
	h := newHarness(t)
	requestType(h, h.App.S.Common.Key, "id", false)
	authMust(t, h.D.Key(gfx.KeyTab, 0))
	authMust(t, h.D.Type("42"))
	authMust(t, h.D.Key(gfx.KeyTab, 0))
	authMust(t, h.D.Type("note"))
	rows := h.App.Active().Request.Params
	if len(rows) != 1 || rows[0].Key != "id" || rows[0].Value != "42" || rows[0].Description != "note" {
		t.Fatalf("tab navigation: %+v", rows)
	}
}

func TestWorkbenchSnippetResize(t *testing.T) {
	h := newHarness(t)
	studioResize(t, h, 1586, 992)
	h.click(h.App.S.Snippets.CodePanel)
	h.pump()
	bar := collectionLayoutHit(t, h, h.App.S.Snippets.Resize).Bounds
	x, y := bar.X+bar.Width/2, bar.Y+bar.Height/2
	before := collectionLayoutHit(t, h, h.App.S.Snippets.Language).Bounds.Width
	authMust(t, h.D.Press(x, y, gfx.PointerButtonPrimary))
	authMust(t, h.D.Move(x-80, y))
	authMust(t, h.D.Release(x-80, y, gfx.PointerButtonPrimary))
	h.pump()
	if after := collectionLayoutHit(t, h, h.App.S.Snippets.Language).Bounds.Width; after < before+70 {
		t.Fatalf("snippet width %v -> %v", before, after)
	}
}

func TestWorkbenchControlsAndPanelLayout(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(lang+"/"+theme, func(t *testing.T) {
				h := newHarness(t)
				settings := model.DefaultSettings()
				settings.Language, settings.Theme = lang, theme
				h.App.ApplySettings(settings)
				h.App.Active().Request.URL = "https://example.test/api/users?id=1"
				studioResize(t, h, 1440, 900)
				h.click(h.App.S.Snippets.CodePanel)
				h.pump()
				if issues := headless.CheckLayout(h.D.Snapshot()); len(issues) > 0 {
					t.Fatalf("open snippets: %v", issues)
				}
				labels := h.App.S.Request
				send := collectionLayoutHit(t, h, labels.Send).Bounds
				save := collectionLayoutHit(t, h, labels.Save).Bounds
				if send.Y != save.Y || send.Height != save.Height || send.Height != 36 {
					t.Fatalf("send/save alignment: %+v %+v", send, save)
				}
			})
		}
	}
}
