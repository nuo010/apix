package gui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/update"
	"github.com/vivaui/viva/gfx"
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
						for _, label := range []string{s.File, s.Language, s.Theme, s.Settings, s.Plugins, s.Help, s.About} {
							var hit gfx.Hit
							for _, candidate := range h.D.Snapshot().Hits {
								if candidate.Label == label && candidate.Bounds.Y < TitlebarHeight {
									hit = candidate
									break
								}
							}
							b := hit.Bounds
							if b.X < last || b.Y < 0 || b.Height <= 0 || b.Y+b.Height > TitlebarHeight || b.Width < Space6 || b.X+b.Width > float32(width)-trailing {
								t.Fatalf("menu %s overlaps or clips: %+v", label, b)
							}
							last = b.X + b.Width
						}
						env := collectionLayoutHit(t, h, h.App.S.Env.SelectEnvironment).Bounds
						if env.X < last+Space4 || env.X+env.Width > float32(width)-trailing {
							t.Fatalf("environment selector crowds menus: %+v after %g", env, last)
						}
						for _, p := range h.D.Snapshot().Primitives {
							b := p.Bounds
							if p.Color == h.App.theme.Border && b.Y == TitlebarHeight && b.Height == 1 && (b.X == 0 || b.X+b.Width == float32(width)) {
								t.Fatalf("titlebar divider still crosses rail: %+v", b)
							}
						}
					})
				}
			}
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

func TestTitlebarEmptyExportsAndPluginsAreExplicitlyDisabled(t *testing.T) {
	h := newHarness(t)
	titlebarOpenMenu(t, h, h.App.S.Titlebar.File)
	for _, label := range []string{h.App.S.Titlebar.ExportAllCollections, h.App.S.Titlebar.ExportAllEnvironments, h.App.S.Titlebar.Quit} {
		hit := collectionLayoutHit(t, h, label)
		if !hit.Disabled {
			t.Fatalf("%s should be disabled", label)
		}
	}
	authMust(t, h.D.Key(gfx.KeyEscape, 0))
	titlebarOpenMenu(t, h, h.App.S.Titlebar.Plugins)
	if !collectionLayoutHit(t, h, h.App.S.Titlebar.PluginsUnavailable).Disabled {
		t.Fatal("unsupported plugins look actionable")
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
