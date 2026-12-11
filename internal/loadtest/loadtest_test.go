package loadtest

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

	ramp := ThreadGroup{Mode: ModeRampUp, Concurrency: 10, RampUpMs: 1000}
	if got := ComputeTargetVUs(ramp, 0); got != 1 {
		t.Fatalf("ramp(0) = %d, want 1", got)
	}
	if got := ComputeTargetVUs(ramp, 500*time.Millisecond); got != 5 {
		t.Fatalf("ramp(500ms) = %d, want 5", got)
	}
	if got := ComputeTargetVUs(ramp, 1500*time.Millisecond); got != 10 {
		t.Fatalf("ramp(1500ms) = %d, want 10", got)
	}

	stairs := ThreadGroup{Mode: ModeStairs, Concurrency: 9, StairSteps: 3, StairHoldMs: 1000}
	if got := ComputeTargetVUs(stairs, 100*time.Millisecond); got != 3 {
		t.Fatalf("stairs(100ms) = %d, want 3", got)
	}
	if got := ComputeTargetVUs(stairs, 1200*time.Millisecond); got != 6 {
		t.Fatalf("stairs(1200ms) = %d, want 6", got)
	}
	if got := ComputeTargetVUs(stairs, 2500*time.Millisecond); got != 9 {
		t.Fatalf("stairs(2500ms) = %d, want 9", got)
	}

	spike := ThreadGroup{Mode: ModeSpike, SpikeBase: 2, SpikePeak: 12, SpikeAtMs: 500, SpikeDurationMs: 1000}
	if got := ComputeTargetVUs(spike, 100*time.Millisecond); got != 2 {
		t.Fatalf("spike(100ms) = %d, want 2", got)
	}
	if got := ComputeTargetVUs(spike, 700*time.Millisecond); got != 12 {
		t.Fatalf("spike(700ms) = %d, want 12", got)
	}
	if got := ComputeTargetVUs(spike, 1600*time.Millisecond); got != 2 {
		t.Fatalf("spike(1600ms) = %d, want 2", got)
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
