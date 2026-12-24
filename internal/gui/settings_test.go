package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/storage"
	"github.com/apix/apix/internal/update"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestSettingsCheckUpdates(t *testing.T) {
	majorVersion, _, _ := strings.Cut(settingsVersion, ".")
	major, err := strconv.Atoi(majorVersion)
	if err != nil {
		t.Fatal(err)
	}
	nextVersion := strconv.Itoa(major+1) + ".0.0"
	const releaseURL = "https://r2.aaxxs.com/apix/"
	for _, tc := range []struct {
		name    string
		release update.Release
		err     error
		want    string
	}{
		{"new release", update.Release{Version: nextVersion, URL: releaseURL + nextVersion, ReleaseNotes: []string{"First update note fixture", "Second update note fixture"}}, nil, "New version available"},
		{"current release", update.Release{Version: settingsVersion, URL: releaseURL + settingsVersion}, nil, "You're up to date"},
		{"no release", update.Release{}, update.ErrNoRelease, "No published release yet"},
		{"offline", update.Release{}, errors.New("connection failed"), "connection failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(storage.EnvHome, t.TempDir())
			h := newHarness(t)
			h.App.ConfigureUpdates(func() { t.Error("manual update unexpectedly quit apix") }, false)
			h.App.settings.check = func(context.Context) (update.Release, error) { return tc.release, tc.err }
			h.click(h.App.S.Settings.Title)
			h.click("English")
			h.click(h.App.S.Settings.About)
			h.click(h.App.S.Settings.CheckUpdates)
			h.waitFor(tc.want, func() bool { return h.shows(tc.want) })
			if tc.name == "new release" {
				if !h.App.settings.updateConfirm || !settingsShowsWrapped(h, h.App.S.Settings.RestartWarning) {
					t.Fatal("manual update check did not open the in-app confirmation")
				}
				if !settingsShowsWrapped(h, "Current version v"+settingsVersion) {
					t.Fatal("update confirmation did not show the installed version")
				}
				if !settingsShowsWrapped(h, "1. First update note fixture 2. Second update note fixture") {
					t.Fatal("update confirmation did not display the numbered notes in order")
				}
				if opened, ok := h.D.LastOpenedURL(); ok {
					t.Fatalf("update check opened a browser: %q", opened)
				}
				h.click(h.App.S.Settings.Cancel)
			}
		})
	}
}

func TestSettingsInstallUpdateConfirmsRetriesAndQuitsOnlyOnSuccess(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	svc := fake.New()
	settings := svc.Settings.Get()
	settings.Language = "en"
	if err := svc.Settings.Save(settings); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	state := &h.App.settings
	version, _, _ := strings.Cut(settingsVersion, ".")
	major, err := strconv.Atoi(version)
	if err != nil {
		t.Fatal(err)
	}
	state.check = func(context.Context) (update.Release, error) {
		return update.Release{Version: strconv.Itoa(major+1) + ".0.0"}, nil
	}
	var quit atomic.Bool
	h.App.ConfigureUpdates(func() { quit.Store(true) }, false)
	started := make(chan struct{}, 1)
	result := make(chan error, 1)
	state.install = func(ctx context.Context, _ func(update.InstallProgress)) error {
		started <- struct{}{}
		select {
		case err := <-result:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s := h.App.S.Settings
	h.click(s.Title)
	h.click(s.About)
	h.click(s.CheckUpdates)
	h.waitFor(s.UpdateAvailable, func() bool { return h.shows(s.UpdateAvailable) })
	if !settingsShowsWrapped(h, s.RestartWarning) {
		t.Fatal("confirmation did not warn about the restart")
	}
	h.click(s.Cancel)
	if state.installing != nil || quit.Load() {
		t.Fatal("cancelling confirmation started installation")
	}
	settingsClick(t, h, s.DownloadUpdate)
	h.click(s.InstallUpdate)
	h.waitFor(s.InstallingUpdate, func() bool { return settingsShowsWrapped(h, s.InstallingUpdate) })
	<-started
	if quit.Load() {
		t.Fatal("app quit while downloading")
	}
	result <- errors.New("checksum mismatch")
	h.waitFor(s.InstallFailed, func() bool { return settingsShowsWrapped(h, s.InstallFailed) })
	if quit.Load() {
		t.Fatal("app quit after a failed install")
	}
	h.click(s.InstallUpdate)
	if state.installing == nil {
		t.Fatalf("retry did not start: confirmation open=%t, hits=%v", state.updateConfirm, h.hitLabels())
	}
	result <- nil
	h.waitFor("quit after helper launch", quit.Load)
}

func TestSettingsUpdateLocationFailureStaysInApp(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	h.App.ConfigureUpdates(func() { t.Error("failed update quit the application") }, false)
	h.App.settings.latest = update.Release{Version: "9.1.2"}
	h.App.settings.install = func(context.Context, func(update.InstallProgress)) error {
		return update.ErrInstallLocation
	}
	h.App.openUpdateDialog()
	settingsRepaint(t, h)
	h.click(h.App.S.Settings.InstallUpdate)
	h.waitFor("installation location error", func() bool {
		return settingsShowsWrapped(h, h.App.S.Settings.UpdateLocationUnsupported)
	})
	if !h.App.settings.updateConfirm || !h.shows(h.App.S.Settings.InstallUpdate) {
		t.Fatal("failed update lost its confirmation or retry action")
	}
	if opened, ok := h.D.LastOpenedURL(); ok {
		t.Fatalf("failed update opened a browser: %q", opened)
	}
	h.click(h.App.S.Settings.Cancel)
}

func TestSettingsUnsupportedUpdateDoesNotOpenBrowser(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	h.App.settings.latest = update.Release{Version: "9.1.2"}
	h.App.openUpdateDialog()
	settingsRepaint(t, h)
	if !settingsShowsWrapped(h, h.App.S.Settings.UpdatePlatformUnsupported) || h.shows(h.App.S.Settings.InstallUpdate) {
		t.Fatal("unsupported platform did not explain its limitation")
	}
	if opened, ok := h.D.LastOpenedURL(); ok {
		t.Fatalf("unsupported update opened a browser: %q", opened)
	}
	h.click(h.App.S.Settings.Cancel)
}

func TestSettingsInstallUpdateShowsProgressBarAndTransitionsStages(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv(storage.EnvHome, t.TempDir())
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Language = lang
			if err := svc.Settings.Save(settings); err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, svc)
			state := &h.App.settings
			version, _, _ := strings.Cut(settingsVersion, ".")
			major, err := strconv.Atoi(version)
			if err != nil {
				t.Fatal(err)
			}
			state.check = func(context.Context) (update.Release, error) {
				return update.Release{Version: strconv.Itoa(major+1) + ".0.0"}, nil
			}
			var quit atomic.Bool
			h.App.ConfigureUpdates(func() { quit.Store(true) }, false)

			progressCh := make(chan update.InstallProgress, 4)
			resultCh := make(chan error, 2)
			started := make(chan struct{}, 2)
			state.install = func(ctx context.Context, onProgress func(update.InstallProgress)) error {
				started <- struct{}{}
				for {
					select {
					case p := <-progressCh:
						onProgress(p)
					case err := <-resultCh:
						return err
					case <-ctx.Done():
						return ctx.Err()
					}
				}
			}

			findProgressBar := func() (gfx.Hit, bool) {
				for _, hit := range h.D.Snapshot().Hits {
					if hit.Role == gfx.RoleProgressBar && hit.Label == h.App.S.Settings.UpdateProgress {
						return hit, true
					}
				}
				return gfx.Hit{}, false
			}

			s := h.App.S.Settings
			h.click(s.Title)
			h.click(s.About)
			h.click(s.CheckUpdates)
			h.waitFor(s.UpdateAvailable, func() bool { return state.checked && h.shows(s.UpdateAvailable+" v") })
			h.click(s.InstallUpdate)
			<-started

			// Initial state before bytes arrive: indeterminate progress bar + connecting text.
			h.waitFor("indeterminate update progress bar", func() bool {
				bar, ok := findProgressBar()
				return ok && !bar.Range.Set && h.shows(s.UpdateConnecting)
			})
			settingsAssertModalLayout(t, h)

			// Mid-download: determinate bar at 25% with formatted byte counter.
			const totalBytes = 2 * 1024 * 1024
			progressCh <- update.InstallProgress{Stage: update.StageDownloading, Downloaded: 512 * 1024, Total: totalBytes}
			h.waitFor("25% download progress", func() bool {
				bar, ok := findProgressBar()
				return ok && bar.Range.Set && bar.Range.Now >= 24.9 && bar.Range.Now <= 25.1 &&
					h.shows(s.UpdateDownloading) && h.shows("512.00 KB / 2.00 MB · 25%")
			})
			settingsAssertModalLayout(t, h)

			// Preparing / verifying stage: bar reaches 100% with preparing text.
			progressCh <- update.InstallProgress{Stage: update.StagePreparing, Downloaded: totalBytes, Total: totalBytes}
			h.waitFor("preparing update stage", func() bool {
				bar, ok := findProgressBar()
				return ok && bar.Range.Set && bar.Range.Now >= 99.9 && h.shows(s.UpdatePreparing) && h.shows("100%")
			})
			settingsAssertModalLayout(t, h)

			// Failure clears the progress bar and shows the error; retrying resets progress to indeterminate.
			resultCh <- errors.New("network interrupted")
			h.waitFor(s.InstallFailed, func() bool {
				_, ok := findProgressBar()
				return !ok && settingsShowsWrapped(h, s.InstallFailed)
			})

			h.click(s.InstallUpdate)
			<-started
			h.waitFor("reset progress bar on retry", func() bool {
				bar, ok := findProgressBar()
				return ok && !bar.Range.Set && h.shows(s.UpdateConnecting)
			})

			resultCh <- nil
			h.waitFor("quit after retry succeeds", quit.Load)
		})
	}
}

func settingsAssertModalLayout(t *testing.T, h *harness) {
	t.Helper()
	for _, problem := range headless.CheckLayout(snapshotOnLayer(h.D.Snapshot(), defaultModalLayer)) {
		t.Errorf("update modal layout: %+v", problem)
	}
}

func TestSettingsAutoUpdatePreferenceDefaultAndSaves(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Language = lang
			authMust(t, svc.Settings.Save(settings))
			h := newHarness(t, svc)
			if h.Svc.Settings.Get().DisableAutoUpdate {
				t.Fatal("default settings disabled startup prompts")
			}
			h.click(h.App.S.Settings.Title)
			h.click(h.App.S.Settings.About)
			if !h.shows(h.App.S.Settings.AutoUpdate) || !settingsShowsWrapped(h, h.App.S.Settings.AutoUpdateDescription) {
				t.Fatal("missing localized startup update preference")
			}
			settingsAssertChecked(t, h, h.App.S.Settings.AutoUpdate, true)
			h.click(h.App.S.Settings.AutoUpdate)
			if !h.Svc.Settings.Get().DisableAutoUpdate {
				t.Fatal("turning the startup prompt off did not save DisableAutoUpdate")
			}
			settingsAssertChecked(t, h, h.App.S.Settings.AutoUpdate, false)
			h.click(h.App.S.Settings.AutoUpdate)
			if h.Svc.Settings.Get().DisableAutoUpdate {
				t.Fatal("turning the startup prompt on did not re-enable it")
			}
			settingsAssertChecked(t, h, h.App.S.Settings.AutoUpdate, true)
		})
	}
}

func TestSettingsAllowMultipleInstancesDefaultAndSaves(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	if h.Svc.Settings.Get().AllowMultipleInstances {
		t.Fatal("default settings allowed multiple instances")
	}
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.General)
	settingsAssertChecked(t, h, h.App.S.Settings.AllowMultipleInstances, false)

	h.click(h.App.S.Settings.AllowMultipleInstances)
	if !h.Svc.Settings.Get().AllowMultipleInstances {
		t.Fatal("enabling AllowMultipleInstances did not save")
	}
	settingsAssertChecked(t, h, h.App.S.Settings.AllowMultipleInstances, true)

	h.click(h.App.S.Settings.AllowMultipleInstances)
	if h.Svc.Settings.Get().AllowMultipleInstances {
		t.Fatal("disabling AllowMultipleInstances did not save")
	}
	settingsAssertChecked(t, h, h.App.S.Settings.AllowMultipleInstances, false)
}

type trayTestWindow struct{ hidden bool }

func (w *trayTestWindow) Hide() { w.hidden = true }
func (w *trayTestWindow) Show() { w.hidden = false }

// Frame reports a window larger than the shell's minimum, so the close handler
// takes the geometry-saving branch.
func (w *trayTestWindow) Frame() (gfx.Rect, bool) {
	return gfx.Rect{Width: 1200, Height: 800}, true
}

func TestSettingsSystemTrayAndCloseWindow(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	var calls []bool
	h.App.ConfigureSystemTray(&trayTestWindow{}, func(show bool) bool {
		calls = append(calls, show)
		return show
	})
	s := h.App.S.Settings
	h.click(s.Title)
	h.click(s.General)
	settingsAssertChecked(t, h, s.ShowSystemTrayIcon, true)
	settingsReveal(t, h, s.CloseWindowTray)
	settingsAssertSelected(t, h, s.CloseWindowTray)
	if !settingsShowsWrapped(h, s.ShowSystemTrayIconDescription) {
		t.Fatal("system tray description is not displayed")
	}

	settingsClick(t, h, s.ShowSystemTrayIcon)
	if !h.Svc.Settings.Get().HideSystemTrayIcon {
		t.Fatal("hiding the tray icon did not save")
	}
	settingsAssertChecked(t, h, s.ShowSystemTrayIcon, false)
	if calls[len(calls)-1] {
		t.Fatal("hiding the tray icon did not remove the status item")
	}

	settingsClick(t, h, s.ShowSystemTrayIcon)
	if h.Svc.Settings.Get().HideSystemTrayIcon {
		t.Fatal("showing the tray icon did not save")
	}
	if !calls[len(calls)-1] {
		t.Fatal("showing the tray icon did not add the status item")
	}

	settingsClick(t, h, s.CloseWindowQuit)
	if !h.Svc.Settings.Get().QuitOnWindowClose {
		t.Fatal("direct quit was not saved")
	}
	settingsAssertSelected(t, h, s.CloseWindowQuit)
	settingsClick(t, h, s.CloseWindowTray)
	if h.Svc.Settings.Get().QuitOnWindowClose {
		t.Fatal("stay in tray was not saved")
	}
	settingsAssertSelected(t, h, s.CloseWindowTray)
}

func TestWindowCloseRequestFollowsTraySettings(t *testing.T) {
	for _, tc := range []struct {
		name          string
		hideTray      bool
		quit          bool
		trayAvailable bool
		wantAllow     bool
	}{
		{name: "default stays in tray", trayAvailable: true},
		{name: "direct quit preference", quit: true, trayAvailable: true, wantAllow: true},
		{name: "hidden tray always quits", hideTray: true, trayAvailable: true, wantAllow: true},
		{name: "tray unavailable quits", wantAllow: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(storage.EnvHome, t.TempDir())
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.HideSystemTrayIcon, settings.QuitOnWindowClose = tc.hideTray, tc.quit
			if err := svc.Settings.Save(settings); err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, svc)
			window := &trayTestWindow{}
			var trayShown *bool
			h.App.ConfigureSystemTray(window, func(show bool) bool {
				trayShown = &show
				return show && tc.trayAvailable
			})
			if trayShown == nil || *trayShown != !tc.hideTray {
				t.Fatalf("tray visibility request = %v, want %v", trayShown, !tc.hideTray)
			}
			allowed := false
			config := h.App.Config()
			if config.OnCloseRequest == nil {
				t.Fatal("window configuration has no close handler")
			}
			config.OnCloseRequest(func() { allowed = true })
			if allowed != tc.wantAllow || window.hidden == tc.wantAllow {
				t.Fatalf("close allowed=%t hidden=%t, want allowed=%t hidden=%t",
					allowed, window.hidden, tc.wantAllow, !tc.wantAllow)
			}
		})
	}
}

func TestSettingsConfirmCloseUnsavedDefaultAndSavesImmediately(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(lang+"/"+theme, func(t *testing.T) {
				t.Setenv(storage.EnvHome, t.TempDir())
				svc := fake.New()
				settings := svc.Settings.Get()
				if settings.DisableCloseConfirmation {
					t.Fatal("default settings disabled close confirmation")
				}
				settings.Language, settings.Theme = lang, theme
				settings.AllowMultipleInstances = true
				if err := svc.Settings.Save(settings); err != nil {
					t.Fatal(err)
				}
				h := newHarness(t, svc)
				h.click(h.App.S.Settings.Title)
				h.click(h.App.S.Settings.General)
				label := h.App.S.Settings.ConfirmCloseUnsaved
				settingsAssertChecked(t, h, label, true)
				if !settingsShowsWrapped(h, h.App.S.Settings.ConfirmCloseUnsavedDescription) {
					t.Fatal("close confirmation description is not displayed")
				}

				h.click(label)
				settings.DisableCloseConfirmation = true
				if got := svc.Settings.Get(); got != settings {
					t.Fatalf("disabling confirmation saved %+v, want %+v", got, settings)
				}
				settingsAssertChecked(t, h, label, false)
				h.click(h.App.S.Settings.Appearance)
				h.click(h.App.S.Settings.General)
				settingsAssertChecked(t, h, label, false)

				h.click(label)
				settings.DisableCloseConfirmation = false
				if got := svc.Settings.Get(); got != settings {
					t.Fatalf("re-enabling confirmation saved %+v, want %+v", got, settings)
				}
				settingsAssertChecked(t, h, label, true)
			})
		}
	}
}

func TestSettingsStartupUpdateAutoPromptsWhenEnabled(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	svc := fake.New()
	settings := svc.Settings.Get()
	settings.Language = "en"
	if err := svc.Settings.Save(settings); err != nil {
		t.Fatal(err)
	}
	version, _, _ := strings.Cut(settingsVersion, ".")
	major, err := strconv.Atoi(version)
	if err != nil {
		t.Fatal(err)
	}
	nextVersion := strconv.Itoa(major+1) + ".0.0"

	h := newHarness(t, svc)
	h.App.ConfigureUpdates(func() {}, false)
	h.App.settings.install = func(context.Context, func(update.InstallProgress)) error { return nil }
	h.App.settings.check = func(context.Context) (update.Release, error) {
		return update.Release{Version: nextVersion, URL: "https://r2.aaxxs.com/apix/" + nextVersion}, nil
	}
	h.App.EnableStartupUpdateCheck()
	settingsRepaint(t, h)

	h.waitFor("titlebar download button", func() bool {
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Label == h.App.S.Settings.DownloadUpdate && hit.Role == gfx.RoleButton && hit.Bounds.Y < TitlebarHeight {
				return true
			}
		}
		return false
	})
	if h.App.settings.updateConfirm {
		t.Fatal("startup update check opened a dialog")
	}
}

func TestSettingsStartupUpdateShowsTitlebarDownloadButtonWhenDisabled(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	svc := fake.New()
	settings := svc.Settings.Get()
	settings.Language = "en"
	settings.DisableAutoUpdate = true
	if err := svc.Settings.Save(settings); err != nil {
		t.Fatal(err)
	}
	version, _, _ := strings.Cut(settingsVersion, ".")
	major, err := strconv.Atoi(version)
	if err != nil {
		t.Fatal(err)
	}
	nextVersion := strconv.Itoa(major+1) + ".0.0"
	releaseURL := "https://r2.aaxxs.com/apix/" + nextVersion

	h := newHarness(t, svc)
	h.App.ConfigureUpdates(func() {}, false)
	h.App.settings.check = func(context.Context) (update.Release, error) {
		return update.Release{Version: nextVersion, URL: releaseURL}, nil
	}
	h.App.EnableStartupUpdateCheck()
	settingsRepaint(t, h)

	var titlebarDownload gfx.Rect
	h.waitFor("titlebar download button", func() bool {
		titlebarDownload = gfx.Rect{}
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Label == h.App.S.Settings.DownloadUpdate && hit.Role == gfx.RoleButton && hit.Bounds.Y < TitlebarHeight {
				titlebarDownload = hit.Bounds
			}
		}
		return titlebarDownload.Width > 0
	})
	if h.App.settings.updateConfirm {
		t.Fatal("update modal opened automatically when auto update is disabled")
	}
	if titlebarDownload.Width != Space6+Space1 || titlebarDownload.Height != Space6+Space1 {
		t.Fatalf("titlebar download button is not compact: %+v", titlebarDownload)
	}
	if err := h.D.Click(titlebarDownload.X+titlebarDownload.Width/2, titlebarDownload.Y+titlebarDownload.Height/2); err != nil {
		t.Fatal(err)
	}
	if !h.App.settings.updateConfirm || !settingsShowsWrapped(h, h.App.S.Settings.RestartWarning) {
		t.Fatal("clicking titlebar download button did not open the in-app update confirmation")
	}
	if opened, ok := h.D.LastOpenedURL(); ok {
		t.Fatalf("titlebar update button opened a browser: %q", opened)
	}
}

func TestSettingsLanguageAppliesAndSavesImmediately(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click("English")
	if h.App.S.Lang != i18n.En || !h.shows("Theme preview") {
		t.Fatal("switching language did not immediately show English settings")
	}
	if got := h.Svc.Settings.Get().Language; got != "en" {
		t.Fatalf("saved language = %q, want en", got)
	}
	h.App.ApplySettings(h.Svc.Settings.Get())
	settingsRepaint(t, h)
	settingsAssertSelected(t, h, "English")
	h.click("中文")
	if h.App.S.Lang != i18n.Zh || !h.shows(h.App.S.Settings.ThemePreview) {
		t.Fatal("switching back did not show Chinese settings")
	}
	if got := h.Svc.Settings.Get().Language; got != "zh" {
		t.Fatalf("saved language = %q, want zh", got)
	}
	h.App.ApplySettings(h.Svc.Settings.Get())
	settingsRepaint(t, h)
	settingsAssertSelected(t, h, "中文")
}

func TestSettingsThemeAppliesAndSavesImmediately(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Dark)
	if !h.App.Dark() {
		t.Fatal("dark theme did not apply immediately")
	}
	if got := h.Svc.Settings.Get().Theme; got != "dark" {
		t.Fatalf("saved theme = %q, want dark", got)
	}
	h.App.ApplySettings(h.Svc.Settings.Get())
	settingsRepaint(t, h)
	settingsAssertSelected(t, h, h.App.S.Settings.Dark)
	h.click(h.App.S.Settings.Light)
	if h.App.Dark() || h.Svc.Settings.Get().Theme != "light" {
		t.Fatal("light theme did not apply and save immediately")
	}
	h.App.ApplySettings(h.Svc.Settings.Get())
	settingsRepaint(t, h)
	settingsAssertSelected(t, h, h.App.S.Settings.Light)
}

func TestSettingsFontSizeAppliesSavesAndSurvivesThemeSync(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	mediumSize := h.App.theme.Metrics.FontSizeM
	h.click(h.App.S.Settings.Title)
	settingsAssertSelected(t, h, h.App.S.Settings.FontSizeMedium)

	h.click(h.App.S.Settings.FontSizeSmall)
	smallSize := h.App.theme.Metrics.FontSizeM
	if smallSize >= mediumSize || h.Svc.Settings.Get().FontSize != "small" {
		t.Fatalf("small font size did not apply and save: size=%v (medium=%v), saved=%q", smallSize, mediumSize, h.Svc.Settings.Get().FontSize)
	}
	h.App.ApplySettings(h.Svc.Settings.Get())
	settingsRepaint(t, h)
	settingsAssertSelected(t, h, h.App.S.Settings.FontSizeSmall)

	h.click(h.App.S.Settings.FontSizeLarge)
	largeSize := h.App.theme.Metrics.FontSizeM
	if largeSize <= mediumSize || h.Svc.Settings.Get().FontSize != "large" {
		t.Fatalf("large font size did not apply and save: size=%v (medium=%v), saved=%q", largeSize, mediumSize, h.Svc.Settings.Get().FontSize)
	}
	h.App.ApplySettings(h.Svc.Settings.Get())
	settingsRepaint(t, h)
	settingsAssertSelected(t, h, h.App.S.Settings.FontSizeLarge)

	// Switching theme or system appearance must keep the chosen font size.
	h.click(h.App.S.Settings.System)
	h.D.SetSystemAppearance(app.AppearanceDark)
	settingsRepaint(t, h)
	if h.App.theme.Metrics.FontSizeM != largeSize {
		t.Fatalf("system appearance sync reset font size: got %v, want %v", h.App.theme.Metrics.FontSizeM, largeSize)
	}

	h.click(h.App.S.Settings.FontSizeMedium)
	if h.App.theme.Metrics.FontSizeM != mediumSize || h.Svc.Settings.Get().FontSize != "medium" {
		t.Fatalf("medium font size did not restore default: size=%v, saved=%q", h.App.theme.Metrics.FontSizeM, h.Svc.Settings.Get().FontSize)
	}
}

func TestSettingsFontSizesLayoutBothLanguages(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	for _, lang := range []string{"zh", "en"} {
		for _, size := range []string{"small", "medium", "large"} {
			t.Run(lang+"/"+size, func(t *testing.T) {
				svc := fake.New()
				s := model.DefaultSettings()
				s.Language, s.FontSize = lang, size
				if err := svc.Settings.Save(s); err != nil {
					t.Fatal(err)
				}
				h := newHarness(t, svc)
				h.click(h.App.S.Settings.Title)
				if !h.shows(h.App.S.Settings.FontSize) {
					t.Fatalf("settings page does not show %q", h.App.S.Settings.FontSize)
				}
				settingsAssertLayout(t, h)
				if err := h.D.Resize(960, 600); err != nil {
					t.Fatal(err)
				}
				settingsAssertLayout(t, h)
			})
		}
	}
}

func TestSettingsSystemThemeFollowsAppearance(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	h.D.SetSystemAppearance(app.AppearanceLight)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.System)
	if h.App.Dark() || h.Svc.Settings.Get().Theme != "system" {
		t.Fatal("follow system did not immediately apply and save")
	}
	h.App.ApplySettings(h.Svc.Settings.Get())
	for _, appearance := range []app.Appearance{app.AppearanceDark, app.AppearanceLight} {
		h.D.SetSystemAppearance(appearance)
		settingsRepaint(t, h)
		if h.App.Dark() != (appearance == app.AppearanceDark) || h.D.NativeAppearance() != appearance {
			t.Fatalf("appearance %v did not update application and native theme", appearance)
		}
		settingsAssertSelected(t, h, h.App.S.Settings.System)
		if h.Svc.Settings.Get().Theme != "system" {
			t.Fatal("system appearance change overwrote the saved preference")
		}
	}
	// An explicit choice stops following changes to the OS appearance.
	h.click(h.App.S.Settings.Light)
	h.D.SetSystemAppearance(app.AppearanceDark)
	settingsRepaint(t, h)
	if h.App.Dark() {
		t.Fatal("explicit light theme followed system appearance")
	}
}

func TestSettingsHistoryLimitsSaveAndPreserveOtherSettings(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	svc := fake.New()
	original := model.DefaultSettings()
	original.ActiveEnvID = "selected-environment"
	if err := svc.Settings.Save(original); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Requests)
	for _, limit := range []int{50, 100, 200, 500, 1000} {
		h.click(h.App.S.Settings.HistoryLimit)
		h.click(strconv.Itoa(limit))
		want := original
		want.HistoryLimit = limit
		if got := h.Svc.Settings.Get(); got != want {
			t.Fatalf("saved settings = %+v, want %+v", got, want)
		}
		h.App.ApplySettings(h.Svc.Settings.Get())
		settingsRepaint(t, h)
		settingsAssertLimit(t, h, strconv.Itoa(limit))
	}
}

func TestSettingsRequestDefaultsSaveImmediately(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	svc := fake.New()
	want := model.DefaultSettings()
	want.ActiveEnvID = "selected-environment"
	if err := svc.Settings.Save(want); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Requests)
	timeoutLabel := func(seconds int) string {
		if seconds == model.NoTimeout {
			return h.App.S.Settings.NoTimeout
		}
		return strconv.Itoa(seconds)
	}
	assertSaved := func() {
		t.Helper()
		if got := svc.Settings.Get(); got != want {
			t.Fatalf("saved settings = %+v, want %+v", got, want)
		}
		h.App.ApplySettings(svc.Settings.Get())
		settingsRepaint(t, h)
		settingsAssertValue(t, h, h.App.S.Settings.Timeout, timeoutLabel(want.RequestTimeoutSec))
		settingsAssertChecked(t, h, h.App.S.Settings.FollowRedirects, !want.NoFollowRedirects)
		settingsAssertChecked(t, h, h.App.S.Settings.VerifyTLS, !want.InsecureTLS)
	}
	for _, seconds := range []int{10, 30, 60, 120, 300, model.NoTimeout} {
		h.click(h.App.S.Settings.Timeout)
		h.click(timeoutLabel(seconds))
		want.RequestTimeoutSec = seconds
		assertSaved()
	}
	for range 2 {
		h.click(h.App.S.Settings.FollowRedirects)
		want.NoFollowRedirects = !want.NoFollowRedirects
		assertSaved()
		h.click(h.App.S.Settings.VerifyTLS)
		want.InsecureTLS = !want.InsecureTLS
		assertSaved()
		if settingsShowsWrapped(h, h.App.S.Settings.TLSWarning) != want.InsecureTLS {
			t.Fatal("TLS warning does not match certificate verification preference")
		}
	}
}

func TestSettingsResponseLimitsSaveAndInherit(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Response.Title)
	labels := h.App.S.Request
	requestType(h, labels.ResponseDisplayKB, "1024", true)
	requestType(h, labels.ResponseDownloadMB, "12", true)
	h.click(h.App.S.Settings.Save)
	settings := h.Svc.Settings.Get()
	if settings.ResponseDisplayKB != 1024 || settings.ResponseDownloadMB != 12 {
		t.Fatalf("response defaults were not saved: %+v", settings)
	}
	requestType(h, labels.ResponseDownloadMB, "0", true)
	h.click(h.App.S.Settings.Save)
	settings = h.Svc.Settings.Get()
	if inherited := (model.RequestOptions{}).Resolve(settings); inherited.ResponseDisplayKB != 1024 || inherited.ResponseDownloadMB != -1 {
		t.Fatalf("request did not inherit global limits: %+v", inherited)
	}
	if override := (model.RequestOptions{ResponseDisplayKB: 32, ResponseDownloadMB: 1}).Resolve(settings); override.ResponseDisplayKB != 32 || override.ResponseDownloadMB != 1 {
		t.Fatalf("global limits replaced request overrides: %+v", override)
	}
}

func TestSettingsResponseSaveFeedbackAndRetry(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Language = lang
			authMust(t, svc.Settings.Save(settings))
			h := newHarness(t, svc)
			s := h.App.S.Settings
			h.click(s.Title)
			h.click(h.App.S.Response.Title)
			settingsReveal(t, h, s.Save)
			if !settingsShowsWrapped(h, s.ResponseSaveHint) || !h.shows(s.ResponseSaved) || !collectionLayoutHit(t, h, s.Save).Disabled {
				t.Fatal("response settings lack saved state or guidance")
			}
			requestType(h, h.App.S.Request.ResponseDisplayKB, "1024", true)
			requestType(h, h.App.S.Request.ResponseDownloadMB, "12", true)
			if !h.shows(s.ResponseUnsaved) || h.shows(s.ResponseSaved) || h.Svc.Settings.Get() != settings {
				t.Fatal("response draft was saved implicitly or lacks pending feedback")
			}
			stored := svc.Settings.(*fake.Settings)
			h.Svc.Settings = &settingsSaveFailure{Settings: stored}
			h.App.Svc.Settings = h.Svc.Settings
			h.click(s.Save)
			if !h.shows("settings cannot be saved") || !h.shows(s.ResponseUnsaved) || h.shows(s.ResponseSaved) || h.Svc.Settings.Get() != settings {
				t.Fatal("failed response save lost its pending state or changed storage")
			}
			if h.App.settings.responseLimitsDraft != [2]int{1024, 12} || collectionLayoutHit(t, h, s.Save).Disabled {
				t.Fatal("failed response save discarded the draft or disabled retry")
			}
			h.Svc.Settings, h.App.Svc.Settings = stored, stored
			h.click(s.Save)
			if got := stored.Get(); got.ResponseDisplayKB != 1024 || got.ResponseDownloadMB != 12 {
				t.Fatalf("retry did not save the original draft: %+v", got)
			}
			if !h.shows(s.ResponseSaved) || h.shows(s.ResponseUnsaved) || !collectionLayoutHit(t, h, s.Save).Disabled {
				t.Fatal("successful retry did not return to saved state")
			}
		})
	}
}

func TestSettingsResponseInvalidInputDoesNotClaimSaved(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Language = lang
			settings.ResponseDisplayKB, settings.ResponseDownloadMB = 1024, 12
			authMust(t, svc.Settings.Save(settings))
			h := newHarness(t, svc)
			authMust(t, h.D.Resize(960, 600))
			s, labels := h.App.S.Settings, h.App.S.Request
			h.click(s.Title)
			h.click(h.App.S.Response.Title)
			for _, tc := range []struct {
				label, valid, errorText string
				invalid                 []string
			}{
				{labels.ResponseDisplayKB, "1024", s.ResponseDisplayInvalid, []string{"abc", "0", "-1", "1.5", strconv.FormatUint(uint64(maxResponseDisplayKB)+1, 10)}},
				{labels.ResponseDownloadMB, "12", s.ResponseDownloadInvalid, []string{"abc", "-1", "1.5", strconv.FormatUint(maxResponseDownloadMB+1, 10)}},
			} {
				for _, input := range tc.invalid {
					requestType(h, tc.label, input, true)
					settingsReveal(t, h, s.Save)
					if !settingsShowsWrapped(h, tc.errorText) || h.shows(s.ResponseSaved) || !collectionLayoutHit(t, h, s.Save).Disabled {
						t.Fatalf("%s input %q lacks validation or falsely claims saved", tc.label, input)
					}
					settingsAssertLayout(t, h)
					requestType(h, tc.label, tc.valid, true)
					if !h.shows(s.ResponseSaved) {
						t.Fatal("correcting invalid input did not restore the saved state")
					}
				}
			}
			requestType(h, labels.ResponseDisplayKB, "2048", true)
			requestType(h, labels.ResponseDownloadMB, "bad", true)
			h.click(s.Save)
			if svc.Settings.Get() != settings || !collectionLayoutHit(t, h, s.Save).Disabled {
				t.Fatal("invalid input allowed a partial save")
			}
			requestType(h, labels.ResponseDownloadMB, "0", true)
			h.click(s.Save)
			if got := svc.Settings.Get(); got.ResponseDisplayKB != 2048 || got.ResponseDownloadMB != -1 || !h.shows(s.ResponseSaved) {
				t.Fatalf("valid unlimited download did not save: %+v", got)
			}
			requestType(h, labels.ResponseDisplayKB, " ", true)
			requestType(h, labels.ResponseDownloadMB, " ", true)
			h.click(s.Save)
			if got := svc.Settings.Get(); got.ResponseDisplayKB != 0 || got.ResponseDownloadMB != 0 || !h.shows(s.ResponseSaved) {
				t.Fatalf("blank inputs did not restore defaults: %+v", got)
			}
		})
	}
}

func TestSettingsLegacyZeroTimeoutDisplaysEffectiveDefault(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	svc := fake.New()
	s := model.DefaultSettings()
	s.RequestTimeoutSec = 0
	if err := svc.Settings.Save(s); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Requests)
	settingsAssertValue(t, h, h.App.S.Settings.Timeout, "60")
	h.click(h.App.S.Settings.FollowRedirects)
	if svc.Settings.Get().RequestTimeoutSec != 0 {
		t.Fatal("changing another preference rewrote the inherited timeout")
	}
}

func TestSettingsReopeningShowsCurrentValues(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click("English")
	h.click("Dark")
	h.click("Requests")
	h.click("History limit")
	h.click("500")
	h.click(h.App.S.Shell.APIs)
	if h.shows("Data directory") {
		t.Fatal("navigating to APIs did not leave settings")
	}
	h.click("Settings")
	settingsAssertLimit(t, h, "500")
	h.click("Appearance")
	settingsAssertSelected(t, h, "Dark")
	settingsAssertSelected(t, h, "English")

	// Read the service again when opening, including changes from another feature.
	h.click(h.App.S.Shell.APIs)
	s := h.Svc.Settings.Get()
	s.Theme, s.HistoryLimit = "light", 1000
	if err := h.Svc.Settings.Save(s); err != nil {
		t.Fatal(err)
	}
	h.click("Settings")
	settingsAssertSelected(t, h, "Light")
	h.click("Requests")
	settingsAssertLimit(t, h, "1000")
}

func TestSettingsShortcutOpensPage(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	if h.shows(h.App.S.Settings.ThemePreview) {
		t.Fatal("settings page is open before the shortcut")
	}
	if handled, err := h.D.ShortcutChord(ui.Primary, ','); err != nil || !handled {
		t.Fatalf("settings shortcut: handled = %t, error = %v", handled, err)
	}
	if !h.App.settings.open || h.App.Main != PageWorkbench || !h.shows(h.App.S.Settings.ThemePreview) {
		t.Fatal("settings shortcut did not open the dialog over the workbench")
	}
	h.App.settings.open = false
	h.App.Main = PageHistory
	settingsRepaint(t, h)
	if h.shows(h.App.S.Settings.ThemePreview) {
		t.Fatal("closing settings left the dialog visible")
	}
	if handled, err := h.D.ShortcutChord(ui.Primary, ','); err != nil || !handled || !h.App.settings.open || h.App.Main != PageHistory {
		t.Fatalf("shortcut from History: handled = %t, error = %v, open = %t, page = %v", handled, err, h.App.settings.open, h.App.Main)
	}
}

func TestSettingsSaveErrorShowsToastAndKeepsPreferences(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	svc := fake.New()
	svc.Settings = &settingsSaveFailure{Settings: svc.Settings.(*fake.Settings)}
	h := newHarness(t, svc)
	h.click(h.App.S.Settings.Title)
	for _, label := range []string{h.App.S.Settings.Dark, "English", h.App.S.Settings.FollowRedirects, h.App.S.Settings.VerifyTLS} {
		if label == h.App.S.Settings.FollowRedirects {
			h.click(h.App.S.Settings.Requests)
		}
		h.click(label)
		if !h.shows(h.App.S.Common.Error) || !h.shows("settings cannot be saved") {
			t.Fatal("save failure did not show an error toast")
		}
		if h.Svc.Settings.Get() != model.DefaultSettings() || h.App.S.Lang != i18n.Zh ||
			h.App.Dark() {
			t.Fatal("failed save changed the active or persisted settings")
		}
	}
	settingsAssertChecked(t, h, h.App.S.Settings.FollowRedirects, true)
	settingsAssertChecked(t, h, h.App.S.Settings.VerifyTLS, true)
	h.click(h.App.S.Settings.Appearance)
	settingsAssertSelected(t, h, h.App.S.Settings.Light)
	settingsAssertSelected(t, h, "中文")
}

func TestSettingsDataDirectoryAndOpenFolder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(storage.EnvHome, dir)
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Data)
	if !settingsShowsWrapped(h, dir) {
		t.Fatalf("data directory is not displayed: %+v", h.D.Snapshot().Texts)
	}
	for range 2 {
		h.click(h.App.S.Settings.OpenFolder)
		h.waitFor("folder reveal", func() bool {
			path, ok := h.D.LastRevealedPath()
			return ok && path == dir && h.App.settings.reveal == nil
		})
	}
}

func TestSettingsDataDirectoryErrorIsShown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(storage.EnvHome, filepath.Join(path, "data"))
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Data)
	if h.App.settings.dirError == nil || !settingsShowsWrapped(h, h.App.settings.dirError.Error()) {
		t.Fatal("data directory failure is not displayed")
	}
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == h.App.S.Settings.OpenFolder {
			t.Fatal("folder button is shown for an unavailable directory")
		}
	}
}

func TestSettingsOpenFolderErrorShowsToast(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "data")
	t.Setenv(storage.EnvHome, dir)
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Data)
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	h.click(h.App.S.Settings.OpenFolder)
	h.waitFor("folder error", func() bool { return h.App.settings.reveal == nil })
	if !h.shows(h.App.S.Common.Error) || !settingsShowsWrapped(h, dir) {
		t.Fatal("folder reveal failure did not show an error toast")
	}
}

func TestSettingsPageBothLanguagesAndThemes(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	for _, lang := range []string{"zh", "en"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(lang+"/"+theme, func(t *testing.T) {
				svc := fake.New()
				s := model.DefaultSettings()
				s.Language, s.Theme = lang, theme
				if err := svc.Settings.Save(s); err != nil {
					t.Fatal(err)
				}
				h := newHarness(t, svc)
				h.click(h.App.S.Settings.Title)
				for _, label := range []string{h.App.S.Settings.Appearance, h.App.S.Settings.Requests,
					h.App.S.Settings.ThemePreview, h.App.S.Settings.Data} {
					if !h.shows(label) {
						t.Errorf("settings page does not show %q", label)
					}
				}
				settingsAssertLayout(t, h)
				h.click(h.App.S.Settings.About)
				for _, label := range []string{h.App.S.Settings.About, h.App.S.Settings.BuildInfo, settingsVersion} {
					if !h.shows(label) {
						t.Errorf("scrolling settings does not show %q", label)
					}
				}
				settingsAssertLayout(t, h)
			})
		}
	}
}

func TestSettingsBuildInfoDisplaysAndCopiesDiagnostics(t *testing.T) {
	diag := update.Diagnostics{
		Version:  settingsVersion,
		Platform: "windows/amd64",
		Go:       "go1.26.0",
		Viva:     "v0.6.7",
	}
	wantReport := strings.Join([]string{
		"apix: " + settingsVersion,
		"Platform: windows/amd64",
		"Go: go1.26.0",
		"Viva: v0.6.7",
	}, "\n")

	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv(storage.EnvHome, t.TempDir())
			svc := fake.New()
			s := model.DefaultSettings()
			s.Language = lang
			if err := svc.Settings.Save(s); err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, svc)
			h.App.settings.diagnostics = diag

			labels := h.App.S.Settings
			h.click(labels.Title)
			h.click(labels.About)

			for _, want := range []string{
				labels.BuildInfo,
				labels.Version,
				diag.VersionSummary(),
				labels.Runtime,
				diag.RuntimeSummary(),
			} {
				if !h.shows(want) {
					t.Errorf("About page does not show %q", want)
				}
			}
			if h.shows("Commit:") {
				t.Error("About page should not show Commit")
			}
			settingsAssertLayout(t, h)

			h.click(labels.CopyDiagnostics)
			if got := h.D.Clipboard(); got != wantReport {
				t.Fatalf("clipboard =\n%s\nwant:\n%s", got, wantReport)
			}
			if !h.shows(labels.DiagnosticsCopied) {
				t.Fatalf("copying diagnostics did not show toast %q", labels.DiagnosticsCopied)
			}
		})
	}
}

func TestSettingsDefaultDiagnosticsCopiesRuntimeReport(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	labels := h.App.S.Settings
	h.click(labels.Title)
	h.click(labels.About)
	h.click(labels.CopyDiagnostics)

	clip := h.D.Clipboard()
	want := update.ReadDiagnostics().Report()
	if clip != want {
		t.Fatalf("diagnostics clipboard =\n%s\nwant:\n%s", clip, want)
	}
	if !strings.Contains(clip, "apix: "+settingsVersion+"\n") ||
		!strings.Contains(clip, "\nPlatform: ") ||
		!strings.Contains(clip, "\nGo: go") ||
		!strings.Contains(clip, "\nViva: ") {
		t.Fatalf("diagnostics clipboard missing expected fields:\n%s", clip)
	}
	if strings.Contains(clip, "Commit:") {
		t.Fatalf("diagnostics clipboard should not contain Commit:\n%s", clip)
	}
}

func TestSettingsBuildInfoLayoutLongValuesAcrossSizesAndFonts(t *testing.T) {
	diag := update.Diagnostics{
		Version:  settingsVersion,
		Platform: "windows/amd64",
		Go:       "go1.26.0",
		Viva:     "v0.6.1-0.20261130071236-2656d8cad269",
	}
	for _, lang := range []string{"zh", "en"} {
		for _, size := range []string{"small", "medium", "large"} {
			t.Run(lang+"/"+size, func(t *testing.T) {
				t.Setenv(storage.EnvHome, t.TempDir())
				svc := fake.New()
				s := model.DefaultSettings()
				s.Language, s.FontSize = lang, size
				if err := svc.Settings.Save(s); err != nil {
					t.Fatal(err)
				}
				h := newHarness(t, svc)
				h.App.settings.diagnostics = diag
				h.click(h.App.S.Settings.Title)

				if err := h.D.Resize(1400, 800); err != nil {
					t.Fatal(err)
				}
				h.click(h.App.S.Settings.About)
				if !h.shows(h.App.S.Settings.BuildInfo) {
					t.Fatalf("About page does not show %q", h.App.S.Settings.BuildInfo)
				}
				settingsAssertLayout(t, h)

				// Dedicated About section at default and minimum window sizes.
				h.click(h.App.S.Settings.About)
				settingsAssertLayout(t, h)
				if err := h.D.Resize(960, 600); err != nil {
					t.Fatal(err)
				}
				settingsAssertLayout(t, h)
			})
		}
	}
}

func TestSettingsRailButtonStaysAtBottomAndOpensSettings(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, mode := range []string{"light", "dark"} {
			for _, size := range [][2]int{{960, 600}, {1440, 900}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", lang, mode, size[0], size[1]), func(t *testing.T) {
					svc := fake.New()
					settings := svc.Settings.Get()
					settings.Language, settings.Theme = lang, mode
					authMust(t, svc.Settings.Save(settings))
					h := newHarness(t, svc)
					authMust(t, h.D.Resize(size[0], size[1]))
					var button gfx.Rect
					count := 0
					for _, hit := range h.D.Snapshot().Hits {
						if hit.Label == h.App.S.Settings.Title && hit.Role == gfx.RoleButton {
							button = hit.Bounds
							count++
						}
					}
					want := gfx.Rect{X: (RailWidth - railButtonSize) / 2, Y: float32(size[1]) - Space3 - railButtonSize, Width: railButtonSize, Height: railButtonSize}
					if count != 1 || button != want {
						t.Fatalf("settings is not the single bottom-left button: count=%d, got %+v, want %+v", count, button, want)
					}
					authMust(t, h.D.Click(button.X+button.Width/2, button.Y+button.Height/2))
					if !h.App.settings.open || h.App.Main != PageWorkbench || !h.shows(h.App.S.Settings.Appearance) {
						t.Fatal("Settings rail button did not open the settings dialog")
					}
					authMust(t, h.D.Key(gfx.KeyEscape, 0))
					if h.App.settings.open {
						t.Fatal("Escape did not close settings")
					}
					_, err := h.D.Shortcut(',')
					authMust(t, err)
					if !h.App.settings.open {
						t.Fatal("Settings shortcut did not open the dialog")
					}
				})
			}
		}
	}
}

func TestSettingsPageScrollsAtMinimumWindowSize(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click("English")
	if err := h.D.Resize(960, 600); err != nil {
		t.Fatal(err)
	}
	settingsAssertLayout(t, h)
	h.click(h.App.S.Settings.Requests)
	h.click(h.App.S.Settings.VerifyTLS)
	settingsReveal(t, h, h.App.S.Settings.VerifyTLS)
	if !settingsShowsWrapped(h, h.App.S.Settings.TLSWarning) {
		t.Fatal("TLS warning is not visible at the minimum window size")
	}
	h.click(h.App.S.Settings.About)
	settingsAssertLayout(t, h)
	if !h.shows(settingsVersion) {
		t.Fatal("About is not reachable at the minimum window size")
	}
	h.click(h.App.S.Settings.Data)
	settingsReveal(t, h, h.App.S.Settings.OpenFolder)
	h.click(h.App.S.Settings.OpenFolder)
	h.waitFor("folder reveal in a small window", func() bool {
		_, ok := h.D.LastRevealedPath()
		return ok && h.App.settings.reveal == nil
	})
}

func TestSettingsSwitchGeometryAndKeyboard(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Theme = mode
			authMust(t, svc.Settings.Save(settings))
			a := New(svc)
			value, disabled, parentDisabled := false, false, false
			page := ui.NewPage(ui.PageConfig{Theme: &a.theme, View: func(c ui.C) {
				ui.Row(c).Pad(Space4).Disabled(parentDisabled).Children(func() {
					settingsSwitch(c, &value, "toggle").Disabled(disabled)
				})
			}})
			d, err := app.NewDriver(ui.Configure(page, app.Config{Width: 200, Height: 100}), nil)
			authMust(t, err)
			t.Cleanup(d.Close)
			geometry := func(on bool) app.Primitive {
				t.Helper()
				authMust(t, d.Advance(time.Second))
				var track, thumb app.Primitive
				for _, primitive := range d.Snapshot().Primitives {
					if primitive.Kind != app.RectanglePrimitive {
						continue
					}
					if primitive.Bounds.Width == 36 && primitive.Bounds.Height == 20 {
						track = primitive
					}
					if primitive.Bounds.Width == 16 && primitive.Bounds.Height == 16 {
						thumb = primitive
					}
				}
				gap := thumb.Bounds.X - track.Bounds.X
				if on {
					gap = track.Bounds.X + track.Bounds.Width - thumb.Bounds.X - thumb.Bounds.Width
				}
				if gap != 2 || thumb.Bounds.Y-track.Bounds.Y != 2 {
					t.Fatalf("uneven thumb inset: track=%+v thumb=%+v", track.Bounds, thumb.Bounds)
				}
				return track
			}
			off := geometry(false)
			hit := d.Snapshot().Hits[0]
			if hit.Role != gfx.RoleSwitch || hit.Bounds.Width < 44 || hit.Bounds.Height < 36 {
				t.Fatalf("switch lost its semantics or generous hit area: %+v", hit)
			}
			authMust(t, d.Key(gfx.KeyTab, 0))
			if d.Snapshot().Focused != hit.ID {
				t.Fatal("switch cannot receive keyboard focus")
			}
			authMust(t, d.Key(gfx.KeySpace, 0))
			if !value || !d.Snapshot().Hits[0].Checked {
				t.Fatal("Space did not toggle the switch")
			}
			geometry(true)
			authMust(t, d.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2))
			if value {
				t.Fatal("pointer did not toggle the switch")
			}
			geometry(false)
			for _, ancestor := range []bool{false, true} {
				disabled, parentDisabled = !ancestor, ancestor
				authMust(t, d.Resize(200, 100))
				muted := geometry(false)
				if !d.Snapshot().Hits[0].Disabled || muted.Color.Alpha >= off.Color.Alpha {
					t.Fatal("disabled switch is indistinguishable from an enabled off switch")
				}
				authMust(t, d.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2))
				authMust(t, d.Key(gfx.KeySpace, 0))
				if value {
					t.Fatal("disabled switch changed")
				}
			}
		})
	}
}

func TestSettingsRequestControlsAlignAcrossWindowSizes(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	for _, lang := range []string{"zh", "en"} {
		for _, fontSize := range []string{"small", "medium", "large"} {
			t.Run(lang+"/"+fontSize, func(t *testing.T) {
				svc := fake.New()
				settings := svc.Settings.Get()
				settings.Language, settings.FontSize = lang, fontSize
				authMust(t, svc.Settings.Save(settings))
				h := newHarness(t, svc)
				h.click(h.App.S.Settings.Title)
				h.click(h.App.S.Settings.Requests)
				for _, width := range []int{960, 1440, 1920} {
					authMust(t, h.D.Resize(width, 900))
					settingsAssertLayout(t, h)
					field := collectionLayoutHit(t, h, h.App.S.Settings.Timeout).Bounds
					toggle := collectionLayoutHit(t, h, h.App.S.Settings.FollowRedirects).Bounds
					if field.X+field.Width != toggle.X+toggle.Width-Space1 {
						t.Fatalf("visible right edges differ: field=%+v switch hit=%+v", field, toggle)
					}
					dialog := settingsDialogBounds(t, h)
					pad := h.App.theme.Metrics.PadSurface + h.App.theme.Metrics.GapItem
					margin := dialog.X + dialog.Width - field.X - field.Width
					if margin < pad+settingsContentPad-2 || margin > pad+settingsContentPad+2 {
						t.Fatalf("request controls leave an unexpected right margin: %v, dialog %+v", margin, dialog)
					}
				}
			})
		}
	}
}

func TestSettingsContentInsetStableAcrossWindowSizes(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	s := h.App.S.Settings
	for _, section := range []string{s.Appearance, s.General, s.Requests, h.App.S.Response.Title, s.Data, s.Integrations, s.About} {
		h.click(section)
		for _, width := range []int{960, 1280, 1440} {
			authMust(t, h.D.Resize(width, 900))
			dialog := settingsDialogBounds(t, h)
			pad := h.App.theme.Metrics.PadSurface + h.App.theme.Metrics.GapItem
			var title gfx.Rect
			for _, label := range h.D.Snapshot().Labels {
				if label.Value == section && label.FontSize == h.App.theme.Metrics.FontSizeL && label.Bounds.Width > title.Width {
					title = label.Bounds
				}
			}
			if title.Width == 0 || title.X < dialog.X+pad+settingsNavWidth || title.X+title.Width > dialog.X+dialog.Width-pad {
				t.Fatalf("%s at width %d: title %+v is outside the content column of %+v", section, width, title, dialog)
			}
		}
	}
}

func TestSettingsActionSpacingAndHierarchy(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	for _, lang := range []string{"zh", "en"} {
		for _, fontSize := range []string{"small", "medium", "large"} {
			for _, mode := range []string{"light", "dark"} {
				t.Run(lang+"/"+fontSize+"/"+mode, func(t *testing.T) {
					svc := fake.New()
					settings := svc.Settings.Get()
					settings.Language, settings.FontSize, settings.Theme = lang, fontSize, mode
					authMust(t, svc.Settings.Save(settings))
					h := newHarness(t, svc)
					h.click(h.App.S.Settings.Title)
					s, p := h.App.S.Settings, h.App.S.P1
					for _, width := range []int{960, 1440} {
						authMust(t, h.D.Resize(width, 1800))
						for _, page := range []struct {
							label   string
							buttons []string
						}{
							{s.Appearance, nil},
							{s.General, []string{s.ResetRail}},
							{s.Requests, []string{p.CookiesManager, p.CertsAdd, s.Save}},
							{h.App.S.Response.Title, []string{s.Save}},
							{s.Data, []string{s.OpenFolder, s.SetBackupPassword, s.Export, s.Restore, s.WebDAV, s.S3, s.GitHub, s.Gitee, s.UploadToServer, s.RestoreRemote}},
							{s.About, []string{s.CopyDiagnostics, s.CheckUpdates}},
						} {
							h.click(page.label)
							settingsAssertLayout(t, h)
							count := 0
							for _, label := range h.D.Snapshot().Labels {
								if label.Value == page.label && label.FontSize == h.App.theme.Metrics.FontSizeL {
									count++
								}
							}
							if count != 1 {
								t.Fatalf("%s has %d repeated content titles", page.label, count)
							}
							for _, label := range page.buttons {
								settingsReveal(t, h, label)
								if hit := collectionLayoutHit(t, h, label); hit.Bounds.Height != h.App.theme.Metrics.ControlHeight {
									t.Fatalf("%s height = %v, want %v", label, hit.Bounds.Height, h.App.theme.Metrics.ControlHeight)
								}
							}
							if page.label == s.Data {
								settingsReveal(t, h, s.Export)
								found := false
								for _, label := range h.D.Snapshot().Labels {
									if len([]rune(label.Value)) < 12 || !strings.HasPrefix(s.BackupDescription, label.Value) {
										continue
									}
									found = true
									muted := h.App.theme.MutedForeground
									if label.FontSize != h.App.theme.Metrics.FontSizeS || !sameRGB(label.Color, muted) {
										t.Fatalf("backup description has primary-text emphasis: %q size=%v color=%v", label.Value, label.FontSize, label.Color)
									}
								}
								if !found {
									t.Fatal("backup description is not visible")
								}
								for _, pair := range [][2]string{{s.Export, s.Restore}, {s.WebDAV, s.S3}, {s.S3, s.GitHub}, {s.GitHub, s.Gitee}, {s.UploadToServer, s.RestoreRemote}} {
									settingsReveal(t, h, pair[0])
									left, right := collectionLayoutHit(t, h, pair[0]).Bounds, collectionLayoutHit(t, h, pair[1]).Bounds
									if gap := right.X - left.X - left.Width; gap < Space1 || left.Y != right.Y {
										t.Fatalf("%v actions are not separated and aligned: left=%+v right=%+v", pair, left, right)
									}
								}
							}
						}
					}
				})
			}
		}
	}
}

func TestSettingsDialogStaysInsetAndDismisses(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv(storage.EnvHome, t.TempDir())
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Theme = mode
			if err := h.Svc.Settings.Save(settings); err != nil {
				t.Fatal(err)
			}
			h.App.ApplySettings(settings)
			h.pump()
			h.click(h.App.S.Settings.Title)
			if !h.App.settings.open || h.App.Main != PageWorkbench || !h.shows(h.App.S.Settings.ThemePreview) {
				t.Fatal("settings did not open over the workbench")
			}
			snap := h.D.Snapshot()
			bounds := settingsDialogBounds(t, h)
			wantW, wantH := settingsDialogSize(gfx.Rect{Width: float32(snap.Width), Height: float32(snap.Height)})
			if abs32(bounds.Width-wantW) > 2 || abs32(bounds.Height-wantH) > 2 {
				t.Fatalf("dialog size = %+v, want %g x %g", bounds, wantW, wantH)
			}
			if abs32(bounds.X-(float32(snap.Width)-bounds.Width)/2) > 2 || abs32(bounds.Y-(float32(snap.Height)-bounds.Height)/2) > 2 {
				t.Fatalf("dialog is not centered: %+v in %dx%d", bounds, snap.Width, snap.Height)
			}
			if bounds.Width > float32(snap.Width)-32 || bounds.Height > float32(snap.Height)-32 {
				t.Fatalf("dialog is not inset from the window: %+v", bounds)
			}
			settingsAssertLayout(t, h)

			if err := h.D.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			if h.App.settings.open || h.shows(h.App.S.Settings.ThemePreview) || h.App.Main != PageWorkbench {
				t.Fatal("Escape did not close the settings dialog")
			}

			h.click(h.App.S.Settings.Title)
			h.click("Close dialog")
			if h.App.settings.open || h.shows(h.App.S.Settings.ThemePreview) {
				t.Fatal("close button did not close the settings dialog")
			}

			h.click(h.App.S.Settings.Title)
			var history gfx.Rect
			for _, hit := range h.D.Snapshot().Hits {
				if hit.Label == h.App.S.Shell.History && hit.Bounds.X < RailWidth && hit.Bounds.Y >= TitlebarHeight {
					history = hit.Bounds
				}
			}
			if history.Width == 0 {
				t.Fatal("history rail button is missing")
			}
			if err := h.D.Click(history.X+history.Width/2, history.Y+history.Height/2); err != nil {
				t.Fatal(err)
			}
			if h.App.settings.open || h.App.Main != PageWorkbench {
				t.Fatalf("click outside fell through: open=%t main=%v", h.App.settings.open, h.App.Main)
			}
		})
	}
}

func sameRGB(a, b gfx.Color) bool {
	return abs32(a.Red-b.Red) < 0.02 && abs32(a.Green-b.Green) < 0.02 && abs32(a.Blue-b.Blue) < 0.02
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func settingsDialogBounds(t *testing.T, h *harness) gfx.Rect {
	t.Helper()
	snap := h.D.Snapshot()
	pad := h.App.theme.Metrics.PadSurface
	width, height := settingsDialogSize(gfx.Rect{Width: float32(snap.Width), Height: float32(snap.Height)})
	var close gfx.Rect
	for _, hit := range snap.Hits {
		if hit.Label != "Close dialog" || hit.Layer != settingsDialogLayer || hit.Bounds.X < close.X {
			continue
		}
		close = hit.Bounds
	}
	if close.Width == 0 {
		t.Fatal("settings dialog is not open")
	}
	return gfx.Rect{X: close.X + close.Width + pad - width, Y: close.Y - pad, Width: width, Height: height}
}

func snapshotOnLayer(snap app.Snapshot, layer uint16) app.Snapshot {
	var hits []gfx.Hit
	for _, hit := range snap.Hits {
		if hit.Layer == layer {
			hits = append(hits, hit)
		}
	}
	var texts []gfx.Text
	var widths []float32
	for i, text := range snap.Texts {
		if text.Layer != layer {
			continue
		}
		texts = append(texts, text)
		if i < len(snap.TextWidths) {
			widths = append(widths, snap.TextWidths[i])
		}
	}
	snap.Hits, snap.Texts, snap.TextWidths = hits, texts, widths
	return snap
}

func settingsClick(t *testing.T, h *harness, name string) {
	t.Helper()
	settingsReveal(t, h, name)
	dialog := settingsDialogBounds(t, h)
	for _, hit := range h.D.Snapshot().Hits {
		if !strings.HasPrefix(hit.Label, name) || hit.Layer != settingsDialogLayer {
			continue
		}
		b := hit.Bounds
		if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
			t.Fatal(err)
		}
		if b.X+b.Width/2 < dialog.X {
			t.Fatalf("clicked %q outside the settings dialog", name)
		}
		return
	}
	t.Fatalf("no settings control named %q", name)
}

func settingsReveal(t *testing.T, h *harness, label string) {
	t.Helper()
	dialog := settingsDialogBounds(t, h)
	x := dialog.X + dialog.Width*0.72
	y := dialog.Y + dialog.Height*0.62
	metrics := h.App.theme.Metrics
	top := dialog.Y + metrics.PadSurface + metrics.FontSizeM + 3 + metrics.GapItem*3
	bottom := top + h.App.settings.dialogBody
	for range 24 {
		var hit gfx.Hit
		found := false
		for _, candidate := range h.D.Snapshot().Hits {
			if candidate.Label != label || candidate.Layer != settingsDialogLayer {
				continue
			}
			hit = candidate
			found = true
			break
		}
		if found && hit.Bounds.Height >= metrics.ControlHeight-1 && hit.Bounds.Y >= top && hit.Bounds.Y+hit.Bounds.Height <= bottom {
			return
		}
		delta := float32(220)
		if found && hit.Bounds.Y < top {
			delta = -220
		}
		if err := h.D.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: delta, Precise: true}); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatalf("%q is not reachable in the settings dialog", label)
}

func settingsAssertLayout(t *testing.T, h *harness) {
	t.Helper()
	for _, problem := range headless.CheckLayout(snapshotOnLayer(h.D.Snapshot(), settingsDialogLayer)) {
		t.Errorf("settings layout: %+v", problem)
	}
}

type settingsSaveFailure struct{ *fake.Settings }

func settingsShowsWrapped(h *harness, text string) bool {
	var painted strings.Builder
	for _, label := range h.D.Snapshot().Labels {
		painted.WriteString(label.Value)
	}
	// Wrapping may consume whitespace at a line boundary.
	return strings.Contains(strings.Join(strings.Fields(painted.String()), ""),
		strings.Join(strings.Fields(text), ""))
}

func (s *settingsSaveFailure) Save(model.Settings) error {
	return errors.New("settings cannot be saved")
}

func settingsAssertSelected(t *testing.T, h *harness, label string) {
	t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label && (hit.Selected || hit.Checked) {
			return
		}
	}
	t.Fatalf("%q is not selected", label)
}

func settingsAssertLimit(t *testing.T, h *harness, value string) {
	t.Helper()
	settingsAssertValue(t, h, h.App.S.Settings.HistoryLimit, value)
}

func settingsAssertValue(t *testing.T, h *harness, label, value string) {
	t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label && hit.Value == value {
			return
		}
	}
	t.Fatalf("%q does not show %q", label, value)
}

func settingsAssertChecked(t *testing.T, h *harness, label string, checked bool) {
	t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label && hit.Checked == checked {
			return
		}
	}
	t.Fatalf("%q does not have checked = %t", label, checked)
}

func settingsRepaint(t *testing.T, h *harness) {
	t.Helper()
	snapshot := h.D.Snapshot()
	if err := h.D.Resize(snapshot.Width, snapshot.Height); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsDialogCapture(t *testing.T) {
	dir := os.Getenv("APIX_SETTINGS_CAPTURE_DIR")
	if dir == "" {
		t.Skip("set APIX_SETTINGS_CAPTURE_DIR to render settings dialog screenshots")
	}
	sections := []struct {
		name string
		id   studioSettingsSection
	}{
		{"appearance", studioAppearance},
		{"general", studioGeneral},
		{"requests", studioRequests},
		{"responses", studioResponses},
		{"data", studioData},
		{"integrations", studioIntegrations},
		{"about", studioAbout},
	}
	sizes := []struct {
		name          string
		width, height int
	}{
		{"1440x900", 1440, 900},
		{"1280x720", 1280, 720},
	}
	for _, mode := range []string{"light", "dark"} {
		for _, size := range sizes {
			for _, section := range sections {
				h := studioFixture(t, "zh", mode)
				h.App.settings.section = section.id
				h.App.openSettings()
				page := ui.NewPage(ui.PageConfig{View: h.App.Page, Theme: &h.App.theme})
				session, err := headless.Open(ui.Configure(page, h.App.windowConfig(app.Config{Width: size.width, Height: size.height})), nil, headless.Options{Scale: 1})
				if err != nil {
					t.Fatal(err)
				}
				if err := session.Rest(); err != nil {
					session.Close()
					t.Fatal(err)
				}
				path := filepath.Join(dir, fmt.Sprintf("settings-%s-%s-%s.png", mode, size.name, section.name))
				err = session.Screenshot(path)
				session.Close()
				if err != nil {
					t.Fatal(err)
				}
				t.Log(path)
			}
		}
	}
}

func BenchmarkSettingsPagePaint(b *testing.B) {
	b.Setenv(storage.EnvHome, b.TempDir())
	a := New(fake.New())
	a.openSettings()
	page := ui.NewPage(ui.PageConfig{Theme: &a.theme})
	canvas := &gfx.Canvas{}
	canvas.SetMeasurer(func(value string, size, weight float32) float32 {
		return float32(len(value)) * size / 2
	})
	paint := func() {
		canvas.Reset()
		canvas.BeginFrame()
		page.Draw(canvas, ui.Rect{Width: 1280, Height: 800}, a.settingsPage)
		canvas.EndFrame()
	}
	for range 10 {
		paint()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		paint()
	}
}
