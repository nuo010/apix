package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apix/apix/internal/loadtest"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/request"
)

func TestApixLoadCLILocalAndDistributed(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer target.Close()

	dir := t.TempDir()
	plan := loadtest.Plan{
		ID:   "cli-plan",
		Name: "CLI Smoke",
		ThreadGroup: loadtest.ThreadGroup{
			Mode:        loadtest.ModeFixed,
			Concurrency: 2,
			Iterations:  2,
		},
		Steps: []loadtest.Step{{
			ID:      "s1",
			Name:    "Health",
			Request: model.Request{Method: model.MethodGet, URL: target.URL},
		}},
	}
	planFile := filepath.Join(dir, "plan.json")
	raw, _ := json.Marshal(plan)
	if err := os.WriteFile(planFile, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--plan", planFile, "--format", "json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("local run exit=%d stderr=%s", code, stderr.String())
	}
	var rep loadtest.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("decode stdout JSON: %v", err)
	}
	if rep.Metrics.TotalRequests != 4 {
		t.Fatalf("TotalRequests = %d, want 4", rep.Metrics.TotalRequests)
	}

	// Distributed CLI test against local httptest worker.
	worker := httptest.NewServer((&loadtest.WorkerServer{ID: "w1", Sender: request.New()}).Handler())
	defer worker.Close()

	stdout.Reset()
	stderr.Reset()
	code = run(context.Background(), []string{"--plan", planFile, "--workers", worker.URL, "--format", "csv"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("distributed run exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "timestamp,vu_id,step") {
		t.Fatalf("expected CSV header, got %q", stdout.String())
	}
}
