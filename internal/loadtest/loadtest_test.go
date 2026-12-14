package loadtest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/request"
)

func TestComputeTargetVUsModes(t *testing.T) {
	fixed := ThreadGroup{Mode: ModeFixed, Concurrency: 8}
	if got := ComputeTargetVUs(fixed, 0); got != 8 {
		t.Fatalf("fixed(0) = %d, want 8", got)
	}

	ramp := ThreadGroup{Mode: ModeRampUp, Concurrency: 10, RampStart: 1, RampUpMs: 1000}
	if got := ComputeTargetVUs(ramp, 0); got != 1 {
		t.Fatalf("ramp(0) = %d, want 1", got)
	}
	if got := ComputeTargetVUs(ramp, 500*time.Millisecond); got != 1 {
		t.Fatalf("ramp(500ms) = %d, want 1", got)
	}
	if got := ComputeTargetVUs(ramp, time.Second); got != 10 {
		t.Fatalf("ramp(1s) = %d, want 10", got)
	}

	stairs := ThreadGroup{Mode: ModeStairs, Concurrency: 9, StairStart: 3, StairSteps: 3, StairHoldMs: 1000}
	if got := ComputeTargetVUs(stairs, 100*time.Millisecond); got != 3 {
		t.Fatalf("stairs(100ms) = %d, want 3", got)
	}
	if got := ComputeTargetVUs(stairs, 1200*time.Millisecond); got != 6 {
		t.Fatalf("stairs(1200ms) = %d, want 6", got)
	}
	if got := ComputeTargetVUs(stairs, 2500*time.Millisecond); got != 9 {
		t.Fatalf("stairs(2500ms) = %d, want 9", got)
	}

	// Same breakpoints as EasyPostman SpikePhaseDurations.resolve(2, 1, 2, 6).
	spike := ThreadGroup{
		Mode: ModeSpike, SpikeBase: 1, SpikePeak: 5,
		SpikeAtMs: 2000, SpikeDurationMs: 1000, SpikeRampDownMs: 2000, DurationMs: 6000,
	}
	for _, tc := range []struct {
		at   time.Duration
		want int
	}{
		{0, 1},
		{time.Second, 3},
		{2 * time.Second, 5},
		{3 * time.Second, 5},
		{4 * time.Second, 3},
		{5 * time.Second, 1},
	} {
		if got := ComputeTargetVUs(spike, tc.at); got != tc.want {
			t.Fatalf("spike(%s) = %d, want %d", tc.at, got, tc.want)
		}
	}
	compressed := resolveSpikePhases(20, 15, 20, 3)
	if compressed != (spikePhases{1, 1, 1}) {
		t.Fatalf("compressed phases = %+v, want 1,1,1", compressed)
	}
}

func TestPlanPersistence(t *testing.T) {
	dir := t.TempDir()
	plan := DefaultPlan("Smoke Load")
	plan.Steps[0].Request.URL = "http://localhost/ping"
	if err := SaveConfig(dir, []Plan{plan}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	loaded, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(loaded) != 1 || loaded[0].Name != "Smoke Load" {
		t.Fatalf("loaded = %+v", loaded)
	}
}

func TestRunChainedExtractorsAndExport(t *testing.T) {
	var tokenChecks atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Session", "sess-42")
			_, _ = w.Write([]byte(`{"data":{"token":"tok-99"}}`))
		case "/profile":
			if r.Header.Get("Authorization") == "Bearer tok-99" && r.Header.Get("X-Sess") == "sess-42" {
				tokenChecks.Add(1)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"ok":true}`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	plan := Plan{
		ID:   "p1",
		Name: "Chained",
		ThreadGroup: ThreadGroup{
			Mode:        ModeFixed,
			Concurrency: 2,
			Iterations:  3,
		},
		Steps: []Step{
			{
				ID:   "s1",
				Name: "Login",
				Request: model.Request{
					Method: model.MethodPost,
					URL:    srv.URL + "/login",
				},
				ThinkTimeMs: 5,
				Extractors: []Extractor{
					{Name: "token", Kind: ExtractJSON, Source: "$.data.token"},
					{Name: "sess", Kind: ExtractHeader, Source: "X-Session"},
				},
			},
			{
				ID:   "s2",
				Name: "Profile",
				Request: model.Request{
					Method: model.MethodGet,
					URL:    srv.URL + "/profile",
					Headers: []model.KV{
						{Key: "Authorization", Value: "Bearer {{token}}"},
						{Key: "X-Sess", Value: "{{sess}}"},
					},
				},
			},
		},
	}

	rep, err := Run(context.Background(), plan, RunOptions{Sender: request.New()})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Metrics.TotalRequests != 12 {
		t.Fatalf("TotalRequests = %d, want 12", rep.Metrics.TotalRequests)
	}
	if rep.Metrics.ErrorCount != 0 {
		t.Fatalf("ErrorCount = %d, want 0", rep.Metrics.ErrorCount)
	}
	if tokenChecks.Load() != 6 {
		t.Fatalf("tokenChecks = %d, want 6", tokenChecks.Load())
	}

	var jsonBuf bytes.Buffer
	if err := ExportJSON(&jsonBuf, rep); err != nil {
		t.Fatalf("ExportJSON: %v", err)
	}
	var decoded Report
	if err := json.Unmarshal(jsonBuf.Bytes(), &decoded); err != nil {
		t.Fatalf("Unmarshal exported JSON: %v", err)
	}
	if decoded.Metrics.TotalRequests != 12 {
		t.Fatalf("decoded TotalRequests = %d, want 12", decoded.Metrics.TotalRequests)
	}

	var csvBuf bytes.Buffer
	if err := ExportCSV(&csvBuf, rep); err != nil {
		t.Fatalf("ExportCSV: %v", err)
	}
	if !strings.Contains(csvBuf.String(), "timestamp,vu_id,step") || !strings.Contains(csvBuf.String(), "Profile") {
		t.Fatalf("unexpected CSV output: %s", csvBuf.String())
	}
}

func TestDistributedWorkerBudget(t *testing.T) {
	for _, group := range []ThreadGroup{
		{Mode: ModeFixed, Concurrency: 1, Iterations: 4},
		{Mode: ModeRampUp, Concurrency: 3, Iterations: 2, RampUpMs: 40},
		{Mode: ModeStairs, Concurrency: 3, Iterations: 2, StairSteps: 3, StairHoldMs: 25},
		{Mode: ModeSpike, Concurrency: 5, Iterations: 2, SpikeBase: 1, SpikePeak: 2, SpikeAtMs: 25, SpikeDurationMs: 750},
	} {
		t.Run(string(group.Mode), func(t *testing.T) {
			var hits atomic.Int64
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.WriteHeader(http.StatusOK)
			}))
			defer target.Close()
			master := NewMasterCoordinator(nil)
			for range 2 {
				worker := httptest.NewServer((&WorkerServer{Sender: request.New()}).Handler())
				t.Cleanup(worker.Close)
				master.Register(worker.URL)
			}
			plan := DefaultPlan("Distributed budget")
			plan.ThreadGroup = group
			plan.Steps[0].Request.URL = target.URL
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			report, err := master.Execute(ctx, plan)
			if err != nil {
				t.Fatal(err)
			}
			want := int64(group.MaxConcurrency() * group.Iterations)
			if hits.Load() != want || report.Metrics.TotalRequests != want || report.Stopped {
				t.Fatalf("target hits = %d, report requests = %d, want %d", hits.Load(), report.Metrics.TotalRequests, want)
			}
			vus := make(map[int]int)
			for _, sample := range report.ResultTree {
				vus[sample.VUID]++
			}
			for vu := 1; vu <= group.MaxConcurrency(); vu++ {
				if vus[vu] != group.Iterations {
					t.Fatalf("VU %d recorded %d iterations, want %d", vu, vus[vu], group.Iterations)
				}
			}
		})
	}
}

func TestDistributedStopReturnsCurrentPartialReport(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stop, stopRun := context.WithCancel(t.Context())
	defer stopRun()
	var hits atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 2 {
			stopRun()
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	worker := httptest.NewServer((&WorkerServer{Sender: request.New()}).Handler())
	defer worker.Close()
	master := NewMasterCoordinator(nil)
	master.Register(worker.URL)
	plan := DefaultPlan("Stopped run")
	plan.ThreadGroup = ThreadGroup{Mode: ModeFixed, Concurrency: 1, Iterations: 3}
	plan.Steps[0].Request.URL = target.URL
	report, err := master.ExecuteWithStop(ctx, plan, stop)
	if err != nil || !report.Stopped || report.Metrics.TotalRequests != 1 || hits.Load() != 2 {
		t.Fatalf("stop report = %+v, hits = %d, error = %v", report, hits.Load(), err)
	}
}

func TestRunMetricsMatchResponses(t *testing.T) {
	var hits atomic.Int64
	var bad atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || r.URL.Query().Get("q") != "1" || r.Header.Get("X-Test") != "apix" || string(body) != `{"n":1}` {
			bad.Add(1)
		}
		if hits.Add(1) == 4 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("no"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	plan := Plan{
		ID:   "metrics",
		Name: "Metrics",
		ThreadGroup: ThreadGroup{
			Mode:        ModeFixed,
			Concurrency: 2,
			Iterations:  2,
		},
		Steps: []Step{{
			Name: "Ping",
			Request: model.Request{
				Method:  model.MethodPost,
				URL:     srv.URL + "/ping",
				Params:  []model.KV{{Key: "q", Value: "1"}},
				Headers: []model.KV{{Key: "X-Test", Value: "apix"}},
				Body:    model.Body{Mode: model.BodyJSON, Text: `{"n":1}`},
			},
		}},
	}
	var mu sync.Mutex
	var prev int64
	var snaps int
	var progressBad bool
	rep, err := Run(context.Background(), plan, RunOptions{
		Sender:        request.New(),
		ProgressEvery: 20 * time.Millisecond,
		OnProgress: func(got Report) {
			mu.Lock()
			defer mu.Unlock()
			snaps++
			if got.Metrics.TotalRequests < prev || got.Metrics.SuccessCount+got.Metrics.ErrorCount != got.Metrics.TotalRequests {
				progressBad = true
			}
			prev = got.Metrics.TotalRequests
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if progressBad {
		t.Fatal("progress totals moved backwards or did not balance")
	}
	var trendReqs, trendErrs int64
	for _, point := range rep.Trend {
		trendReqs += point.Requests
		trendErrs += point.ErrorCount
	}
	m := rep.Metrics
	if bad.Load() != 0 || snaps == 0 || hits.Load() != 4 || m.TotalRequests != 4 || m.SuccessCount != 3 || m.ErrorCount != 1 || m.ErrorRate != 0.25 || m.TotalBytes != 8 || trendReqs != 4 || trendErrs != 1 || len(rep.ResultTree) != 4 || m.P99Ms < m.MinMs || m.P99Ms > m.MaxMs {
		t.Fatalf("bad=%d hits=%d snaps=%d metrics=%+v trendReqs=%d trendErrs=%d samples=%d", bad.Load(), hits.Load(), snaps, m, trendReqs, trendErrs, len(rep.ResultTree))
	}
	var failed int
	for _, sample := range rep.ResultTree {
		if sample.StatusCode == http.StatusInternalServerError {
			failed++
			if sample.Bytes != 2 {
				t.Fatalf("error sample bytes = %d", sample.Bytes)
			}
		} else if sample.StatusCode != http.StatusOK || sample.Bytes != 2 || sample.Error != "" {
			t.Fatalf("sample = %+v", sample)
		}
	}
	if failed != 1 {
		t.Fatalf("failed samples = %d", failed)
	}
}

func TestDistributedMasterWorker(t *testing.T) {
	var hits atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer target.Close()

	w1 := httptest.NewServer((&WorkerServer{ID: "worker-1", Sender: request.New()}).Handler())
	defer w1.Close()
	w2 := httptest.NewServer((&WorkerServer{ID: "worker-2", Sender: request.New()}).Handler())
	defer w2.Close()

	master := NewMasterCoordinator(nil)
	master.Register(w1.URL)
	master.Register(w2.URL)

	plan := Plan{
		ID:   "dist-1",
		Name: "Distributed",
		ThreadGroup: ThreadGroup{
			Mode:        ModeFixed,
			Concurrency: 4,
			Iterations:  3,
		},
		Steps: []Step{{
			ID:      "s1",
			Name:    "Ping",
			Request: model.Request{Method: model.MethodGet, URL: target.URL},
		}},
	}

	rep, err := master.Execute(context.Background(), plan)
	if err != nil {
		t.Fatalf("master.Execute: %v", err)
	}
	if rep.Metrics.TotalRequests != 12 {
		t.Fatalf("aggregated TotalRequests = %d, want 12", rep.Metrics.TotalRequests)
	}
	if hits.Load() != 12 {
		t.Fatalf("target hits = %d, want 12", hits.Load())
	}
	if rep.Metrics.P95Ms <= 0 && rep.Metrics.MaxMs > 0 {
		t.Fatalf("expected P95Ms to be computed, got %+v", rep.Metrics)
	}
}

func TestDefaultPlanIsTwentyUsersForSixtySeconds(t *testing.T) {
	plan := DefaultPlan("defaults")
	tg := plan.ThreadGroup
	if tg.Concurrency != 20 || tg.DurationMs != 60000 || tg.Mode != ModeFixed {
		t.Fatalf("defaults = %+v", tg)
	}
	if PreviewAxisMax(20) != 30 {
		t.Fatalf("axis max = %d, want 30", PreviewAxisMax(20))
	}
	marks := PreviewPhaseSeconds(ThreadGroup{Mode: ModeRampUp, RampUpMs: 10000, DurationMs: 60000})
	if len(marks) != 1 || marks[0] != 10 {
		t.Fatalf("ramp phases = %v", marks)
	}
}

func TestEfficientModeKeepsFailuresAndAPIRates(t *testing.T) {
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = r.Method + " " + r.URL.RawQuery + " " + r.Header.Get("X-Test") + " " + string(body)
		if r.URL.Path == "/bad" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("no"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	plan := Plan{
		Name:        "efficient",
		Efficient:   true,
		ThreadGroup: ThreadGroup{Mode: ModeFixed, Concurrency: 1, Iterations: 1},
		Steps: []Step{
			{Name: "ok", Request: model.Request{Method: model.MethodGet, URL: srv.URL + "/ok"}},
			{Name: "bad", Request: model.Request{
				Method:  model.MethodPost,
				URL:     srv.URL + "/bad",
				Params:  []model.KV{{Key: "q", Value: "1"}},
				Headers: []model.KV{{Key: "X-Test", Value: "apix"}},
				Body:    model.Body{Mode: model.BodyJSON, Text: `{"n":1}`},
			}},
		},
	}
	rep, err := Run(context.Background(), plan, RunOptions{Sender: request.New()})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Metrics.TotalRequests != 2 || rep.Metrics.SuccessCount != 1 || rep.Metrics.ErrorCount != 1 || len(rep.ResultTree) != 1 || rep.ResultTree[0].StatusCode != http.StatusInternalServerError {
		t.Fatalf("metrics=%+v tree=%+v", rep.Metrics, rep.ResultTree)
	}
	if len(rep.APIs) != 2 || rep.APIs[0].RecvKBps < 0 || rep.Metrics.SentBytes <= 0 {
		t.Fatalf("apis=%+v sent=%d body=%q", rep.APIs, rep.Metrics.SentBytes, sent)
	}
	var bad APIReport
	for _, api := range rep.APIs {
		if api.Name == "bad" {
			bad = api
		}
	}
	if bad.Fail != 1 || bad.Method != "POST" || bad.ReceivedBytes != 2 || bad.SentKBps <= 0 || bad.RecvKBps <= 0 {
		t.Fatalf("bad api = %+v sent=%q", bad, sent)
	}
	// per-api latency distribution and phase timings ride along with the counts.
	for _, api := range rep.APIs {
		if api.MinMs < 0 || api.MaxMs < api.MinMs || api.P50Ms < api.MinMs || api.P95Ms < api.P50Ms || api.P99Ms > api.MaxMs {
			t.Fatalf("odd distribution for %s: %+v", api.Name, api)
		}
	}
	// the first byte never lands after the full latency; sub-microsecond local
	// requests may legitimately pin both to zero, so only the ordering is
	// asserted here (extraction itself is covered by TestSamplePhaseMs).
	for _, smp := range rep.ResultTree {
		if smp.FirstByteMs < 0 || smp.FirstByteMs > smp.LatencyMs {
			t.Fatalf("first byte out of range: %+v", smp)
		}
		if smp.ConnectMs < 0 || smp.ConnectMs > smp.LatencyMs {
			t.Fatalf("connect time out of range: %+v", smp)
		}
	}
}

func TestSamplePhaseMs(t *testing.T) {
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	timeline := []model.Phase{
		{Kind: model.PhaseDNS, Start: 0, Duration: 2 * time.Millisecond},
		{Kind: model.PhaseConnect, Start: 2 * time.Millisecond, Duration: 3 * time.Millisecond},
		{Kind: model.PhaseTLS, Start: 5 * time.Millisecond, Duration: 4 * time.Millisecond},
		{Kind: model.PhaseSend, Start: 9 * time.Millisecond, Duration: time.Millisecond},
		{Kind: model.PhaseWait, Start: 10 * time.Millisecond, Duration: 30 * time.Millisecond},
		{Kind: model.PhaseDownload, Start: 40 * time.Millisecond, Duration: 5 * time.Millisecond},
	}
	connect, firstByte := samplePhaseMs(timeline)
	if connect != ms(9*time.Millisecond) {
		t.Fatalf("connect = %v, want %v", connect, ms(9*time.Millisecond))
	}
	if firstByte != ms(40*time.Millisecond) {
		t.Fatalf("first byte = %v, want %v", firstByte, ms(40*time.Millisecond))
	}
	// a reused connection has no dns/connect/tls phases.
	connect, firstByte = samplePhaseMs([]model.Phase{{Kind: model.PhaseDownload, Start: 12 * time.Millisecond, Duration: time.Millisecond}})
	if connect != 0 || firstByte != ms(12*time.Millisecond) {
		t.Fatalf("reused connection: connect=%v firstByte=%v", connect, firstByte)
	}
	if connect, firstByte = samplePhaseMs(nil); connect != 0 || firstByte != 0 {
		t.Fatalf("empty timeline: connect=%v firstByte=%v", connect, firstByte)
	}
}

func TestSpikePeakBelowMinimumRejected(t *testing.T) {
	plan := DefaultPlan("bad spike")
	plan.ThreadGroup = ThreadGroup{
		Mode: ModeSpike, SpikeBase: 4, SpikePeak: 2, DurationMs: 1000, Enabled: true,
	}
	plan.Steps[0].Request.URL = "http://127.0.0.1/"
	if err := plan.Validate(); err == nil {
		t.Fatal("spike peak below the minimum was accepted")
	}
}

func TestFixedCountIgnoresDurationAndReturns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	plan := Plan{
		Name: "count",
		ThreadGroup: ThreadGroup{
			Mode: ModeFixed, Concurrency: 1, Iterations: 1, DurationMs: 0, GraceMs: 5000,
		},
		Steps: []Step{{Name: "once", Request: model.Request{Method: model.MethodGet, URL: srv.URL}}},
	}
	start := time.Now()
	rep, err := Run(context.Background(), plan, RunOptions{Sender: request.New(), OnProgress: func(Report) {}, ProgressEvery: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Metrics.TotalRequests != 1 || time.Since(start) > time.Second || rep.Stopped {
		t.Fatalf("count run = %+v elapsed %s", rep.Metrics, time.Since(start))
	}
}

func TestFixedTimeUsesSecondsNotIterations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	plan := Plan{
		Name: "time",
		ThreadGroup: ThreadGroup{
			Mode: ModeFixed, Concurrency: 1, Iterations: 1, DurationMs: 1000, GraceMs: 200,
		},
		Steps: []Step{{Name: "loop", Request: model.Request{Method: model.MethodGet, URL: srv.URL}}},
	}
	start := time.Now()
	rep, err := Run(context.Background(), plan, RunOptions{Sender: request.New()})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed < 800*time.Millisecond || elapsed > 2*time.Second || rep.Metrics.TotalRequests < 2 {
		t.Fatalf("time run requests=%d elapsed=%s", rep.Metrics.TotalRequests, elapsed)
	}
}

func TestGraceChangesInFlightWait(t *testing.T) {
	blocking := func(delay time.Duration) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(delay):
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("ok"))
			}
		}))
	}
	run := func(grace, delay int) (Report, time.Duration) {
		srv := blocking(time.Duration(delay) * time.Millisecond)
		defer srv.Close()
		plan := Plan{
			Name: "grace",
			ThreadGroup: ThreadGroup{
				Mode: ModeFixed, Concurrency: 1, DurationMs: 200, GraceMs: grace, Iterations: 50,
			},
			Steps: []Step{{Name: "slow", Request: model.Request{Method: model.MethodGet, URL: srv.URL}}},
		}
		start := time.Now()
		rep, err := Run(context.Background(), plan, RunOptions{Sender: request.New()})
		if err != nil {
			t.Fatal(err)
		}
		return rep, time.Since(start)
	}
	short, shortElapsed := run(100, 800)
	long, longElapsed := run(2000, 500)
	if short.Metrics.SuccessCount != 0 || shortElapsed > 700*time.Millisecond {
		t.Fatalf("short grace success=%d elapsed=%s", short.Metrics.SuccessCount, shortElapsed)
	}
	if long.Metrics.SuccessCount < 1 || longElapsed > 1500*time.Millisecond {
		t.Fatalf("long grace success=%d elapsed=%s", long.Metrics.SuccessCount, longElapsed)
	}
}

func TestLoadProfilesReachConfiguredPeak(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	cases := []ThreadGroup{
		{Mode: ModeRampUp, RampStart: 1, Concurrency: 3, RampUpMs: 1000, DurationMs: 2000, GraceMs: 200, Iterations: 99},
		{Mode: ModeStairs, StairStart: 1, Concurrency: 3, StairSteps: 1, StairHoldMs: 1000, DurationMs: 3000, GraceMs: 200, Iterations: 99},
		{Mode: ModeSpike, SpikeBase: 1, SpikePeak: 3, SpikeAtMs: 1000, SpikeDurationMs: 1000, SpikeRampDownMs: 1000, DurationMs: 3000, GraceMs: 200, Iterations: 99},
	}
	for _, group := range cases {
		t.Run(string(group.Mode), func(t *testing.T) {
			plan := Plan{
				Name:        string(group.Mode),
				ThreadGroup: group,
				Steps:       []Step{{Name: "ping", Request: model.Request{Method: model.MethodGet, URL: srv.URL}}},
			}
			start := time.Now()
			rep, err := Run(context.Background(), plan, RunOptions{Sender: request.New(), OnProgress: func(Report) {}, ProgressEvery: 100 * time.Millisecond})
			elapsed := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			peakSample := 0
			for _, sample := range rep.ResultTree {
				if sample.VUID > peakSample {
					peakSample = sample.VUID
				}
			}
			var trendPeak int
			for _, point := range rep.Trend {
				if point.ActiveVUs > trendPeak {
					trendPeak = point.ActiveVUs
				}
			}
			if rep.Metrics.PeakVUs != 3 || peakSample != 3 || trendPeak != 3 {
				t.Fatalf("peak metric=%d sample=%d trend=%d elapsed=%s requests=%d", rep.Metrics.PeakVUs, peakSample, trendPeak, elapsed, rep.Metrics.TotalRequests)
			}
			if elapsed < time.Duration(group.DurationMs)*time.Millisecond-300*time.Millisecond {
				t.Fatalf("finished too soon: %s", elapsed)
			}
		})
	}
}

func TestMultipleThreadGroupsAndConnectionError(t *testing.T) {
	var hits sync.Map
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Store(r.URL.Path, true)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()
	plan := Plan{
		Name: "groups",
		ThreadGroups: []ThreadGroup{
			{Name: "a", Enabled: true, Mode: ModeFixed, Concurrency: 1, Iterations: 1, Steps: []Step{{Name: "a", Request: model.Request{Method: model.MethodGet, URL: srv.URL + "/a"}}}},
			{Name: "b", Enabled: true, Mode: ModeFixed, Concurrency: 1, Iterations: 1, Steps: []Step{{Name: "b", Request: model.Request{Method: model.MethodGet, URL: srv.URL + "/b"}}}},
			{Name: "off", Enabled: false, Mode: ModeFixed, Concurrency: 1, Iterations: 1, Steps: []Step{{Name: "off", Request: model.Request{Method: model.MethodGet, URL: srv.URL + "/off"}}}},
		},
	}
	rep, err := Run(context.Background(), plan, RunOptions{Sender: request.New()})
	if err != nil {
		t.Fatal(err)
	}
	_, a := hits.Load("/a")
	_, b := hits.Load("/b")
	_, off := hits.Load("/off")
	if rep.Metrics.TotalRequests != 2 || !a || !b || off {
		t.Fatalf("requests=%d a=%v b=%v off=%v", rep.Metrics.TotalRequests, a, b, off)
	}

	refused := Plan{
		Name:        "refused",
		ThreadGroup: ThreadGroup{Mode: ModeFixed, Concurrency: 1, Iterations: 1},
		Steps:       []Step{{Name: "down", Request: model.Request{Method: model.MethodGet, URL: "http://127.0.0.1:1/"}}},
	}
	rep, err = Run(context.Background(), refused, RunOptions{Sender: request.New()})
	if err != nil || rep.Metrics.ErrorCount != 1 || len(rep.ResultTree) != 1 || rep.ResultTree[0].Error == "" {
		t.Fatalf("connection error report = %+v err=%v", rep, err)
	}
}
