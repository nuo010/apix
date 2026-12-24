package gui

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/update"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestTitlebarKeepsPlatformInsetsClear(t *testing.T) {
	for _, platform := range []string{"darwin", "windows", "linux"} {
		for _, lang := range []string{"zh", "en"} {
			for _, width := range []int{960, 1280, 1440} {
				t.Run(fmt.Sprintf("%s/%s/%d", platform, lang, width), func(t *testing.T) {
					h := newHarness(t)
					h.App.Platform = platform
					settings := h.Svc.Settings.Get()
					settings.Language = lang
					h.App.ApplySettings(settings)
					if err := h.D.Resize(width, 800); err != nil {
						t.Fatal(err)
					}
					// Viva v0.6.0 app/window_controls_darwin.go reserves 70 px.
					// app/window_controls_viva.go reserves 3*46 = 138 px.
					leading, trailing := float32(0), float32(138)
					if platform == "darwin" {
						leading, trailing = 70, 0
					}
					if platform == runtime.GOOS {
						leading, trailing = app.TitlebarInsets()
					}
					var environmentRight float32
					for _, hit := range h.D.Snapshot().Hits {
						r := hit.Bounds
						if r.Y >= TitlebarHeight || r.Width <= 0 || r.Height <= 0 {
							continue
						}
						if r.X < leading || r.X+r.Width > float32(width)-trailing {
							t.Errorf("%q at %+v overlaps window controls (insets %g, %g)", hit.Label, r, leading, trailing)
						}
						switch hit.Label {
						case h.App.S.Collections.Collection:
							t.Error("namespace picker is still visible")
						case h.App.S.Env.SelectEnvironment:
							environmentRight = r.X + r.Width
						}
					}
					for _, hit := range h.D.Snapshot().Hits {
						if hit.Label == h.App.S.Settings.Title && hit.Role == gfx.RoleButton && hit.Bounds.Y < TitlebarHeight {
							t.Fatal("settings button remains in the titlebar")
						}
					}
					if environmentRight != float32(width)-trailing-Space1 {
						t.Errorf("environment selector is not at the right edge: ends at %g", environmentRight)
					}
					file := collectionLayoutHit(t, h, h.App.S.Titlebar.File).Bounds
					brand := gfx.Rect{X: leading + Space1, Y: (TitlebarHeight - Space6) / 2, Width: Space6, Height: Space6}
					if file.X != brand.Right()+Space2+Space1 {
						t.Errorf("file menu is not beside the app icon: menu %+v, icon %+v", file, brand)
					}
					tiles, glyph := 0, false
					for _, p := range h.D.Snapshot().Primitives {
						if p.Layer != 0 {
							continue
						}
						if p.Kind == app.RectanglePrimitive && p.Bounds.Y < TitlebarHeight && p.Color == h.App.palette.Brand {
							tiles++
							if p.Bounds != brand {
								t.Errorf("app icon is misplaced: got %+v, want %+v", p.Bounds, brand)
							}
						}
						point := p.Points[0]
						if p.Kind == app.TrianglePrimitive && p.Color == h.App.palette.BrandForeground && point.X > brand.X && point.X < brand.Right() && point.Y > brand.Y && point.Y < brand.Bottom() {
							glyph = true
						}
					}
					if tiles != 1 || !glyph {
						t.Errorf("expected one app icon with a glyph, found %d tiles and glyph=%t", tiles, glyph)
					}
					searchOpen(t, h)
				})
			}
		}
	}
}

func TestTitlebarUpdateButtonIsCompactAndOnlyShownForNewRelease(t *testing.T) {
	for _, platform := range []string{"darwin", "windows", "linux"} {
		for _, mode := range []string{"light", "dark"} {
			for _, width := range []int{960, 1440} {
				t.Run(fmt.Sprintf("%s/%s/%d", platform, mode, width), func(t *testing.T) {
					h := newHarness(t)
					h.App.Platform = platform
					settings := h.Svc.Settings.Get()
					settings.Theme = mode
					h.App.ApplySettings(settings)
					authMust(t, h.D.Resize(width, 600))
					for _, release := range []update.Release{{}, {Version: settingsVersion}, {Version: "99999.0.0"}} {
						h.App.settings.checked, h.App.settings.latest = true, release
						settingsRepaint(t, h)
						var button, environmentBounds gfx.Rect
						for _, hit := range h.D.Snapshot().Hits {
							if hit.Label == h.App.S.Settings.DownloadUpdate {
								if hit.Bounds.Y >= TitlebarHeight {
									t.Fatal("update button remains in the rail")
								}
								button = hit.Bounds
							}
							if hit.Label == h.App.S.Env.SelectEnvironment && hit.Role == gfx.RoleButton && hit.Bounds.Y < TitlebarHeight {
								environmentBounds = hit.Bounds
							}
						}
						if release.Version != "99999.0.0" {
							if button.Width != 0 {
								t.Fatal("update button shown without a newer release")
							}
							continue
						}
						_, trailing := h.App.titlebarInsets()
						if button.Width != Space6+Space1 || button.Height != Space6+Space1 || button.Right() != float32(width)-trailing-Space1 || button.X != environmentBounds.Right()+Space2 || button.Y+button.Height/2 != environmentBounds.Y+environmentBounds.Height/2 {
							t.Fatalf("update button is not compact at the right edge beside the environment: %+v, environment %+v", button, environmentBounds)
						}
						glyph := button.Inset(gfx.All((button.Width - Space4) / 2))
						painted := false
						for _, p := range h.D.Snapshot().Primitives {
							if p.Layer != 0 || p.Color != h.App.theme.Success {
								continue
							}
							if p.Kind != app.TrianglePrimitive || p.Points[0].Y >= TitlebarHeight {
								continue
							}
							for _, point := range p.Points {
								if point.X < glyph.X || point.X > glyph.Right() || point.Y < glyph.Y || point.Y > glyph.Bottom() {
									t.Fatalf("update icon exceeds 16 pixels: %+v", point)
								}
							}
							painted = true
						}
						if !painted {
							t.Fatal("small green update icon is missing")
						}
						titlebarClick(t, h, h.App.S.Settings.DownloadUpdate)
						if !h.App.settings.updateConfirm {
							t.Fatal("update button did not open update confirmation")
						}
						authMust(t, h.D.Key(gfx.KeyEscape, 0))
						if h.App.settings.updateConfirm {
							t.Fatal("Escape did not close update confirmation")
						}
					}
				})
			}
		}
	}
}

func TestTitlebarPickersOnlyShowChoices(t *testing.T) {
	h := newHarness(t)
	if err := h.App.InitializeCollectionWorkspace(); err != nil {
		t.Fatal(err)
	}
	for _, picker := range []struct {
		label string
		want  []string
	}{
		{h.App.S.Env.SelectEnvironment, []string{h.App.S.Env.DefaultName}},
	} {
		titlebarClick(t, h, picker.label)
		var got []string
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Role == gfx.RoleMenuItem && hit.Bounds.Y >= TitlebarHeight {
				got = append(got, hit.Label)
			}
		}
		if !slices.Equal(got, picker.want) {
			t.Fatalf("%q showed %q, want %q", picker.label, got, picker.want)
		}
		collectionsOption(h, picker.want[len(picker.want)-1])
	}
}

func TestRailNavigationShowsPages(t *testing.T) {
	h := newHarness(t)
	for _, p := range []MainPage{PageHistory, PageWorkbench} {
		label := h.App.S.Shell.APIs
		if p == PageHistory {
			label = h.App.S.Shell.History
		}
		h.click(label)
		if h.App.Main != p {
			t.Fatalf("Main = %v, want %v", h.App.Main, p)
		}
		text := h.App.S.Request.Send
		switch p {
		case PageHistory:
			text = h.App.S.History.Empty
		}
		found := false
		for _, label := range h.D.Snapshot().Labels {
			if label.Bounds.Y >= TitlebarHeight && label.Value == text {
				found = true
			}
		}
		if !found {
			t.Errorf("page %v did not show %q below titlebar", p, text)
		}
	}
}

func TestTitlebarWindowControlsFollowThemeAndLanguage(t *testing.T) {
	h := newHarness(t)
	config := h.App.windowConfig(app.Config{})
	if config.WindowMode != app.WindowCustomTitlebar || config.TitlebarHeight != TitlebarHeight || config.WindowControls == nil {
		t.Fatal("custom titlebar configuration is incomplete")
	}
	if config.Icon.Size != 1024 || len(config.Icon.RGBA) != 1024*1024*4 {
		t.Fatalf("window icon = %dx%d (%d bytes), want 1024x1024 RGBA", config.Icon.Size, config.Icon.Size, len(config.Icon.RGBA))
	}
	settings := h.Svc.Settings.Get()
	settings.Theme, settings.Language = "light", "zh"
	h.App.ApplySettings(settings)
	light := config.WindowControls()
	if light.Minimize != "最小化" || light.Maximize != "最大化" || light.Restore != "还原" || light.CloseName != "关闭" {
		t.Fatalf("window controls are not Chinese: %+v", light)
	}
	settings.Theme, settings.Language = "dark", "en"
	h.App.ApplySettings(settings)
	dark := config.WindowControls()
	if light.Foreground == dark.Foreground {
		t.Fatal("window control foreground did not follow theme change")
	}
	hover, pressed := windowControlFeedback(h.App.palette.Sidebar, h.App.theme.Foreground)
	if dark.Foreground != h.App.theme.MutedForeground || dark.Hover != hover || dark.Pressed != pressed ||
		dark.Close != h.App.theme.Danger || dark.CloseForeground != h.App.theme.DangerForeground {
		t.Fatal("window control style does not use current theme")
	}
	if dark.Hover == h.App.theme.Hover || dark.Hover == h.App.palette.Sidebar {
		t.Fatal("minimize and maximize hover matches the titlebar")
	}
	if dark.Minimize != "Minimize" || dark.Maximize != "Maximize" || dark.Restore != "Restore" || dark.CloseName != "Close" {
		t.Fatalf("window controls did not follow English switch: %+v", dark)
	}
}

func TestRailOmitsThemeToggleAndNewRequestAfterHistory(t *testing.T) {
	h := newHarness(t)
	for _, mode := range []string{"light", "dark"} {
		settings := h.Svc.Settings.Get()
		settings.Theme = mode
		h.App.ApplySettings(settings)
		settingsRepaint(t, h)
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Bounds.X < RailWidth && hit.Bounds.Y >= TitlebarHeight &&
				(hit.Label == h.App.S.Titlebar.DarkTheme || hit.Label == h.App.S.Titlebar.LightTheme) {
				t.Fatal("theme toggle is still visible in the rail")
			}
		}
	}
	h.click(h.App.S.Shell.History)
	h.click(h.App.S.Shell.APIs)
	h.click(h.App.S.Tabs.New)
	if h.App.Main != PageWorkbench || h.App.Section != SectionAPIs || len(h.App.Tabs()) != 2 || h.App.Active() != h.App.Tabs()[1] {
		t.Fatal("new-request button did not open a new workbench tab")
	}
}

// titlebarClick selects a control in the window strip.
func titlebarClick(t *testing.T, h *harness, label string) {
	t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		r := hit.Bounds
		if hit.Label == label && r.Y < TitlebarHeight && r.Width > 0 && r.Height > 0 {
			if err := h.D.Click(r.X+r.Width/2, r.Y+r.Height/2); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no titlebar hit %q; have %q", label, h.hitLabels())
}

func BenchmarkTitlebarPaint(b *testing.B) {
	a := New(fake.New())
	page := ui.NewPage(ui.PageConfig{View: a.titlebarStrip, Theme: &a.theme})
	d, err := app.NewDriver(ui.Configure(page, app.Config{Width: 1280, Height: 800}), nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(d.Close)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := d.Resize(1280+i%2, 800); err != nil {
			b.Fatal(err)
		}
	}
}
