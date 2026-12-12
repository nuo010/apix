package gui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apix/apix/internal/loadtest"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/request"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestP3LoadTestGUI(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	enableAllExperimentalRail(t, h)

	h.click(h.App.S.P3.LoadTestTitle)
	h.pump()
	if h.App.Main != PageLoadTest {
		t.Fatalf("Main = %v, want PageLoadTest", h.App.Main)
	}

	l := h.App.S.P3
	h.App.loadtest.execMode = "count"
	h.pump()
	requestType(h, l.LoadTestConcurrency, "2", true)
	requestType(h, l.LoadTestIterations, "0", true)
	h.click(l.LoadTestRun)
	if h.App.loadtest.runJob != nil || h.App.loadtest.lastErr == "" {
		t.Fatal("invalid iterations must be reported before launching")
	}
	requestType(h, l.LoadTestIterations, "3", true)
	requestType(h, l.LoadTestConcurrency, "-1", true)
	h.click(l.LoadTestRun)
	if h.App.loadtest.runJob != nil || h.App.loadtest.lastErr == "" {
		t.Fatal("negative concurrency must be reported before launching")
	}
	requestType(h, l.LoadTestConcurrency, "2", true)
	h.App.loadtest.currentPlan().Steps[0].Request.URL = "ftp://127.0.0.1"
	h.click(l.LoadTestRun)
	if h.App.loadtest.runJob != nil || h.App.loadtest.lastErr == "" {
		t.Fatal("unsupported target URL must be reported before launching")
	}
	h.App.loadtest.currentPlan().Steps[0].Request.URL = "http://fake.local/load"
	h.click(l.LoadTestSavePlan)
	plans, err := loadtest.LoadConfig("")
	authMust(t, err)
	if len(plans) != 1 || plans[0].ThreadGroup.Iterations != 3 || plans[0].ThreadGroup.DurationMs != 0 {
		t.Fatalf("iteration mode did not persist: %+v", plans)
	}
	h.click(l.LoadTestRun)
	h.waitFor("load test report", func() bool {
		return h.App.loadtest.report != nil && h.App.loadtest.runJob == nil
	})
	if h.App.loadtest.report.Metrics.TotalRequests != 6 {
		t.Fatalf("TotalRequests = %d, want 6", h.App.loadtest.report.Metrics.TotalRequests)
	}
	if !h.shows(h.App.S.P3.LoadTestTrend) {
		t.Fatalf("expected trend section on screen")
	}

	if groups := h.App.loadtest.currentPlan().ThreadGroups; len(groups) > 0 {
		h.App.loadtest.currentPlan().ThreadGroups[0].Mode = loadtest.ModeSpike
	}
	h.App.loadtest.syncedPlanID = ""
	studioResize(t, h, 1440, 900)
	if !h.shows(h.App.S.P3.LoadTestSpikePeak) {
		t.Fatalf("expected spike peak field when in spike mode")
	}

	h.click(h.App.S.P3.LoadTestReportTab)
	h.pump()
	if !h.shows(h.App.S.P3.LoadTestTotalReqs) || h.shows(h.App.S.P3.LoadTestTrend) {
		t.Fatal("report tab did not replace the trend")
	}
	h.click(h.App.S.P3.LoadTestResultsTab)
	h.pump()
	if !h.shows(h.App.S.P3.LoadTestResultTree) {
		t.Fatal("results tab did not show the result tree")
	}

	before := len(h.App.loadtest.plans)
	h.click(h.App.S.P3.LoadTestDuplicate)
	h.pump()
	if len(h.App.loadtest.plans) != before+1 || h.App.loadtest.selected != before {
		t.Fatalf("duplicate plan = %d selected %d", len(h.App.loadtest.plans), h.App.loadtest.selected)
	}
	h.click(h.App.S.P3.LoadTestAddStep)
	h.pump()
	plan := h.App.loadtest.currentPlan()
	if h.App.loadtest.focus != "step" || len(plan.Steps) < 2 {
		t.Fatalf("adding a request focus=%s steps=%d", h.App.loadtest.focus, len(plan.Steps))
	}
	h.App.loadtest.stepTab = 3
	studioResize(t, h, 1440, 900)
	if !h.shows(h.App.S.P3.LoadTestThinkMs) {
		t.Fatal("request settings did not show think time")
	}
	h.App.loadtest.thinkEdit = "25"
	h.App.loadtest.extName = "token"
	h.App.loadtest.extSource = "data.token"
	studioResize(t, h, 1440, 900)
	if plan.Steps[h.App.loadtest.stepFocus].ThinkTimeMs != 25 || len(plan.Steps[h.App.loadtest.stepFocus].Extractors) != 1 {
		t.Fatalf("step editor = %+v", plan.Steps[h.App.loadtest.stepFocus])
	}
	h.click(h.App.S.P3.LoadTestThreadGroup)
	h.pump()
	if h.App.loadtest.focus != "group" || !h.shows(h.App.S.P3.LoadTestConcurrency) {
		t.Fatal("thread group row did not open its properties")
	}
	h.click(h.App.S.P3.LoadTestDeletePlan)
	h.pump()
	if len(h.App.loadtest.plans) == before {
		t.Fatal("delete plan removed a plan before confirmation")
	}
	h.click(h.App.S.P3.LoadTestDeleteConfirmAction)
	h.pump()
	if len(h.App.loadtest.plans) != before {
		t.Fatalf("delete plan left %d plans", len(h.App.loadtest.plans))
	}
}

func TestLoadTestHeadlessCapture(t *testing.T) {
	dir := os.Getenv("APIX_LOADTEST_CAPTURE_DIR")
	if dir == "" {
		t.Skip("set APIX_LOADTEST_CAPTURE_DIR to render load test screenshots")
	}
	for _, mode := range []string{"light", "dark"} {
		h := studioFixture(t, "zh", mode)
		enableAllExperimentalRail(t, h)
		h.App.Main = PageLoadTest
		h.App.ensureLoadTestPlans()
		h.App.loadtest.progressWake = nil
		h.App.loadtest.runEffect = nil
		h.App.loadtest.exportEffect = nil
		h.App.loadtest.focus = "group"
		if mode == "dark" {
			h.App.loadtest.focus = "step"
			h.App.loadtest.stepFocus = 0
			h.App.loadtest.currentPlan().Steps[0].Name = "zidian"
			h.App.loadtest.currentPlan().Steps[0].Request.Method = "GET"
			h.App.loadtest.currentPlan().Steps[0].Request.URL = "https://gzjtcloud.com/dict"
		}
		page := ui.NewPage(ui.PageConfig{View: h.App.Page, Theme: &h.App.theme})
		session, err := headless.Open(ui.Configure(page, h.App.windowConfig(app.Config{Width: 1440, Height: 900})), nil, headless.Options{Scale: 1})
		authMust(t, err)
		if err := session.Rest(); err != nil {
			session.Close()
			t.Fatal(err)
		}
		err = session.Screenshot(filepath.Join(dir, "load-"+mode+".png"))
		session.Close()
		authMust(t, err)
	}
}

func TestLoadTestStopShowsCurrentPartialReport(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/partial" && hits.Add(1) == 2 {
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
			}
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	svc := fake.New()
	svc.Requests = request.New()
	h := newHarness(t, svc)
	enableAllExperimentalRail(t, h)
	l := h.App.S.P3
	h.click(l.LoadTestTitle)
	h.App.loadtest.efficient = false
	h.App.loadtest.execMode = "count"
	h.pump()
	requestType(h, l.LoadTestConcurrency, "1", true)
	requestType(h, l.LoadTestIterations, "1", true)
	h.App.loadtest.currentPlan().Steps[0].Request.URL = target.URL + "/complete"
	h.click(l.LoadTestRun)
	h.waitFor("completed report", func() bool { return h.App.loadtest.report != nil })
	old := h.App.loadtest.report
	requestType(h, l.LoadTestIterations, "3", true)
	h.App.loadtest.currentPlan().Steps[0].Request.URL = target.URL + "/partial"
	h.click(l.LoadTestRun)
	h.waitFor("second request in the new run", func() bool { return hits.Load() == 2 })
	if h.App.loadtest.runJob == nil || h.App.loadtest.report == old || !collectionLayoutHit(t, h, l.LoadTestExportJSON).Disabled {
		t.Fatal("a new run must replace the previous report and keep export disabled until it finishes")
	}
	h.click(l.LoadTestStop)
	h.waitFor("partial report", func() bool { return h.App.loadtest.runJob == nil })
	got := h.App.loadtest.report
	if got == nil || got == old || !got.Stopped || got.Metrics.TotalRequests != 1 || len(got.ResultTree) != 1 || got.ResultTree[0].URL != target.URL+"/partial" || !h.shows(l.LoadTestStopped) {
		t.Fatalf("expected the stopped run's partial report, got %+v", got)
	}
	path := filepath.Join(t.TempDir(), "partial.json")
	authMust(t, h.D.QueueSaveFile(path, nil))
	h.click(l.LoadTestExportJSON)
	h.waitFor("partial report export", func() bool { return h.App.loadtest.exportJob == nil })
	data, err := os.ReadFile(path)
	authMust(t, err)
	var exported loadtest.Report
	authMust(t, json.Unmarshal(data, &exported))
	if !exported.Stopped || len(exported.ResultTree) != 1 || exported.ResultTree[0].URL != target.URL+"/partial" {
		t.Fatalf("export did not contain the stopped run: %+v", exported)
	}
}

func TestLoadTestFormAndHTTPData(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	var hits atomic.Int32
	var body atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		raw, _ := io.ReadAll(r.Body)
		if r.Method == http.MethodPost && r.URL.Query().Get("q") == "1" && r.Header.Get("X-Test") == "apix" && string(raw) == `{"n":1}` {
			body.Store(true)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	svc := fake.New()
	svc.Requests = request.New()
	h := newHarness(t, svc)
	enableAllExperimentalRail(t, h)
	l := h.App.S.P3
	h.click(l.LoadTestTitle)
	h.App.loadtest.efficient = false
	h.App.loadtest.execMode = "count"
	h.pump()
	requestType(h, l.LoadTestConcurrency, "2", true)
	requestType(h, l.LoadTestIterations, "2", true)
	requestType(h, l.LoadTestGrace, "8", true)
	step := &h.App.loadtest.currentPlan().Steps[0]
	step.Request.Method = model.MethodPost
	step.Request.URL = srv.URL + "/ping"
	step.Request.Params = []model.KV{{Key: "q", Value: "1"}}
	step.Request.Headers = []model.KV{{Key: "X-Test", Value: "apix"}}
	step.Request.Body = model.Body{Mode: model.BodyJSON, Text: `{"n":1}`}
	h.click(l.LoadTestRun)
	h.waitFor("measured report", func() bool {
		rep := h.App.loadtest.report
		return rep != nil && h.App.loadtest.runJob == nil && rep.Metrics.TotalRequests == 4
	})
	rep := h.App.loadtest.report
	var trend int64
	for _, point := range rep.Trend {
		trend += point.Requests
	}
	ok, _ := body.Load().(bool)
	if !ok || hits.Load() != 4 || rep.Metrics.SuccessCount != 4 || rep.Metrics.ErrorCount != 0 || rep.Metrics.TotalBytes != 8 || trend != 4 || rep.ResultTree[0].StatusCode != http.StatusOK {
		t.Fatalf("hits=%d ok=%v metrics=%+v trend=%d sample=%+v", hits.Load(), ok, rep.Metrics, trend, rep.ResultTree[0])
	}
	if !h.shows(l.LoadTestTotalReqs) || !h.shows(l.LoadTestCompleted) {
		t.Fatal("finished report did not show the totals")
	}
	h.click(l.LoadTestResultsTab)
	h.pump()
	if !h.shows(srv.URL + "/ping") {
		t.Fatal("result table did not list the requested URL")
	}
	if h.App.loadtest.currentPlan().ThreadGroup.GraceMs != 8000 {
		t.Fatalf("grace = %d, want 8000", h.App.loadtest.currentPlan().ThreadGroup.GraceMs)
	}

	if groups := h.App.loadtest.currentPlan().ThreadGroups; len(groups) > 0 {
		h.App.loadtest.currentPlan().ThreadGroups[0].Mode = loadtest.ModeRampUp
	}
	h.App.loadtest.syncedPlanID = ""
	studioResize(t, h, 1440, 900)
	requestType(h, l.LoadTestStartUsers, "2", true)
	requestType(h, l.LoadTestSpikePeak, "4", true)
	requestType(h, l.LoadTestRampUpMs, "1", true)
	requestType(h, l.LoadTestDurationMs, "3", true)
	studioResize(t, h, 1440, 900)
	tg := h.App.loadtest.currentPlan().ThreadGroup
	if tg.SpikeBase != 2 || tg.Concurrency != 4 || tg.RampUpMs != 1000 || tg.DurationMs != 3000 || tg.Iterations != 0 {
		t.Fatalf("ramp fields were not applied: %+v", tg)
	}
}

func TestP3EditorEnhanceAndFileDrop(t *testing.T) {
	if n := CountEditorMatches("Hello hello HELLO", "hello", false); n != 3 {
		t.Fatalf("case-insensitive matches = %d, want 3", n)
	}
	replaced, n := ReplaceEditorMatches("Hello hello", "hello", "hi", false, true)
	if n != 2 || replaced != "hi hi" {
		t.Fatalf("ReplaceEditorMatches = %q (%d)", replaced, n)
	}

	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.Body.Mode = model.BodyBinary
	if attached := h.App.AttachDroppedFiles(tab, []string{"/tmp/sample.bin"}); attached != 1 || tab.Request.Body.FilePath != "/tmp/sample.bin" {
		t.Fatalf("binary drop attached=%d path=%q", attached, tab.Request.Body.FilePath)
	}
	tab.Request.Body.Mode = model.BodyFormData
	if attached := h.App.AttachDroppedFiles(tab, []string{"/tmp/a.txt", "/tmp/b.txt"}); attached != 2 || len(tab.Request.Body.Form) != 2 {
		t.Fatalf("form-data drop attached=%d form=%+v", attached, tab.Request.Body.Form)
	}
}
