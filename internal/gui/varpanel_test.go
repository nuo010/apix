package gui

import (
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
)

func varPanelFixture(t *testing.T) (service.Services, string, model.Request) {
	t.Helper()
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	col, err := svc.Collections.Create("Commerce")
	if err != nil {
		t.Fatal(err)
	}
	col.Variables = []model.KV{{Key: "base", Value: "https://api.test"}}
	if err := svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	env, err := svc.Environments.Create("Staging")
	if err != nil {
		t.Fatal(err)
	}
	env.Variables = []model.KV{
		{Key: "host", Value: "api.test"},
		{Key: "unused", Value: "zzz"},
	}
	if err := svc.Environments.Save(env); err != nil {
		t.Fatal(err)
	}
	if col.EnvironmentScope == nil {
		col.EnvironmentScope = &model.CollectionEnvironmentScope{}
	}
	col.EnvironmentScope.VisibleIDs = []string{env.ID}
	col.EnvironmentScope.ActiveID = env.ID
	if err := svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	settings := svc.Settings.Get()
	settings.ActiveEnvID = env.ID
	if err := svc.Settings.Save(settings); err != nil {
		t.Fatal(err)
	}
	r := model.NewRequest("req-var")
	r.Name, r.URL = "Var demo", "https://{{host}}/v1"
	r.Body.Mode = model.BodyJSON
	r.Body.Text = `{"id":"{{$uuid}}","base":"{{base}}"}`
	saved, err := svc.Collections.SaveRequest(col.ID, "", r)
	if err != nil {
		t.Fatal(err)
	}
	return svc, col.ID, saved
}

func varPanelOpenTab(t *testing.T, h *harness, colID string, req model.Request) {
	t.Helper()
	h.App.OpenRequest(req, colID)
	h.pump()
}

func varPanelClick(t *testing.T, h *harness, label string) {
	t.Helper()
	h.click(label)
	h.pump()
}

func varPanelOpen(t *testing.T, h *harness) {
	t.Helper()
	varPanelClick(t, h, h.App.S.VarPanel.Rail)
	if !h.App.varPanelOpen || !h.shows(h.App.S.VarPanel.Title) {
		t.Fatal("rail toggle did not open the variables panel")
	}
}

// varPanelHasRow matches a row button exactly, so request text elsewhere on
// screen (URL, body) cannot satisfy the assertion.
func varPanelHasRow(h *harness, key string) bool {
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == key {
			return true
		}
	}
	return false
}

func TestVarPanelSectionsBadgesAndCounts(t *testing.T) {
	svc, colID, req := varPanelFixture(t)
	h := newHarness(t, svc)
	varPanelOpenTab(t, h, colID, req)
	if err := h.App.ensureP1().globals.Set("greeting", "hello"); err != nil {
		t.Fatal(err)
	}
	varPanelOpen(t, h)
	l := h.App.S.VarPanel
	for _, want := range []string{
		l.Env + " (2)", l.Collection + " (1)", l.Global + " (1)", l.Builtins + " (9)",
		"api.test", "https://api.test", "greeting", "hello",
		"生成全局唯一标识", "随机小写字母",
	} {
		if !h.shows(want) {
			t.Fatalf("panel missing %q; labels %q", want, h.hitLabels())
		}
	}
	for _, key := range []string{"host", "base", "greeting", "$guid", "$randomAlphaNumeric"} {
		if !varPanelHasRow(h, key) {
			t.Fatalf("panel missing row %q", key)
		}
	}
}

func TestVarPanelUsedScopeFiltersRows(t *testing.T) {
	svc, colID, req := varPanelFixture(t)
	h := newHarness(t, svc)
	varPanelOpenTab(t, h, colID, req)
	varPanelOpen(t, h)
	varPanelClick(t, h, h.App.S.VarPanel.Used)
	for _, want := range []string{"host", "base", "$uuid"} {
		if !varPanelHasRow(h, want) {
			t.Fatalf("used scope dropped referenced variable %q", want)
		}
	}
	for _, absent := range []string{"unused", "$guid", "$randomInt"} {
		if varPanelHasRow(h, absent) {
			t.Fatalf("used scope kept unreferenced row %q", absent)
		}
	}
	if h.shows("zzz") {
		t.Fatal("used scope kept an unreferenced value")
	}
	varPanelClick(t, h, h.App.S.VarPanel.All)
	if !varPanelHasRow(h, "unused") || !varPanelHasRow(h, "$guid") {
		t.Fatal("switching back to all variables did not restore rows")
	}
}

func TestVarPanelUsedScopeEmptyState(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	varPanelOpen(t, h)
	varPanelClick(t, h, h.App.S.VarPanel.Used)
	if !h.shows(h.App.S.VarPanel.EmptyUsed) || varPanelHasRow(h, "$guid") {
		t.Fatal("unused request did not show the empty state")
	}
}

func TestVarPanelCopyValueAndToken(t *testing.T) {
	svc, colID, req := varPanelFixture(t)
	h := newHarness(t, svc)
	varPanelOpenTab(t, h, colID, req)
	varPanelOpen(t, h)
	varPanelClick(t, h, "host")
	if got := h.D.Clipboard(); got != "api.test" || !h.shows(h.App.S.VarPanel.Copied) {
		t.Fatalf("value copy: clipboard %q", got)
	}
	varPanelClick(t, h, "$uuid")
	if got := h.D.Clipboard(); got != "{{$uuid}}" {
		t.Fatalf("builtin copy: clipboard %q, want {{$uuid}}", got)
	}
}

func TestVarPanelRefreshRereadsAndCollapseCloses(t *testing.T) {
	svc, colID, req := varPanelFixture(t)
	h := newHarness(t, svc)
	varPanelOpenTab(t, h, colID, req)
	varPanelOpen(t, h)
	env, _ := svc.Environments.Get(h.Svc.Settings.Get().ActiveEnvID)
	env.Variables = append(env.Variables, model.KV{Key: "added", Value: "late"})
	if err := svc.Environments.Save(env); err != nil {
		t.Fatal(err)
	}
	h.pump()
	if h.shows("added") {
		t.Fatal("panel rebuilt without refresh; cache key ignored")
	}
	varPanelClick(t, h, h.App.S.VarPanel.Refresh)
	if !h.shows("added") || !h.shows(h.App.S.VarPanel.Env+" (3)") || !h.shows(h.App.S.VarPanel.Refreshed) {
		t.Fatal("refresh did not reread variables and toast")
	}
	varPanelClick(t, h, h.App.S.VarPanel.Collapse)
	if h.App.varPanelOpen || h.shows(h.App.S.VarPanel.Title) {
		t.Fatal("collapse button did not close the panel")
	}
	varPanelOpen(t, h)
	if !h.shows("added") {
		t.Fatal("reopened panel lost the refreshed values")
	}
}

func TestVarPanelEnglish(t *testing.T) {
	svc, colID, req := varPanelFixture(t)
	settings := svc.Settings.Get()
	settings.Language = "en"
	if err := svc.Settings.Save(settings); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	varPanelOpenTab(t, h, colID, req)
	varPanelOpen(t, h)
	for _, want := range []string{"Variables in request", "Environment variables (2)", "Built-in functions (9)", "Random UUID"} {
		if !h.shows(want) {
			t.Fatalf("English panel missing %q", want)
		}
	}
}
