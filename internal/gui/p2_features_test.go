package gui

import (
	"context"
	"strings"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/headless"
)

func TestP2PagesLayoutClean(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	pages := []struct {
		name string
		page MainPage
	}{
		{name: "mockserver", page: PageMockServer},
		{name: "functional", page: PageFunctional},
	}
	for _, themeName := range []string{"light", "dark"} {
		for _, tc := range pages {
			t.Run(themeName+"/"+tc.name, func(t *testing.T) {
				h := newHarness(t)
				settings := model.DefaultSettings()
				settings.Theme = themeName
				if err := h.Svc.Settings.Save(settings); err != nil {
					t.Fatal(err)
				}
				h.App.ApplySettings(settings)
				h.App.Main = tc.page
				h.pump()
				if problems := headless.CheckLayout(h.D.Snapshot()); len(problems) > 0 {
					t.Fatalf("layout problems on %s (%s): %+v", tc.name, themeName, problems)
				}
			})
		}
	}
}

func enableAllExperimentalRail(t *testing.T, h *harness) {
	t.Helper()
	s := h.Svc.Settings.Get()
	s.HiddenRail.ShowMockServer = true
	s.HiddenRail.ShowFunctional = true
	s.HiddenRail.ShowLoadTest = true
	if err := h.Svc.Settings.Save(s); err != nil {
		t.Fatal(err)
	}
	h.App.ApplySettings(s)
	if err := h.D.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
}

func TestMockServerGUICreateStartStopAndCopyCLI(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	enableAllExperimentalRail(t, h)
	h.click(h.App.S.MockServer.Title)
	if h.App.Main != PageMockServer {
		t.Fatal("did not navigate to Mock Server page")
	}

	h.click(h.App.S.MockServer.NewServer)
	h.pump()
	if len(h.App.mockserver.servers) != 1 {
		t.Fatalf("expected 1 mock server, got %d", len(h.App.mockserver.servers))
	}

	// Use port 0 so Start never collides in CI.
	h.App.mockserver.portText = "0"
	h.click(h.App.S.MockServer.Start)
	h.pump()
	addr, running := h.App.mockserver.mgr.Running(h.App.mockserver.selectedID)
	if !running || addr == "" {
		t.Fatal("mock server did not start from GUI")
	}
	t.Cleanup(h.App.mockserver.mgr.StopAll)

	h.click(h.App.S.MockServer.CopyCLI)
	h.pump()
	if !strings.Contains(h.D.Clipboard(), "apix-mock") {
		t.Fatalf("expected apix-mock CLI in clipboard, got %q", h.D.Clipboard())
	}

	h.click(h.App.S.MockServer.Stop)
	h.pump()
	if _, stillRunning := h.App.mockserver.mgr.Running(h.App.mockserver.selectedID); stillRunning {
		t.Fatal("mock server did not stop from GUI")
	}
}

func TestMCPQuickCopyGUI(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Integrations)
	h.click(h.App.S.MCP.CopyConfig)
	h.pump()
	if !strings.Contains(h.D.Clipboard(), `"apix-mcp"`) {
		t.Fatalf("expected MCP client config in clipboard, got %q", h.D.Clipboard())
	}
}

func TestFunctionalSuiteGUIRun(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	svc := fake.New()
	req := model.NewRequest("req-1")
	req.Name = "Health"
	req.URL = "http://example.test/health"
	req.TestScript = `pm.test("ok", function() { pm.response.to.have.status(200); });`
	if err := svc.Collections.Save(model.Collection{
		Version: model.SchemaVersion,
		ID:      "col-1",
		Name:    "Core",
		Items:   []model.Item{{ID: req.ID, Name: req.Name, Type: model.ItemRequest, Request: &req}},
	}); err != nil {
		t.Fatal(err)
	}
	svc.Requests.(*fake.Requests).Fn = func(context.Context, model.Request) (model.Response, error) {
		return model.Response{StatusCode: 200, Status: "200 OK", Body: []byte(`{"ok":true}`)}, nil
	}

	h := newHarness(t, svc)
	enableAllExperimentalRail(t, h)
	h.click(h.App.S.Functional.Title)
	if h.App.Main != PageFunctional {
		t.Fatal("did not navigate to Functional Tests page")
	}

	h.click(h.App.S.Functional.NewSuite)
	h.pump()
	h.click(h.App.S.Functional.AddStep)
	h.pump()
	if len(h.App.functional.draft.Steps) != 1 {
		t.Fatalf("expected 1 step, got %d", len(h.App.functional.draft.Steps))
	}

	h.click(h.App.S.Functional.Run)
	h.waitFor("functional report", func() bool { return h.App.functional.report != nil })
	if h.App.functional.report.PassedSteps != 1 || h.App.functional.report.PassedAssertions != 1 {
		t.Fatalf("unexpected functional report: %+v", h.App.functional.report)
	}

	h.click(h.App.S.Functional.CopyCLI)
	h.pump()
	if !strings.Contains(h.D.Clipboard(), "apix-functional") {
		t.Fatalf("expected apix-functional CLI in clipboard, got %q", h.D.Clipboard())
	}
}
