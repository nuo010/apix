package gui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/update"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func titlebarOpenMenu(t *testing.T, h *harness, label string) {
	t.Helper()
	titlebarClick(t, h, label)
}

func titlebarChooseMenu(t *testing.T, h *harness, label string) {
	t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role == gfx.RoleMenuItem && hit.Label == label {
			b := hit.Bounds
			authMust(t, h.D.Click(b.X+b.Width/2, b.Y+b.Height/2))
			return
		}
	}
	t.Fatalf("no menu item %q; have %q", label, h.hitLabels())
}

func TestTitlebarMenusKeepCompactGeometryAndRemoveRule(t *testing.T) {
	for _, platform := range []string{"darwin", "windows", "linux"} {
		for _, lang := range []string{"zh", "en"} {
			for _, mode := range []string{"light", "dark"} {
				for _, width := range []int{960, 1440} {
					t.Run(fmt.Sprintf("%s/%s/%s/%d", platform, lang, mode, width), func(t *testing.T) {
						h := newHarness(t)
						h.App.Platform = platform
						settings := h.Svc.Settings.Get()
						settings.Language, settings.Theme, settings.FontSize = lang, mode, "large"
						h.App.ApplySettings(settings)
						authMust(t, h.D.Resize(width, 600))
						s := &h.App.S.Titlebar
						leading, trailing := h.App.titlebarInsets()
						last := leading
						var first gfx.Rect
						for _, label := range []string{s.File, s.Language, s.Theme, s.Settings, s.Help, s.About} {
							var hit gfx.Hit
							for _, candidate := range h.D.Snapshot().Hits {
								if candidate.Label == label && candidate.Bounds.Y < TitlebarHeight {
									hit = candidate
									break
								}
							}
							b := hit.Bounds
							if first.Width == 0 {
								first = b
							}
							if b.X < last || b.Y < 0 || b.Height <= 0 || b.Y+b.Height > TitlebarHeight || b.Width < Space6 || b.X+b.Width > float32(width)-trailing {
								t.Fatalf("menu %s overlaps or clips: %+v", label, b)
							}
							last = b.X + b.Width
						}
						env := collectionLayoutHit(t, h, h.App.S.Env.SelectEnvironment).Bounds
						if env.X < last+Space4 || env.X+env.Width > float32(width)-trailing {
							t.Fatalf("environment selector crowds menus: %+v after %g", env, last)
						}
						if env.Height != first.Height || env.Y != first.Y {
							t.Fatalf("environment and menu triggers are not aligned: env=%+v menu=%+v", env, first)
						}
						root := gfx.Rect{X: first.X - Space1, Y: first.Y - Space1, Width: last - first.X + 2*Space1, Height: TitlebarHeight - Space1}
						blended, fill := false, false
						for _, p := range h.D.Snapshot().Primitives {
							if p.Kind != app.RectanglePrimitive || p.Layer != 0 {
								continue
							}
							// The group's outline is blended into its fill, so the outer
							// rectangle matches the interior instead of a border colour.
							if p.Bounds == root && p.Color == h.App.palette.Sidebar.Mix(h.App.theme.Foreground, 0.02) {
								blended = true
							}
							if p.Bounds == root.Inset(gfx.All(1)) && p.Color == h.App.palette.Sidebar.Mix(h.App.theme.Foreground, 0.02) {
								fill = true
							}
						}
						if !blended || !fill {
							t.Fatalf("menu border is not blended into the fill: outer=%t fill=%t", blended, fill)
						}
						for _, painted := range h.D.Snapshot().Labels {
							if painted.Value == h.App.S.Common.AppName && painted.Bounds.Y < TitlebarHeight {
								t.Fatal("app name remains visible in the titlebar")
							}
						}
						if h.shows("插件") || h.shows("Plugins") {
							t.Fatal("plugins entry remains visible")
						}
						for _, label := range []string{s.File, s.Language, s.Theme, s.Settings, s.Help, s.About} {
							count := 0
							for _, painted := range h.D.Snapshot().Labels {
								if painted.Value == label && painted.Bounds.Y < TitlebarHeight && painted.Color == h.App.theme.Foreground {
									if painted.FontSize != 13 {
										t.Fatalf("menu %s has oversized text: %g", label, painted.FontSize)
									}
									count++
								}
							}
							if count != 1 {
								t.Fatalf("menu %s should have one readable label, got %d", label, count)
							}
						}
						var surface gfx.Color
						for _, p := range h.D.Snapshot().Primitives {
							if p.Layer == 0 && p.Bounds == root && p.Kind == app.ShadowPrimitive && p.Color.Alpha > 0 {
								t.Fatal("menu surface still has a shadow")
							}
							if p.Kind == app.RectanglePrimitive && p.Layer == 0 && p.Color.Alpha > 0 && p.Bounds.X <= first.X+first.Width/2 && p.Bounds.Right() >= first.X+first.Width/2 && p.Bounds.Y <= first.Y+Space1 && p.Bounds.Bottom() >= first.Y+Space1 {
								surface = p.Color
							}
							b := p.Bounds
							if p.Color == h.App.theme.Border && b.Y == TitlebarHeight && b.Height == 1 && (b.X == 0 || b.X+b.Width == float32(width)) {
								t.Fatalf("titlebar divider still crosses rail: %+v", b)
							}
						}
						if surface != h.App.palette.Sidebar.Mix(h.App.theme.Foreground, 0.02) {
							t.Fatalf("menu background is covered by another surface: %+v", surface)
						}
					})
				}
			}
		}
	}
}

func TestTitlebarMenuSurfaceMatchesEnvironmentAtDisplayScales(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, scale := range []float32{1, 1.25, 1.5, 1.75, 2} {
			t.Run(fmt.Sprintf("%s/%g", mode, scale), func(t *testing.T) {
				svc := fake.New()
				settings := svc.Settings.Get()
				settings.Theme = mode
				authMust(t, svc.Settings.Save(settings))
				a := New(svc)
				canvas := &gfx.Canvas{}
				canvas.SetPixelScale(scale)
				page := ui.NewPage(ui.PageConfig{View: a.Page, Theme: &a.theme})
				d, err := app.NewDriver(ui.Configure(page, app.Config{Width: 1280, Height: 800}), canvas)
				authMust(t, err)
				t.Cleanup(d.Close)
				snapshot := d.Snapshot()
				for _, label := range []string{a.S.Titlebar.File, a.S.Env.SelectEnvironment} {
					var bounds gfx.Rect
					for _, hit := range snapshot.Hits {
						if hit.Label == label && hit.Bounds.Y < TitlebarHeight {
							bounds = hit.Bounds
							break
						}
					}
					if bounds.Width == 0 {
						t.Fatalf("missing titlebar control %s", label)
					}
					x, y := bounds.X+Space1, bounds.Y+bounds.Height/2
					var surface gfx.Color
					for _, p := range snapshot.Primitives {
						if p.Kind == app.RectanglePrimitive && p.Layer == 0 && p.Color.Alpha > 0 && p.Bounds.X <= x && p.Bounds.Right() >= x && p.Bounds.Y <= y && p.Bounds.Bottom() >= y {
							surface = p.Color
						}
					}
					if surface != a.palette.Sidebar.Mix(a.theme.Foreground, 0.02) {
						t.Fatalf("%s has the wrong background at scale %g: %+v", label, scale, surface)
					}
				}
				h := &harness{t: t, App: a, Svc: svc, D: d}
				trigger := collectionLayoutHit(t, h, a.S.Titlebar.Theme)
				x, y := trigger.Bounds.X+Space1, trigger.Bounds.Y+trigger.Bounds.Height/2
				assertFeedback := func(want gfx.Color) {
					t.Helper()
					var surface gfx.Color
					for _, p := range d.Snapshot().Primitives {
						if p.Kind == app.RectanglePrimitive && p.Layer == 0 && p.Color.Alpha > 0 && p.Bounds.X <= x && p.Bounds.Right() >= x && p.Bounds.Y <= y && p.Bounds.Bottom() >= y {
							surface = p.Color
						}
					}
					if surface != want {
						t.Fatalf("menu feedback differs at scale %g: got %+v, want %+v", scale, surface, want)
					}
				}
				authMust(t, d.Move(trigger.Bounds.X+trigger.Bounds.Width/2, y))
				assertFeedback(a.palette.Sidebar.Mix(a.theme.Foreground, 0.02).Mix(a.theme.Primary, 0.04))
				titlebarOpenMenu(t, h, a.S.Titlebar.Theme)
				authMust(t, d.Advance(time.Second))
				assertFeedback(a.palette.Sidebar.Mix(a.theme.Primary, 0.08))
				if hit := collectionLayoutHit(t, h, a.S.Titlebar.DarkAppearance); hit.Layer == 0 || hit.Bounds.Y < TitlebarHeight {
					t.Fatalf("popup lost its layer at scale %g: %+v", scale, hit)
				}
				authMust(t, d.Key(gfx.KeyEscape, 0))
				if !a.titlebar.bar.Open.IsZero() {
					t.Fatalf("Escape left the scaled menu open at scale %g", scale)
				}
			})
		}
	}
}

func TestTitlebarMenuPixelsMatchEnvironmentAtDisplayScales(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, scale := range []float64{1, 1.25, 1.5, 1.75, 2} {
			t.Run(fmt.Sprintf("%s/%g", mode, scale), func(t *testing.T) {
				svc := fake.New()
				settings := svc.Settings.Get()
				settings.Theme = mode
				authMust(t, svc.Settings.Save(settings))
				a := New(svc)
				session, err := headless.Open(a.Config(), nil, headless.Options{Scale: scale})
				authMust(t, err)
				t.Cleanup(session.Close)
				picture, err := session.Image()
				if errors.Is(err, headless.ErrNoRenderer) {
					t.Skip("pixel rendering requires vivahead on macOS")
				}
				authMust(t, err)
				var colors [2][4]uint32
				for index, label := range []string{a.S.Titlebar.File, a.S.Env.SelectEnvironment} {
					var bounds gfx.Rect
					for _, hit := range session.Driver().Snapshot().Hits {
						if hit.Label == label && hit.Bounds.Y < TitlebarHeight {
							bounds = hit.Bounds
							break
						}
					}
					if bounds.Width == 0 {
						t.Fatalf("missing titlebar control %s", label)
					}
					x, y := int(float64(bounds.X+Space1)*scale), int(float64(bounds.Y+bounds.Height/2)*scale)
					r, g, b, alpha := picture.At(x, y).RGBA()
					colors[index] = [4]uint32{r, g, b, alpha}
				}
				if colors[0] != colors[1] {
					t.Fatalf("rendered menu and environment colors differ: %v versus %v", colors[0], colors[1])
				}
			})
		}
	}
}

func TestTitlebarMenusSwitchCloseAndKeepEnvironmentExclusive(t *testing.T) {
	h := newHarness(t)
	authMust(t, h.App.InitializeCollectionWorkspace())
	h.pump()
	s := &h.App.S.Titlebar
	titlebarOpenMenu(t, h, s.File)
	if h.App.titlebar.bar.Open.IsZero() {
		t.Fatal("file menu did not open")
	}
	previous := h.App.titlebar.bar.Open
	titlebarOpenMenu(t, h, s.Theme)
	if h.App.titlebar.bar.Open.IsZero() || h.App.titlebar.bar.Open == previous {
		t.Fatalf("switching triggers did not replace the menu: old %v new %v focus %v", previous, h.App.titlebar.bar.Open, h.App.titlebar.bar.Focus)
	}
	authMust(t, h.D.Key(gfx.KeyEscape, 0))
	if !h.App.titlebar.bar.Open.IsZero() {
		t.Fatal("Escape left menu open")
	}
	titlebarOpenMenu(t, h, s.Language)
	titlebarClick(t, h, h.App.S.Env.SelectEnvironment)
	if !h.App.titlebar.bar.Open.IsZero() || !h.App.env.picker {
		t.Fatal("environment picker is not exclusive")
	}
	authMust(t, h.D.Key(gfx.KeyEscape, 0))
	titlebarOpenMenu(t, h, s.Theme)
	if h.App.env.picker || h.App.titlebar.bar.Open.IsZero() {
		t.Fatal("titlebar menu left environment picker open")
	}
	titlebarOpenMenu(t, h, s.Theme)
	if !h.App.titlebar.bar.Open.IsZero() {
		t.Fatal("clicking active trigger did not close menu")
	}
}

func TestTitlebarMenuHoverAndOpenKeepPopupReadable(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Theme = mode
			h.App.ApplySettings(settings)
			h.pump()
			trigger := collectionLayoutHit(t, h, h.App.S.Titlebar.Theme)
			authMust(t, h.D.Move(trigger.Bounds.X+trigger.Bounds.Width/2, trigger.Bounds.Y+trigger.Bounds.Height/2))
			assertFill := func(color gfx.Color) {
				t.Helper()
				for _, p := range h.D.Snapshot().Primitives {
					if p.Kind == app.RectanglePrimitive && p.Bounds == trigger.Bounds && p.Color == color && p.Radius == h.App.theme.Metrics.RadiusControl {
						return
					}
				}
				t.Fatalf("menu feedback is missing: %+v", color)
			}
			assertFill(h.App.palette.Sidebar.Mix(h.App.theme.Foreground, 0.02).Mix(h.App.theme.Primary, 0.04))
			titlebarOpenMenu(t, h, h.App.S.Titlebar.Theme)
			authMust(t, h.D.Advance(time.Second))
			assertFill(h.App.palette.Sidebar.Mix(h.App.theme.Primary, 0.08))
			hit := collectionLayoutHit(t, h, h.App.S.Titlebar.DarkAppearance)
			if hit.Layer == 0 || hit.Bounds.Y < TitlebarHeight {
				t.Fatalf("menu popup lost its layer: %+v", hit)
			}
			readable, surface := false, false
			for _, label := range h.D.Snapshot().Labels {
				if label.Value == hit.Label && label.Layer == hit.Layer && label.Color == h.App.theme.Foreground {
					readable = true
				}
			}
			for _, p := range h.D.Snapshot().Primitives {
				if p.Kind == app.RectanglePrimitive && p.Layer == hit.Layer && p.Color.Alpha > 0 && p.Bounds.X <= hit.Bounds.X+hit.Bounds.Width/2 && p.Bounds.Right() >= hit.Bounds.X+hit.Bounds.Width/2 && p.Bounds.Y <= hit.Bounds.Y+hit.Bounds.Height/2 && p.Bounds.Bottom() >= hit.Bounds.Y+hit.Bounds.Height/2 {
					surface = true
				}
			}
			if !readable || !surface {
				t.Fatalf("menu popup lost its text or surface: readable=%t surface=%t", readable, surface)
			}
		})
	}
}

func titlebarPopupHit(t *testing.T, h *harness, label string) gfx.Hit {
	t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role == gfx.RoleMenuItem && hit.Label == label && hit.Bounds.Y >= TitlebarHeight {
			return hit
		}
	}
	t.Fatalf("no popup row %q; have %q", label, h.hitLabels())
	return gfx.Hit{}
}

func titlebarPopupText(t *testing.T, h *harness, layer uint16, label string) app.Label {
	t.Helper()
	for _, painted := range h.D.Snapshot().Labels {
		if painted.Layer == layer && painted.Value == label {
			return painted
		}
	}
	t.Fatalf("no popup text %q on layer %d", label, layer)
	return app.Label{}
}

func titlebarPopupPanelWidth(t *testing.T, h *harness, layer uint16) float32 {
	t.Helper()
	best, width := float32(0), float32(0)
	for _, p := range h.D.Snapshot().Primitives {
		if p.Kind == app.RectanglePrimitive && p.Layer == layer && p.Bounds.Y >= TitlebarHeight-Space1 {
			if area := p.Bounds.Width * p.Bounds.Height; area > best {
				best, width = area, p.Bounds.Width
			}
		}
	}
	if width == 0 {
		t.Fatal("no popup panel rectangle found")
	}
	return width
}

func TestTitlebarPopupBlendsBorderAndShrinksToContent(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Theme = mode
			h.App.ApplySettings(settings)
			h.pump()
			s := &h.App.S.Titlebar
			assertNoBorder := func(layer uint16) {
				t.Helper()
				for _, p := range h.D.Snapshot().Primitives {
					if p.Kind == app.RectanglePrimitive && p.Layer == layer && p.Color == h.App.theme.Border &&
						p.Bounds.Height > Space1/2 && p.Bounds.Width > Space4 {
						t.Fatal("popup still paints a full-size border rectangle")
					}
				}
			}

			// A plain action menu shrinks from Viva's 144px floor to a snug box and
			// blends its border into the fill, removing the blank on both sides.
			titlebarOpenMenu(t, h, s.Settings)
			hit := titlebarPopupHit(t, h, s.GeneralSettings)
			if width := titlebarPopupPanelWidth(t, h, hit.Layer); width >= Space6*6-1 {
				t.Fatalf("plain popup was not trimmed below the 144px floor: %g", width)
			}
			if hit.Bounds.Width >= Space6*5 {
				t.Fatalf("plain row was not trimmed: %g", hit.Bounds.Width)
			}
			text := titlebarPopupText(t, h, hit.Layer, s.GeneralSettings)
			// The label's snapshot box width is layout padding, not ink, so only check
			// the centring shifted it inward from the row's flush-left origin.
			if text.Bounds.X <= hit.Bounds.X {
				t.Fatalf("plain label was not centred in its snug row: text=%+v row=%+v", text.Bounds, hit.Bounds)
			}
			assertNoBorder(hit.Layer)
			authMust(t, h.D.Key(gfx.KeyEscape, 0))

			// A radio menu shrinks too, but its label stays beside the left-hand marker.
			titlebarOpenMenu(t, h, s.Theme)
			hit = titlebarPopupHit(t, h, s.DarkAppearance)
			if width := titlebarPopupPanelWidth(t, h, hit.Layer); width >= Space6*6-1 {
				t.Fatalf("radio popup was not trimmed below the 144px floor: %g", width)
			}
			text = titlebarPopupText(t, h, hit.Layer, s.DarkAppearance)
			if text.Bounds.X > hit.Bounds.X+Space6*2 {
				t.Fatalf("radio row label drifted from its marker: text=%+v row=%+v", text.Bounds, hit.Bounds)
			}
			assertNoBorder(hit.Layer)
		})
	}
}

func TestTitlebarPopupHidesShortcuts(t *testing.T) {
	h := newHarness(t)
	s := &h.App.S.Titlebar
	for _, trigger := range []string{s.File, s.Settings} {
		titlebarOpenMenu(t, h, trigger)
		var layer uint16
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Role == gfx.RoleMenuItem && hit.Bounds.Y >= TitlebarHeight {
				layer = hit.Layer
				break
			}
		}
		for _, painted := range h.D.Snapshot().Labels {
			if painted.Layer == layer && (strings.Contains(painted.Value, "⌘") || strings.Contains(painted.Value, "Ctrl+")) {
				t.Fatalf("shortcut %q is still shown in the %s popup", painted.Value, trigger)
			}
		}
		authMust(t, h.D.Key(gfx.KeyEscape, 0))
	}
}

func TestTitlebarLanguageAndThemePersistExplicitChoices(t *testing.T) {
	h := newHarness(t)
	titlebarOpenMenu(t, h, h.App.S.Titlebar.Language)
	titlebarChooseMenu(t, h, h.App.S.Settings.English)
	if h.App.S.Lang != "en" || h.Svc.Settings.Get().Language != "en" {
		t.Fatal("language menu did not persist/apply English")
	}
	for _, mode := range []string{"dark", "light", "system"} {
		titlebarOpenMenu(t, h, h.App.S.Titlebar.Theme)
		label := h.App.S.Settings.System
		if mode == "dark" {
			label = h.App.S.Titlebar.DarkAppearance
		}
		if mode == "light" {
			label = h.App.S.Titlebar.LightAppearance
		}
		titlebarChooseMenu(t, h, label)
		if h.App.themeMode != mode || h.Svc.Settings.Get().Theme != mode {
			t.Fatalf("did not persist/apply %s", mode)
		}
		titlebarOpenMenu(t, h, h.App.S.Titlebar.Theme)
		found := false
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Label == label && hit.Role == gfx.RoleMenuItem && (hit.Checked || hit.Selected) {
				found = true
			}
		}
		if !found {
			t.Fatalf("no selected marker for %s", mode)
		}
		authMust(t, h.D.Key(gfx.KeyEscape, 0))
	}
	titlebarOpenMenu(t, h, h.App.S.Titlebar.Language)
	titlebarChooseMenu(t, h, h.App.S.Settings.Chinese)
	if h.App.S.Lang != "zh" || h.Svc.Settings.Get().Language != "zh" {
		t.Fatal("Chinese selection did not persist")
	}
}

func TestTitlebarSettingsAboutAndLogsReuseExistingPages(t *testing.T) {
	h := newHarness(t)
	for _, entry := range []struct {
		label   string
		section studioSettingsSection
	}{
		{h.App.S.Titlebar.GeneralSettings, studioGeneral},
		{h.App.S.Titlebar.RequestSettings, studioRequests},
		{h.App.S.Titlebar.ResponseSettings, studioResponses},
		{h.App.S.Titlebar.DataSettings, studioData},
		{h.App.S.Titlebar.IntegrationSettings, studioIntegrations},
	} {
		titlebarOpenMenu(t, h, h.App.S.Titlebar.Settings)
		titlebarChooseMenu(t, h, entry.label)
		if !h.App.settings.open || h.App.settings.section != entry.section || h.App.Main != PageWorkbench {
			t.Fatalf("wrong settings section for %s", entry.label)
		}
		authMust(t, h.D.Key(gfx.KeyEscape, 0))
	}
	titlebarOpenMenu(t, h, h.App.S.Titlebar.About)
	titlebarChooseMenu(t, h, h.App.S.Titlebar.AboutApp)
	if !h.App.settings.open || h.App.settings.section != studioAbout || !h.shows(settingsVersion) {
		t.Fatal("about did not show build info")
	}
	authMust(t, h.D.Key(gfx.KeyEscape, 0))
	titlebarOpenMenu(t, h, h.App.S.Titlebar.File)
	titlebarChooseMenu(t, h, h.App.S.Titlebar.Logs)
	if h.App.Main != PageHistory || h.App.p1.historyTab != historyTabNetLog || !h.shows(h.App.S.P1.NetLogFilter) {
		t.Fatal("logs did not open network log")
	}
}

func TestTitlebarHelpShowsUpdateOutcomesAndChangelog(t *testing.T) {
	for _, checkErr := range []error{nil, errors.New("offline fixture")} {
		h := newHarness(t)
		h.App.settings.check = func(context.Context) (update.Release, error) {
			return update.Release{Version: settingsVersion}, checkErr
		}
		titlebarOpenMenu(t, h, h.App.S.Titlebar.Help)
		titlebarChooseMenu(t, h, h.App.S.Settings.CheckUpdates)
		h.waitFor("manual check", func() bool { return h.App.settings.checked })
		want := h.App.S.Settings.UpToDate
		if checkErr != nil {
			want = checkErr.Error()
		}
		if !h.App.settings.open || h.App.settings.section != studioAbout || !h.shows(want) {
			t.Fatalf("update result not visible: %s", want)
		}
		authMust(t, h.D.Key(gfx.KeyEscape, 0))
		titlebarOpenMenu(t, h, h.App.S.Titlebar.Help)
		titlebarChooseMenu(t, h, h.App.S.Titlebar.Changelog)
		url, ok := h.D.LastOpenedURL()
		if !ok || url != strings.TrimSuffix(update.Feed, "/update.json")+"/changelog.html" {
			t.Fatalf("changelog URL = %q", url)
		}
	}
}

func TestTitlebarQuitUsesApplicationCallbackAndKeyboard(t *testing.T) {
	h := newHarness(t)
	quits := 0
	h.App.ConfigureUpdates(func() { quits++ }, false)
	titlebarOpenMenu(t, h, h.App.S.Titlebar.File)
	titlebarChooseMenu(t, h, h.App.S.Titlebar.Quit)
	if quits != 1 {
		t.Fatal("quit menu did not invoke application callback")
	}
	_, err := h.D.Shortcut('q')
	authMust(t, err)
	if quits != 2 {
		t.Fatal("quit shortcut did not invoke application callback")
	}
}

func TestTitlebarEmptyExportsAreExplicitlyDisabled(t *testing.T) {
	h := newHarness(t)
	titlebarOpenMenu(t, h, h.App.S.Titlebar.File)
	for _, label := range []string{h.App.S.Titlebar.ExportAllCollections, h.App.S.Titlebar.ExportAllEnvironments, h.App.S.Titlebar.Quit} {
		hit := collectionLayoutHit(t, h, label)
		if !hit.Disabled {
			t.Fatalf("%s should be disabled", label)
		}
	}
}

func TestTitlebarSettingsSaveFailureDoesNotApplyLanguage(t *testing.T) {
	svc := fake.New()
	svc.Settings = &settingsSaveFailure{Settings: svc.Settings.(*fake.Settings)}
	h := newHarness(t, svc)
	titlebarOpenMenu(t, h, h.App.S.Titlebar.Language)
	titlebarChooseMenu(t, h, h.App.S.Settings.English)
	if h.App.S.Lang != "zh" || h.Svc.Settings.Get().Language != "zh" {
		t.Fatal("failed setting was applied")
	}
}
