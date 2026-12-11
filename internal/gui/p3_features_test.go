package gui

import (
	"encoding/json"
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
	h.click(l.LoadTestByIteration)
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
	requestType(h, l.LoadTestStepURL, "ftp://127.0.0.1", true)
	h.click(l.LoadTestRun)
	if h.App.loadtest.runJob != nil || h.App.loadtest.lastErr == "" {
		t.Fatal("unsupported target URL must be reported before launching")
	}
	requestType(h, l.LoadTestStepURL, "http://127.0.0.1:8080/health", true)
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

	// Switch load mode to Spike via UI choice button and verify Spike controls appear.
	h.click(h.App.S.P3.LoadTestModeSpike)
	h.pump()
	if !h.shows(h.App.S.P3.LoadTestSpikePeak) {
		t.Fatalf("expected spike peak field when in spike mode")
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
	h.click(l.LoadTestByIteration)
	requestType(h, l.LoadTestConcurrency, "1", true)
	requestType(h, l.LoadTestIterations, "1", true)
	requestType(h, l.LoadTestStepURL, target.URL+"/complete", true)
	h.click(l.LoadTestRun)
	h.waitFor("completed report", func() bool { return h.App.loadtest.report != nil })
	old := h.App.loadtest.report
	requestType(h, l.LoadTestIterations, "3", true)
	requestType(h, l.LoadTestStepURL, target.URL+"/partial", true)
	h.click(l.LoadTestRun)
	h.waitFor("second request in the new run", func() bool { return hits.Load() == 2 })
	if h.App.loadtest.report != nil || !collectionLayoutHit(t, h, l.LoadTestExportJSON).Disabled {
		t.Fatal("a new run must clear and disable export of the previous report")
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
