package loadtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/apix/apix/internal/service"
)

// WorkerTask is dispatched by a MasterCoordinator to a WorkerServer.
type WorkerTask struct {
	Plan       Plan `json:"plan"`
	ShardIndex int  `json:"shardIndex"`
	ShardCount int  `json:"shardCount"`
}

// WorkerHealth is returned by GET /health on a WorkerServer.
type WorkerHealth struct {
	WorkerID string `json:"workerId"`
	Status   string `json:"status"`
}

// WorkerServer exposes an HTTP/JSON control plane for distributed load tests.
type WorkerServer struct {
	ID     string
	Sender service.RequestService
}

// Handler returns the http.Handler implementing GET /health and POST /execute.
func (w *WorkerServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(WorkerHealth{WorkerID: w.ID, Status: "ok"})
	})
	mux.HandleFunc("/execute", func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var task WorkerTask
		if err := json.NewDecoder(r.Body).Decode(&task); err != nil {
			http.Error(rw, "invalid task payload", http.StatusBadRequest)
			return
		}
		rep, err := Run(r.Context(), task.Plan, RunOptions{
			Sender:     w.Sender,
			IncludeRaw: true,
		})
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		rep.WorkerID = w.ID
		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(rep)
	})
	return mux
}

// MasterCoordinator distributes a load plan across registered worker URLs and
// aggregates their reports into one combined Report.
type MasterCoordinator struct {
	mu      sync.Mutex
	workers []string
	client  *http.Client
}

// NewMasterCoordinator creates a coordinator with an optional HTTP client.
func NewMasterCoordinator(client *http.Client) *MasterCoordinator {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	return &MasterCoordinator{client: client}
}

// Register adds a worker base URL (e.g. "http://127.0.0.1:9091").
func (m *MasterCoordinator) Register(workerURL string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if workerURL != "" && !slices.Contains(m.workers, workerURL) {
		m.workers = append(m.workers, workerURL)
	}
}

// Workers returns a copy of registered worker URLs.
func (m *MasterCoordinator) Workers() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.workers)
}

// SlicePlan partitions plan's concurrency across shardCount workers for shardIndex.
func SlicePlan(plan Plan, shardIndex, shardCount int) Plan {
	sliced := plan.Clone()
	if shardCount <= 1 {
		return sliced
	}
	splitInt := func(total int) int {
		if total <= 0 {
			return 0
		}
		base := total / shardCount
		rem := total % shardCount
		if shardIndex < rem {
			base++
		}
		if base < 1 && total > 0 && shardIndex == 0 {
			return 1
		}
		return base
	}
	sliced.ThreadGroup.Concurrency = max(1, splitInt(plan.ThreadGroup.Concurrency))
	if plan.ThreadGroup.Mode == ModeSpike {
		sliced.ThreadGroup.SpikeBase = max(1, splitInt(plan.ThreadGroup.SpikeBase))
		sliced.ThreadGroup.SpikePeak = max(1, splitInt(plan.ThreadGroup.SpikePeak))
	}
	return sliced
}

// Execute dispatches sliced plans to all registered workers in parallel and
// returns the aggregated Report.
func (m *MasterCoordinator) Execute(ctx context.Context, plan Plan) (Report, error) {
	workers := m.Workers()
	if len(workers) == 0 {
		return Report{}, errors.New("no workers registered")
	}
	if err := plan.Validate(); err != nil {
		return Report{}, err
	}

	type result struct {
		rep Report
		err error
	}
	results := make([]result, len(workers))
	var wg sync.WaitGroup
	for i, wurl := range workers {
		wg.Add(1)
		go func(idx int, baseURL string) {
			defer wg.Done()
			task := WorkerTask{
				Plan:       SlicePlan(plan, idx, len(workers)),
				ShardIndex: idx,
				ShardCount: len(workers),
			}
			rep, err := m.dispatchOne(ctx, baseURL, task)
			results[idx] = result{rep: rep, err: err}
		}(i, wurl)
	}
	wg.Wait()

	var reports []Report
	for i, r := range results {
		if r.err != nil {
			return Report{}, fmt.Errorf("worker %s failed: %w", workers[i], r.err)
		}
		reports = append(reports, r.rep)
	}
	return AggregateReports(plan, reports), nil
}

func (m *MasterCoordinator) dispatchOne(ctx context.Context, baseURL string, task WorkerTask) (Report, error) {
	body, err := json.Marshal(task)
	if err != nil {
		return Report{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/execute", bytes.NewReader(body))
	if err != nil {
		return Report{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.client.Do(req)
	if err != nil {
		return Report{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Report{}, fmt.Errorf("worker returned HTTP %d", resp.StatusCode)
	}
	var rep Report
	if err := json.NewDecoder(resp.Body).Decode(&rep); err != nil {
		return Report{}, err
	}
	return rep, nil
}

// AggregateReports merges multiple worker Reports into a single combined Report.
func AggregateReports(plan Plan, reports []Report) Report {
	out := Report{
		PlanID:   plan.ID,
		PlanName: plan.Name,
		Mode:     plan.ThreadGroup.Mode,
	}
	if len(reports) == 0 {
		return out
	}
	var latencies []float64
	var sumWeightedLat float64
	trendMap := make(map[int]*trendBucket)

	for i, r := range reports {
		if i == 0 || (!r.StartedAt.IsZero() && (out.StartedAt.IsZero() || r.StartedAt.Before(out.StartedAt))) {
			out.StartedAt = r.StartedAt
		}
		if r.FinishedAt.After(out.FinishedAt) {
			out.FinishedAt = r.FinishedAt
		}
		out.Metrics.TotalRequests += r.Metrics.TotalRequests
		out.Metrics.SuccessCount += r.Metrics.SuccessCount
		out.Metrics.ErrorCount += r.Metrics.ErrorCount
		out.Metrics.TotalBytes += r.Metrics.TotalBytes
		sumWeightedLat += r.Metrics.AvgMs * float64(r.Metrics.TotalRequests)
		if r.Metrics.TotalRequests > 0 {
			if out.Metrics.MinMs == 0 || r.Metrics.MinMs < out.Metrics.MinMs {
				out.Metrics.MinMs = r.Metrics.MinMs
			}
			if r.Metrics.MaxMs > out.Metrics.MaxMs {
				out.Metrics.MaxMs = r.Metrics.MaxMs
			}
		}
		for _, lat := range r.RawLatencies {
			if len(latencies) < MaxLatencySamples {
				latencies = append(latencies, lat)
			}
		}
		for _, tp := range r.Trend {
			b := trendMap[tp.Second]
			if b == nil {
				b = &trendBucket{}
				trendMap[tp.Second] = b
			}
			b.requests += tp.Requests
			b.errors += tp.ErrorCount
			b.activeVUs += tp.ActiveVUs
			b.sumLatency += tp.AvgLatencyMs * float64(tp.Requests)
		}
		out.ResultTree = append(out.ResultTree, r.ResultTree...)
	}

	if len(out.ResultTree) > MaxResultTree {
		out.ResultTree = out.ResultTree[len(out.ResultTree)-MaxResultTree:]
	}

	dur := out.FinishedAt.Sub(out.StartedAt)
	if dur < time.Millisecond {
		dur = time.Millisecond
	}
	out.Metrics.DurationMs = dur.Milliseconds()
	if out.Metrics.TotalRequests > 0 {
		out.Metrics.ErrorRate = float64(out.Metrics.ErrorCount) / float64(out.Metrics.TotalRequests)
		out.Metrics.AvgMs = sumWeightedLat / float64(out.Metrics.TotalRequests)
		out.Metrics.TPS = float64(out.Metrics.TotalRequests) / dur.Seconds()
	}
	if len(latencies) > 0 {
		slices.Sort(latencies)
		out.Metrics.P50Ms = percentile(latencies, 50)
		out.Metrics.P90Ms = percentile(latencies, 90)
		out.Metrics.P95Ms = percentile(latencies, 95)
		out.Metrics.P99Ms = percentile(latencies, 99)
	}

	var secs []int
	for s := range trendMap {
		secs = append(secs, s)
	}
	slices.Sort(secs)
	for _, s := range secs {
		b := trendMap[s]
		avg := 0.0
		if b.requests > 0 {
			avg = b.sumLatency / float64(b.requests)
		}
		out.Trend = append(out.Trend, TrendPoint{
			Second:       s,
			ActiveVUs:    b.activeVUs,
			Requests:     b.requests,
			TPS:          float64(b.requests),
			AvgLatencyMs: avg,
			ErrorCount:   b.errors,
		})
	}
	return out
}
