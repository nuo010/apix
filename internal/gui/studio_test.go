package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/store"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestStudioWorkbenchKeepsControlsAtMinimumWidth(t *testing.T) {
	for _, variant := range []struct{ lang, mode string }{{"zh", "light"}, {"en", "dark"}} {
		t.Run(variant.lang+"/"+variant.mode, func(t *testing.T) {
			h := studioFixture(t, variant.lang, variant.mode)
			studioResize(t, h, 1586, 992)
			h.click(h.App.S.Snippets.InfoPanel)
			labels := h.App.S
			if !h.shows(labels.Request.Details) {
				t.Fatal("wide workbench is missing request details")
			}
			studioResize(t, h, 960, 600)
			if h.shows(labels.Request.Details) || !h.shows("12345") {
				t.Fatal("compact layout did not drop the inspector and keep the parameters visible")
			}
			for _, label := range []string{labels.Request.URL, labels.Request.Send, labels.Request.Save} {
				hit := collectionLayoutHit(t, h, label)
				if hit.Bounds.Width < Space6 || hit.Bounds.X+hit.Bounds.Width > 960 {
					t.Fatalf("control %q is clipped: %+v", label, hit.Bounds)
				}
			}
			h.click(labels.Request.Send)
			h.waitFor("response", func() bool { return h.shows("200 OK") && !h.App.Active().Sending })
			h.click(labels.Response.ViewMode)
			h.click(labels.Response.Raw)
			if h.App.response.views[h.App.Active().ID].mode != responseRaw || !h.shows("success") {
				t.Fatal("compact workbench did not switch to the raw response")
			}
			h.click(labels.Shell.History)
			if h.App.Main != PageHistory {
				t.Fatal("rail did not open history")
			}
		})
	}
}

func TestStudioEnvironmentFilterAndAutoSave(t *testing.T) {
	h := studioFixture(t, "en", "light")
	studioResize(t, h, 1586, 992)
	labels := h.App.S.Env
	h.click(h.App.S.Shell.Environments)
	h.typeInto(labels.Filter, "prod")
	if slices.Contains(h.hitLabels(), "Development") || !slices.Contains(h.hitLabels(), "Production") || !h.shows(labels.Key) {
		t.Fatal("the environment filter or variable table did not update")
	}
	envAction(h, "Production", labels.SetActive)
	if h.Svc.Settings.Get().ActiveEnvID != "prod" {
		t.Fatal("the environment menu did not activate the selected environment")
	}
	collectionsReplace(h, h.App.S.Common.Value, "https://api.example.test/v2")
	h.App.commitVariableEditor()
	env, _ := h.Svc.Environments.Get("prod")
	if env.Variables[0].Value != "https://api.example.test/v2" || h.App.env.current().dirty() {
		t.Fatal("variable edit was not saved")
	}
}

func TestStudioSettingsPreviewPreservesDraft(t *testing.T) {
	h := studioFixture(t, "en", "classic:light")
	studioResize(t, h, 1586, 992)
	draft := h.App.Active()
	draft.Dirty = true
	labels := h.App.S.Settings
	h.click(labels.Title)
	if !h.shows(labels.ThemePreview) || h.shows("Interface style") || h.shows("Classic desktop") {
		t.Fatal("appearance page should offer only the current layout's theme controls")
	}
	h.click(fmt.Sprintf(labels.PreviewTheme, labels.Dark))
	if !h.App.Dark() || h.Svc.Settings.Get().Theme != "dark" {
		t.Fatal("preview tile did not persist the selected appearance")
	}
	h.click(labels.Requests)
	if !h.shows(labels.Timeout) || h.shows(labels.ThemePreview) {
		t.Fatal("settings navigation did not switch sections")
	}
	h.click(h.App.S.Shell.APIs)
	if h.App.Active() != draft || !draft.Dirty {
		t.Fatal("changing appearance lost the open request draft")
	}
}

func TestLegacyAppearanceLoadsInStudio(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(storage.EnvHome, dir)
	local, err := store.Open(dir)
	authMust(t, err)
	svc := fake.New()
	svc.Settings = local.Settings()
	settings := svc.Settings.Get()
	settings.Theme = "classic:system"
	authMust(t, svc.Settings.Save(settings))
	h := newHarness(t, svc)
	for _, appearance := range []app.Appearance{app.AppearanceDark, app.AppearanceLight} {
		h.D.SetSystemAppearance(appearance)
		settingsRepaint(t, h)
		if h.D.NativeAppearance() != appearance || svc.Settings.Get().Theme != "classic:system" {
			t.Fatal("loading legacy settings did not preserve system appearance")
		}
	}
	titlebarOpenMenu(t, h, h.App.S.Titlebar.Theme)
	titlebarChooseMenu(t, h, h.App.S.Titlebar.DarkAppearance)
	reloaded, err := store.Open(dir)
	authMust(t, err)
	svc.Settings = reloaded.Settings()
	restarted := newHarness(t, svc)
	if !restarted.App.Dark() || svc.Settings.Get().Theme != "dark" {
		t.Fatal("appearance change did not persist as a plain mode")
	}
	studioResize(t, restarted, 1586, 992)
	if restarted.shows(restarted.App.S.Request.Details) {
		t.Fatal("legacy settings unexpectedly opened the request details panel")
	}
}

func TestRequestInspectorDefaultsClosedForExistingSettings(t *testing.T) {
	for _, contents := range []string{`{}`, `{"theme":"dark","language":"en","hideRequestInspector":false}`, `{"showRequestInspector":false}`} {
		t.Run(contents, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv(storage.EnvHome, dir)
			authMust(t, os.WriteFile(filepath.Join(dir, "settings.json"), []byte(contents), 0o600))
			local, err := store.Open(dir)
			authMust(t, err)
			svc := fake.New()
			svc.Settings = local.Settings()
			h := newHarness(t, svc)
			studioResize(t, h, 1586, 992)
			if h.shows(h.App.S.Request.Details) || h.App.showRequestInspector || svc.Settings.Get().ShowRequestInspector {
				t.Fatal("loading existing settings opened request details without an explicit choice")
			}
		})
	}
}

func TestStudioRequestInspectorHidePersistsAndReopensInSettings(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv(storage.EnvHome, dir)
			local, err := store.Open(dir)
			authMust(t, err)
			svc := fake.New()
			svc.Settings = local.Settings()
			s := svc.Settings.Get()
			s.Language = lang
			authMust(t, svc.Settings.Save(s))

			h := newHarness(t, svc)
			studioResize(t, h, 1586, 992)
			if h.shows(h.App.S.Request.Details) {
				t.Fatal("wide workbench should keep request details closed by default")
			}
			h.click(h.App.S.Snippets.InfoPanel)
			if !h.shows(h.App.S.Request.Details) || !svc.Settings.Get().ShowRequestInspector {
				t.Fatal("explicitly opening request details did not persist")
			}
			h.click(h.App.S.Request.HideDetails)
			if h.shows(h.App.S.Request.Details) {
				t.Fatal("clicking hide button did not hide request details panel")
			}
			if svc.Settings.Get().ShowRequestInspector {
				t.Fatal("closing request details panel did not persist")
			}

			// Restart app from disk and confirm the hidden choice is remembered.
			reloaded, err := store.Open(dir)
			authMust(t, err)
			svc2 := fake.New()
			svc2.Settings = reloaded.Settings()
			h2 := newHarness(t, svc2)
			studioResize(t, h2, 1586, 992)
			if h2.shows(h2.App.S.Request.Details) {
				t.Fatal("restarted app did not remember hidden request details panel")
			}

			// Open Settings -> Appearance, verify switch is unchecked, toggle it back on.
			h2.click(h2.App.S.Settings.Title)
			settingsAssertChecked(t, h2, h2.App.S.Settings.ShowRequestInspector, false)
			h2.click(h2.App.S.Settings.ShowRequestInspector)
			settingsAssertChecked(t, h2, h2.App.S.Settings.ShowRequestInspector, true)
			if !svc2.Settings.Get().ShowRequestInspector {
				t.Fatal("enabling request details panel in settings did not persist")
			}

			// Return to workbench and verify panel is visible again.
			h2.click(h2.App.S.Shell.APIs)
			if !h2.shows(h2.App.S.Request.Details) {
				t.Fatal("workbench did not show request details panel after re-enabling in settings")
			}

			// Restart again and confirm visible state persists.
			reloaded2, err := store.Open(dir)
			authMust(t, err)
			svc3 := fake.New()
			svc3.Settings = reloaded2.Settings()
			h3 := newHarness(t, svc3)
			studioResize(t, h3, 1586, 992)
			if !h3.shows(h3.App.S.Request.Details) {
				t.Fatal("restarted app did not remember re-enabled request details panel")
			}
		})
	}
}

func TestStudioRailNavigationOrder(t *testing.T) {
	for _, variant := range []struct{ lang, mode string }{{"zh", "light"}, {"en", "dark"}} {
		t.Run(variant.lang+"/"+variant.mode, func(t *testing.T) {
			t.Setenv(storage.EnvHome, t.TempDir())
			h := studioFixture(t, variant.lang, variant.mode)
			labels := h.App.S
			previousY := float32(-1)
			for _, label := range []string{labels.Shell.APIs, labels.Shell.Environments, labels.GlobalParameters.Title, labels.LoadTestPro.Title, labels.Shell.History, labels.Settings.Title} {
				found := false
				for _, hit := range h.D.Snapshot().Hits {
					if hit.Label != label || hit.Bounds.X >= RailWidth || hit.Bounds.Y < TitlebarHeight {
						continue
					}
					if hit.Bounds.Y <= previousY {
						t.Fatalf("rail item %q is out of order: y=%v, previous=%v", label, hit.Bounds.Y, previousY)
					}
					previousY, found = hit.Bounds.Y, true
					break
				}
				if !found {
					t.Fatalf("rail item %q is missing", label)
				}
			}
		})
	}
}

func TestStudioRailVisibilitySettingsPersistAndReset(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv(storage.EnvHome, dir)
			local, err := store.Open(dir)
			authMust(t, err)
			svc := fake.New()
			svc.Settings = local.Settings()
			s := svc.Settings.Get()
			s.Language = lang
			authMust(t, svc.Settings.Save(s))

			h := newHarness(t, svc)
			studioResize(t, h, 1440, 900)
			// Core optional items are shown by default; experimental items are hidden by default.
			for _, label := range []string{h.App.S.Shell.Environments, h.App.S.Shell.History} {
				if !railShowsItem(h, label) {
					t.Fatalf("core rail item %q should be visible by default", label)
				}
			}
			for _, label := range []string{
				h.App.S.MockServer.Title, h.App.S.Functional.Title,
			} {
				if railShowsItem(h, label) {
					t.Fatalf("experimental rail item %q should be hidden by default", label)
				}
			}

			// Open Settings -> General: verify defaults, experimental tooltips, and toggle persistence.
			h.click(h.App.S.Settings.Title)
			h.click(h.App.S.Settings.General)
			historySwitch := fmt.Sprintf(h.App.S.Settings.ShowRailItem, h.App.S.Shell.History)
			mockSwitch := fmt.Sprintf(h.App.S.Settings.ShowRailItem, h.App.S.MockServer.Title)
			funcSwitch := fmt.Sprintf(h.App.S.Settings.ShowRailItem, h.App.S.Functional.Title)
			settingsAssertChecked(t, h, historySwitch, true)
			settingsAssertChecked(t, h, mockSwitch, false)
			settingsAssertChecked(t, h, funcSwitch, false)

			// Experimental items show a visible badge and expose the "Experimental" / "实验性" tooltip on hover;
			// non-experimental items do not.
			countLabel := func(text string) int {
				n := 0
				for _, l := range h.D.Snapshot().Labels {
					if l.Value == text {
						n++
					}
				}
				return n
			}
			if got := countLabel(h.App.S.Settings.Experimental); got != 2 {
				t.Fatalf("visible experimental badges = %d, want 2", got)
			}
			for _, hit := range h.D.Snapshot().Hits {
				if hit.Label == mockSwitch {
					if hit.Hint != h.App.S.Settings.Experimental {
						t.Fatalf("experimental switch hint = %q, want %q", hit.Hint, h.App.S.Settings.Experimental)
					}
					authMust(t, h.D.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2))
					authMust(t, h.D.Advance(time.Second))
					if got := countLabel(h.App.S.Settings.Experimental); got != 3 {
						t.Fatalf("hovering %q: experimental label count = %d, want 3 (2 badges + 1 tooltip)", mockSwitch, got)
					}
				}
				if hit.Label == historySwitch && hit.Hint != "" {
					t.Fatalf("non-experimental switch %q should not have tooltip, got %q", historySwitch, hit.Hint)
				}
			}

			// Enable Mock and functional tests, hide History.
			h.click(mockSwitch)
			h.click(funcSwitch)
			h.click(historySwitch)
			settingsAssertChecked(t, h, mockSwitch, true)
			settingsAssertChecked(t, h, funcSwitch, true)
			settingsAssertChecked(t, h, historySwitch, false)
			if !railShowsItem(h, h.App.S.MockServer.Title) || !railShowsItem(h, h.App.S.Functional.Title) {
				t.Fatal("enabled experimental rail items are not shown in the rail")
			}
			if railShowsItem(h, h.App.S.Shell.History) {
				t.Fatal("hidden History rail item is still shown in the rail")
			}
			if !railShowsItem(h, h.App.S.Shell.APIs) {
				t.Fatal("APIs rail item must remain visible")
			}
			if !railShowsItem(h, h.App.S.Settings.Title) {
				t.Fatal("Settings button must remain visible in the rail")
			}
			saved := svc.Settings.Get().HiddenRail
			if !saved.ShowMockServer || !saved.ShowFunctional || !saved.History {
				t.Fatalf("unexpected persisted HiddenRail: %+v", saved)
			}

			// Restart from disk and confirm customized rail visibility is preserved.
			reloaded, err := store.Open(dir)
			authMust(t, err)
			svc2 := fake.New()
			svc2.Settings = reloaded.Settings()
			h2 := newHarness(t, svc2)
			studioResize(t, h2, 1440, 900)
			if !railShowsItem(h2, h2.App.S.MockServer.Title) || !railShowsItem(h2, h2.App.S.Functional.Title) {
				t.Fatal("restarted app did not remember enabled experimental rail items")
			}
			if railShowsItem(h2, h2.App.S.Shell.History) {
				t.Fatal("restarted app did not remember hidden History rail item")
			}
			if !railShowsItem(h2, h2.App.S.Shell.Environments) {
				t.Fatal("non-hidden rail item disappeared after restart")
			}

			// Reset to defaults in Settings -> General and verify defaults return (core ON, experimental OFF).
			h2.click(h2.App.S.Settings.Title)
			h2.click(h2.App.S.Settings.General)
			h2.click(h2.App.S.Settings.ResetRail)
			if railShowsItem(h2, h2.App.S.MockServer.Title) || railShowsItem(h2, h2.App.S.Functional.Title) {
				t.Fatal("resetting rail visibility did not hide experimental items")
			}
			if !railShowsItem(h2, h2.App.S.Shell.History) {
				t.Fatal("resetting rail visibility did not restore History")
			}
			if svc2.Settings.Get().HiddenRail.AnyHidden() {
				t.Fatalf("reset did not clear HiddenRail: %+v", svc2.Settings.Get().HiddenRail)
			}
		})
	}
}

func TestStudioRailContextMenuTogglesAndLeavesHiddenActivePage(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := studioFixture(t, "zh", "light")
	studioResize(t, h, 1440, 900)

	// Enable MockServer via right-click context menu first, then navigate to it and hide it again.
	clickContextMenuItem := func(label string) {
		authMust(t, h.D.ClickButton(RailWidth/2, 700, gfx.PointerButtonSecondary))
		h.pump()
		if !h.shows(h.App.S.Settings.CustomizeRail) {
			t.Fatalf("rail context menu did not open; hits=%v", h.hitLabels())
		}
		inMenu, clicked := false, false
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Label == "Dismiss menu" {
				inMenu = true
				continue
			}
			if inMenu && hit.Label == label {
				authMust(t, h.D.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2))
				clicked = true
				break
			}
		}
		if !clicked {
			t.Fatalf("%q item not found in rail context menu; hits=%v", label, h.hitLabels())
		}
	}

	clickContextMenuItem(h.App.S.MockServer.Title)
	if !railShowsItem(h, h.App.S.MockServer.Title) {
		t.Fatal("MockServer rail button was not enabled via context menu")
	}
	h.click(h.App.S.MockServer.Title)
	if h.App.Main != PageMockServer {
		t.Fatalf("Main = %v, want PageMockServer", h.App.Main)
	}

	clickContextMenuItem(h.App.S.MockServer.Title)
	if railShowsItem(h, h.App.S.MockServer.Title) {
		t.Fatal("MockServer rail button was not hidden via context menu")
	}
	if h.App.Main != PageWorkbench || h.App.Section != SectionAPIs {
		t.Fatalf("hiding active page did not return to APIs workbench: main=%v section=%v", h.App.Main, h.App.Section)
	}
	if h.Svc.Settings.Get().HiddenRail.ShowMockServer {
		t.Fatal("hiding via context menu did not persist HiddenRail.ShowMockServer=false")
	}

	// Right-click again and choose Customize in Settings to open Settings -> Appearance.
	authMust(t, h.D.ClickButton(RailWidth/2, 700, gfx.PointerButtonSecondary))
	h.pump()
	h.click(h.App.S.Settings.CustomizeRail)
	if !h.App.settings.open || h.App.settings.section != studioAppearance {
		t.Fatalf("Customize in Settings did not open Settings Appearance: open=%t section=%v", h.App.settings.open, h.App.settings.section)
	}
}

func railShowsItem(h *harness, label string) bool {
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label && hit.Bounds.X < RailWidth && hit.Bounds.Y >= TitlebarHeight {
			return true
		}
	}
	return false
}

func railSelected(h *harness, label string) bool {
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label && hit.Role == gfx.RoleButton && hit.Bounds.X >= 0 && hit.Bounds.X < RailWidth &&
			hit.Bounds.Y >= TitlebarHeight && hit.Bounds.Width == railButtonSize && hit.Bounds.Height == railButtonSize && hit.Selected {
			return true
		}
	}
	return false
}

func TestSettingsDialogKeepsNavigationSelectionConsistent(t *testing.T) {
	h := studioFixture(t, "zh", "light")
	settingsSelected := func() bool { return railSelected(h, h.App.S.Settings.Title) }
	h.click(h.App.S.Shell.History)
	h.pump()
	if !railSelected(h, h.App.S.Shell.History) {
		t.Fatal("history rail item is not selected before opening settings")
	}

	h.App.openSettings()
	settingsRepaint(h.t, h)
	h.pump()
	if railSelected(h, h.App.S.Shell.History) {
		t.Fatal("history rail item stays selected while settings dialog is open")
	}
	if !railShowsItem(h, h.App.S.Settings.Title) {
		t.Fatal("settings button is missing from the rail")
	}
	if !settingsSelected() {
		t.Fatal("rail settings button is not selected while its dialog is open")
	}

	h.App.settings.open = false
	settingsRepaint(h.t, h)
	h.pump()
	if !railSelected(h, h.App.S.Shell.History) {
		t.Fatal("history rail item is not selected after closing settings")
	}
	if settingsSelected() {
		t.Fatal("rail settings button stays selected after closing settings")
	}
}

func studioFixture(t *testing.T, lang, mode string) *harness {
	t.Helper()
	svc := fake.New()
	settings := model.DefaultSettings()
	settings.Language, settings.Theme = lang, mode
	authMust(t, svc.Settings.Save(settings))
	request := model.NewRequest("user-info")
	request.Name, request.URL = "Get user info", "https://api.example.test/user/info"
	request.Params = []model.KV{{Key: "userId", Value: "12345"}}
	collection := model.Collection{Version: model.SchemaVersion, ID: "demo", Name: "API examples", Items: []model.Item{
		{ID: request.ID, Name: request.Name, Type: model.ItemRequest, Request: &request},
	}}
	authMust(t, svc.Collections.Save(collection))
	svc.Requests.(*fake.Requests).Fn = func(context.Context, model.Request) (model.Response, error) {
		return studioResponseFixture(), nil
	}
	h := newHarness(t, svc)
	h.App.OpenRequest(request, collection.ID)
	for _, env := range []model.Environment{
		{ID: "prod", Name: "Production", Variables: []model.KV{{Key: "baseURL", Value: "https://api.example.test", Description: "API base URL"}}},
		{ID: "dev", Name: "Development", Variables: []model.KV{{Key: "baseURL", Value: "https://dev.example.test"}}},
	} {
		authMust(t, h.Svc.Environments.Save(env))
	}
	return h
}

func studioResponseFixture() model.Response {
	body := []byte(`{"code":0,"message":"success","data":{"id":12345,"name":"apix"}}`)
	return model.Response{StatusCode: 200, Status: "200 OK", Body: body, Size: int64(len(body)), Duration: 56 * time.Millisecond}
}

func studioResize(t *testing.T, h *harness, width, height int) {
	t.Helper()
	authMust(t, h.D.Resize(width, height))
	h.pump()
}

func TestRequestEditorHeadlessCapture(t *testing.T) {
	dir := os.Getenv("APIX_REQUEST_CAPTURE_DIR")
	if dir == "" {
		t.Skip("set APIX_REQUEST_CAPTURE_DIR to render request editor screenshots")
	}
	for _, theme := range []string{"light", "dark"} {
		for _, section := range []requestSection{requestParams, requestHeaders, requestBody} {
			h := studioFixture(t, "zh", theme)
			tab := h.App.Active()
			tab.Request.Headers = []model.KV{{Key: "User-Agent", Value: "apix"}, {Key: "X-Trace", Value: "demo"}, {Key: "Content-Type", Value: "application/json"}}
			tab.Request.Body = model.Body{Mode: model.BodyJSON, Text: "{\n  \"method\": \"POST\",\n  \"path\": \"/\",\n  \"query\": {\n    \"userId\": \"12345\"\n  },\n  \"body\": {\n    \"name\": \"apix\"\n  }\n}"}
			h.App.requestTab(tab).section = section
			response := studioResponseFixture()
			tab.Response = &response
			page := ui.NewPage(ui.PageConfig{View: h.App.Page, Theme: &h.App.theme})
			session, err := headless.Open(ui.Configure(page, h.App.windowConfig(app.Config{Width: 1280, Height: 800})), nil, headless.Options{Scale: 1})
			authMust(t, err)
			path := filepath.Join(dir, fmt.Sprintf("request-%s-%d.png", theme, section))
			err = session.Screenshot(path)
			session.Close()
			authMust(t, err)
			t.Log(path)
		}
	}
}

func TestStudioHeadlessCapture(t *testing.T) {
	dir := os.Getenv("APIX_THEME_CAPTURE_DIR")
	if dir == "" {
		t.Skip("set APIX_THEME_CAPTURE_DIR to render theme screenshots")
	}
	for _, variant := range []struct {
		name, mode    string
		section       Section
		page          MainPage
		width, height int
	}{
		{"workbench", "light", SectionAPIs, PageWorkbench, 1586, 992},
		{"settings", "dark", SectionAPIs, PageWorkbench, 1440, 900},
		{"environments", "light", SectionEnvironments, PageWorkbench, 1586, 992},
		{"compact", "dark", SectionAPIs, PageWorkbench, 960, 600},
	} {
		h := studioFixture(t, "zh", variant.mode)
		env := h.Svc.Settings.Get()
		env.ActiveEnvID = "dev"
		authMust(t, h.Svc.Settings.Save(env))
		h.App.Section, h.App.Main = variant.section, variant.page
		if variant.name == "settings" {
			h.App.openSettings()
		}
		response := studioResponseFixture()
		h.App.Active().Response = &response
		page := ui.NewPage(ui.PageConfig{View: h.App.Page, Theme: &h.App.theme})
		session, err := headless.Open(ui.Configure(page, h.App.windowConfig(app.Config{Width: variant.width, Height: variant.height})), nil, headless.Options{Scale: 1})
		authMust(t, err)
		path := filepath.Join(dir, "studio-"+variant.name+".png")
		err = session.Screenshot(path)
		session.Close()
		authMust(t, err)
		t.Log(path)
	}
}
