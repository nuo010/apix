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
	"github.com/apix/apix/internal/storage"
)

// WorkerTask is dispatched by a MasterCoordinator to a WorkerServer.
type WorkerTask struct {
	Plan       Plan   `json:"plan"`
	ShardIndex int    `json:"shardIndex"`
	ShardCount int    `json:"shardCount"`
	RunID      string `json:"runId,omitempty"`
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
	var runs sync.Map
	execute := func(rw http.ResponseWriter, r *http.Request) {
		var task WorkerTask
		if err := json.NewDecoder(r.Body).Decode(&task); err != nil {
			http.Error(rw, "invalid task payload", http.StatusBadRequest)
			return
		}
		if err := task.Plan.Validate(); err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		ctx := r.Context()
		if r.URL.Path == "/execute" {
			task.ShardIndex, task.ShardCount = 0, 1
		} else {
			if task.ShardCount < 1 || task.ShardCount > task.Plan.DispatchConcurrency() ||
				task.ShardIndex < 0 || task.ShardIndex >= task.ShardCount || task.RunID == "" {
				http.Error(rw, "invalid load shard", http.StatusBadRequest)
				return
			}
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			defer cancel()
			if _, loaded := runs.LoadOrStore(task.RunID, cancel); loaded {
				http.Error(rw, "load shard already running", http.StatusConflict)
				return
			}
			defer runs.Delete(task.RunID)
			// Acknowledge registration so a stop request cannot overtake the start.
			rw.Header().Set("Content-Type", "application/json")
			if err := http.NewResponseController(rw).Flush(); err != nil {
				return
			}
		}
		rep, err := runShard(ctx, task.Plan, RunOptions{Sender: w.Sender, IncludeRaw: true}, task.ShardIndex, task.ShardCount)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		rep.WorkerID = w.ID
		if r.URL.Path == "/execute" {
			rw.Header().Set("Content-Type", "application/json")
		}
		_ = json.NewEncoder(rw).Encode(rep)
	}
	mux.HandleFunc("POST /execute", execute)
	mux.HandleFunc("POST /execute-shard", execute)
	mux.HandleFunc("POST /stop-shard/{id}", func(rw http.ResponseWriter, r *http.Request) {
		if cancel, ok := runs.Load(r.PathValue("id")); ok {
			cancel.(context.CancelFunc)()
		}
		rw.WriteHeader(http.StatusNoContent)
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

// Execute runs the plan across workers and aggregates the reports.
func (m *MasterCoordinator) Execute(ctx context.Context, plan Plan) (Report, error) {
	return m.ExecuteWithStop(ctx, plan, context.Background())
}

// ExecuteWithStop asks workers to finalize their reports when stop is canceled, while ctx owns the connections.
func (m *MasterCoordinator) ExecuteWithStop(ctx context.Context, plan Plan, stop context.Context) (Report, error) {
	workers := m.Workers()
	if len(workers) == 0 {
		return Report{}, errors.New("no workers registered")
	}
	if err := plan.Validate(); err != nil {
		return Report{}, err
	}

	workers = workers[:min(len(workers), plan.DispatchConcurrency())]
	runID := storage.NewID()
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
				Plan:       plan,
				ShardIndex: idx,
				ShardCount: len(workers),
				RunID:      runID,
			}
			rep, err := m.dispatchOne(ctx, baseURL, task, stop)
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

func (m *MasterCoordinator) dispatchOne(ctx context.Context, baseURL string, task WorkerTask, stop context.Context) (Report, error) {
	body, err := json.Marshal(task)
	if err != nil {
		return Report{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/execute-shard", bytes.NewReader(body))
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
	if stop.Done() != nil {
		unregister := context.AfterFunc(stop, func() {
			stopCtx, done := context.WithTimeout(ctx, 2*time.Second)
			defer done()
			request, err := http.NewRequestWithContext(stopCtx, http.MethodPost, baseURL+"/stop-shard/"+task.RunID, nil)
			if err == nil {
				var response *http.Response
				response, err = m.client.Do(request)
				if err == nil {
					response.Body.Close()
					if response.StatusCode == http.StatusNoContent {
						return
					}
				}
			}
			cancel()
		})
		defer unregister()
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
		out.Stopped = out.Stopped || r.Stopped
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
		out.Metrics.SentBytes += r.Metrics.SentBytes
		sumWeightedLat += r.Metrics.AvgMs * float64(r.Metrics.TotalRequests)
		if r.Metrics.TotalRequests > 0 {
			if out.Metrics.MinMs == 0 || r.Metrics.MinMs < out.Metrics.MinMs {
				out.Metrics.MinMs = r.Metrics.MinMs
			}
			if r.Metrics.MaxMs > out.Metrics.MaxMs {
				out.Metrics.MaxMs = r.Metrics.MaxMs
			}
		}
		if r.Metrics.PeakVUs > out.Metrics.PeakVUs {
			out.Metrics.PeakVUs = r.Metrics.PeakVUs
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
