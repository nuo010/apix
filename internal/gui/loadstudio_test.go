package gui

import (
	"testing"

	"github.com/apix/apix/internal/loadtest"
	"github.com/apix/apix/internal/model"
)

func TestLoadStudioRailOpensSeparatePage(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)

	h.click(h.App.S.LoadTestPro.Title)
	h.pump()
	if h.App.Main != PageLoadStudio {
		t.Fatalf("Main = %v, want PageLoadStudio", h.App.Main)
	}
	if !h.App.loadStudio.loaded || len(h.App.loadStudio.doc.Scenes) == 0 {
		t.Fatal("load studio did not create a default scene")
	}
}

func TestLoadStudioRailIndependentFromLegacy(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	enableAllExperimentalRail(t, h)

	h.click(h.App.S.P3.LoadTestTitle)
	h.pump()
	if h.App.Main != PageLoadTest {
		t.Fatalf("legacy: Main = %v", h.App.Main)
	}
	h.click(h.App.S.LoadTestPro.Title)
	h.pump()
	if h.App.Main != PageLoadStudio {
		t.Fatalf("studio: Main = %v", h.App.Main)
	}
	if h.App.loadstudioConfigExists() {
		t.Fatal("opening the page should not write a config file")
	}
}

func (a *App) loadstudioConfigExists() bool {
	doc, err := loadStudioConfig()
	return err == nil && len(doc.Scenes) > 0
}

func TestLoadStudioScenePlanModes(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	_ = h

	cases := []struct {
		mode           loadtest.LoadMode
		at0, at5, at20 int
	}{
		{loadtest.ModeFixed, 10, 10, 10},
		{loadtest.ModeRampUp, 1, 3, 10},
		{loadtest.ModeStairs, 1, 3, 9},
		{loadtest.ModeSpike, 2, 2, 2},
	}
	for _, tc := range cases {
		sc := studioScene{Mode: tc.mode, Users: 10, RampStart: 1, RampSec: 20, StairStart: 1, StairStep: 2, StairHold: 5, SpikeBase: 2, SpikeAt: 30, SpikeLast: 5}
		if got := studioTargetVUs(sc, 0); got != tc.at0 {
			t.Errorf("%s at 0 = %d, want %d", tc.mode, got, tc.at0)
		}
		if got := studioTargetVUs(sc, 5); got != tc.at5 {
			t.Errorf("%s at 5 = %d, want %d", tc.mode, got, tc.at5)
		}
	}
}

func TestLoadStudioScenePlanKeepsRequests(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	a := h.App
	sc := studioScene{ID: "s1", Name: "S", Mode: loadtest.ModeFixed, Users: 2, DurSec: 10, APIs: []studioAPI{
		{Name: "login", Method: model.MethodPost, URL: "http://example.test/login", Headers: []model.KV{{Key: "X", Value: "1"}}},
		{Name: "empty", Method: model.MethodGet, URL: " "},
	}}
	p := a.scenePlan(sc)
	groups := p.ThreadGroups
	if len(groups) != 1 || len(groups[0].Steps) != 1 {
		t.Fatalf("unexpected groups/steps: %+v", groups)
	}
	step := groups[0].Steps[0]
	if step.Request.URL != "http://example.test/login" || step.Request.Method != model.MethodPost {
		t.Fatalf("unexpected step request: %+v", step.Request)
	}
	if len(step.Request.Headers) != 1 {
		t.Fatalf("headers not copied: %+v", step.Request.Headers)
	}
}

func TestLoadStudioSkipsScenesWithoutRequests(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	a, l := h.App, h.App.S.LoadTestPro
	s := &a.loadStudio
	s.doc = studioDocument{Version: model.SchemaVersion, Scenes: []studioScene{
		{ID: "empty", Name: "empty", Mode: loadtest.ModeFixed, Users: 2, DurSec: 1},
		{ID: "kept", Name: "kept", Mode: loadtest.ModeFixed, Users: 2, DurSec: 1, APIs: []studioAPI{
			{Name: "u", Method: model.MethodGet, URL: " "},
			{Name: "ok", Method: model.MethodGet, URL: "http://127.0.0.1:1/x"},
		}},
		{ID: "empty2", Name: "empty2", Mode: loadtest.ModeFixed, Users: 2, DurSec: 1},
	}}
	s.loaded = true
	a.startLoadStudio()
	if s.runJob == nil {
		t.Fatalf("run blocked by empty scenes: err=%q", s.lastErr)
	}
	groups := s.runJob.plan.ThreadGroups
	if len(groups) != 1 || len(groups[0].Steps) != 1 {
		t.Fatalf("merged plan kept empty scenes: %+v", groups)
	}
	if err := s.runJob.plan.Validate(); err != nil {
		t.Fatalf("merged plan invalid: %v", err)
	}
	a.stopLoadStudio()

	s.doc = studioDocument{Version: model.SchemaVersion, Scenes: []studioScene{
		{ID: "only", Name: "only", Mode: loadtest.ModeFixed, Users: 2, DurSec: 1},
	}}
	s.selected, s.runJob = 0, nil
	a.startLoadStudio()
	if s.runJob != nil || s.lastErr != l.NeedAPI {
		t.Fatalf("want NeedAPI, job=%v err=%q", s.runJob, s.lastErr)
	}
}
