package gui

import (
	"testing"
	"time"

	"github.com/apix/apix/internal/loadtest"
	"github.com/apix/apix/internal/model"
)

func TestStudioAxisScale(t *testing.T) {
	top, step := studioAxisScale(0, 4)
	if top != 0 || step != 0 {
		t.Fatalf("flat axis = %v step %v", top, step)
	}
	top, step = studioAxisScale(50, 4)
	if top != 50 || step != 10 {
		t.Fatalf("50 over 4 slots = %v step %v, want 50 step 10", top, step)
	}
	top, step = studioAxisScale(5, 3)
	if top != 6 || step != 2 {
		t.Fatalf("5 over 3 slots = %v step %v, want 6 step 2", top, step)
	}
	var ticks [8]int
	end, n := studioTimeAxis(2, 4, ticks[:])
	if end != 2 || n != 3 || ticks[0] != 0 || ticks[1] != 1 || ticks[2] != 2 {
		t.Fatalf("2s axis = end %d n %d ticks %v", end, n, ticks[:n])
	}
	end, n = studioTimeAxis(46, 4, ticks[:])
	if end != 50 || n < 2 || ticks[1] != 10 {
		t.Fatalf("46s axis = end %d n %d ticks %v", end, n, ticks[:n])
	}
}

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

// The preview asks the scheduler itself, so the curve cannot drift from a real run.
func TestLoadStudioScenePlanModes(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	sc := studioScene{Mode: loadtest.ModeFixed, Users: 10, DurSec: 60, RampStart: 1, RampSec: 20,
		StairStart: 1, StairStep: 2, StairHold: 5, SpikeBase: 2, SpikeAt: 30, SpikeLast: 5}
	cases := []struct {
		mode           loadtest.LoadMode
		at0, at5, at20 int
	}{
		{loadtest.ModeFixed, 10, 10, 10},
		{loadtest.ModeRampUp, 1, 3, 10},
		{loadtest.ModeStairs, 1, 3, 9},
		// spike ramps for SpikeAt seconds, holds SpikeLast, then falls back to base.
		{loadtest.ModeSpike, 2, 3, 7},
	}
	for _, tc := range cases {
		sc.Mode = tc.mode
		for sec, want := range map[int]int{0: tc.at0, 5: tc.at5, 20: tc.at20} {
			if got := studioTargetVUs(sc, sec); got != want {
				t.Errorf("%s at %d = %d, want %d", tc.mode, sec, got, want)
			}
		}
		if sc.Mode == loadtest.ModeSpike {
			if got := studioTargetVUs(sc, 32); got != 10 {
				t.Errorf("spike peak hold = %d, want 10", got)
			}
			if got := studioTargetVUs(sc, 40); got != 2 {
				t.Errorf("spike after the peak = %d, want 2", got)
			}
		}
	}
	for _, mode := range []loadtest.LoadMode{loadtest.ModeFixed, loadtest.ModeRampUp, loadtest.ModeStairs, loadtest.ModeSpike} {
		sc.Mode = mode
		tg := studioThreadGroup(sc)
		for _, sec := range []int{0, 7, 29, 31, 59, 60} {
			want := loadtest.ComputeTargetVUs(tg, time.Duration(sec)*time.Second)
			if got := studioTargetVUs(sc, sec); got != want {
				t.Errorf("%s at %d: preview %d, engine %d", mode, sec, got, want)
			}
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

// start follows the selected scene only: siblings never join the run, an
// unconfigured selection refuses to start, and URL-less rows are dropped.
func TestLoadStudioRunsOnlySelectedScene(t *testing.T) {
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
		{ID: "other", Name: "other", Mode: loadtest.ModeFixed, Users: 9, DurSec: 9, APIs: []studioAPI{
			{Name: "elsewhere", Method: model.MethodGet, URL: "http://127.0.0.1:1/y"},
		}},
	}}
	s.loaded = true
	s.selected = 1
	a.startLoadStudio()
	if s.runJob == nil {
		t.Fatalf("selected scene refused to start: err=%q", s.lastErr)
	}
	groups := s.runJob.plan.ThreadGroups
	if len(groups) != 1 || groups[0].Name != "kept" || len(groups[0].Steps) != 1 {
		t.Fatalf("plan is not exactly the selected scene: %+v", groups)
	}
	if groups[0].Concurrency != 2 {
		t.Fatalf("a sibling scene leaked into the plan: %+v", groups[0])
	}
	if err := s.runJob.plan.Validate(); err != nil {
		t.Fatalf("plan invalid: %v", err)
	}
	a.stopLoadStudio()
	s.runJob = nil

	// an empty selection cannot start, and the sibling with APIs stays untouched.
	s.selected = 0
	a.startLoadStudio()
	if s.runJob != nil || s.lastErr != l.NeedAPI {
		t.Fatalf("want NeedAPI, job=%v err=%q", s.runJob, s.lastErr)
	}

	// invalid parameters block the start and say why.
	s.doc.Scenes[2].Users = 0
	s.selected = 2
	a.startLoadStudio()
	if s.runJob != nil || s.lastErr == "" || s.lastErr == l.NeedAPI {
		t.Fatalf("invalid scene: job=%v err=%q", s.runJob, s.lastErr)
	}
}
