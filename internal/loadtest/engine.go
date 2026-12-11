package loadtest

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/request"
)

// MaxResultTree caps stored per-request samples so memory stays bounded.
const MaxResultTree = 200

// MaxLatencySamples caps stored raw latencies for percentile calculation.
const MaxLatencySamples = 50000

// SampleResult is one recorded request execution in the bounded result tree.
type SampleResult struct {
	Timestamp  time.Time `json:"timestamp"`
	VUID       int       `json:"vuId"`
	StepName   string    `json:"stepName"`
	Method     string    `json:"method"`
	URL        string    `json:"url"`
	StatusCode int       `json:"statusCode"`
	LatencyMs  float64   `json:"latencyMs"`
	Bytes      int       `json:"bytes"`
	Error      string    `json:"error,omitempty"`
}

// TrendPoint aggregates activity in a single 1-second time bucket.
type TrendPoint struct {
	Second       int     `json:"second"`
	ActiveVUs    int     `json:"activeVUs"`
	Requests     int64   `json:"requests"`
	TPS          float64 `json:"tps"`
	AvgLatencyMs float64 `json:"avgLatencyMs"`
	ErrorCount   int64   `json:"errorCount"`
}

// Metrics summarizes performance statistics across a load test run.
type Metrics struct {
	TotalRequests int64   `json:"totalRequests"`
	SuccessCount  int64   `json:"successCount"`
	ErrorCount    int64   `json:"errorCount"`
	ErrorRate     float64 `json:"errorRate"`
	TotalBytes    int64   `json:"totalBytes"`
	DurationMs    int64   `json:"durationMs"`
	TPS           float64 `json:"tps"`
	MinMs         float64 `json:"minMs"`
	AvgMs         float64 `json:"avgMs"`
	P50Ms         float64 `json:"p50Ms"`
	P90Ms         float64 `json:"p90Ms"`
	P95Ms         float64 `json:"p95Ms"`
	P99Ms         float64 `json:"p99Ms"`
	MaxMs         float64 `json:"maxMs"`
}

// Report is the complete snapshot or final result of a load test execution.
type Report struct {
	PlanID     string         `json:"planId"`
	PlanName   string         `json:"planName"`
	Mode       LoadMode       `json:"mode"`
	StartedAt  time.Time      `json:"startedAt"`
	FinishedAt time.Time      `json:"finishedAt,omitempty"`
	Metrics    Metrics        `json:"metrics"`
	Trend      []TrendPoint   `json:"trend"`
	ResultTree []SampleResult `json:"resultTree"`
	WorkerID   string         `json:"workerId,omitempty"`
	Stopped    bool           `json:"stopped,omitempty"`
	// RawLatencies is populated optionally for distributed percentile merging.
	RawLatencies []float64 `json:"rawLatencies,omitempty"`
}

// Collector gathers thread-safe real-time metrics during a run.
type Collector struct {
	mu           sync.Mutex
	planID       string
	planName     string
	mode         LoadMode
	startedAt    time.Time
	finishedAt   time.Time
	totalReqs    int64
	successCount int64
	errorCount   int64
	totalBytes   int64
	sumLatency   float64
	minLatency   float64
	maxLatency   float64
	latencies    []float64
	buckets      map[int]*trendBucket
	results      []SampleResult
}

type trendBucket struct {
	requests   int64
	errors     int64
	sumLatency float64
	activeVUs  int
}

// NewCollector initializes a metrics collector for plan.
func NewCollector(plan Plan) *Collector {
	return &Collector{
		planID:    plan.ID,
		planName:  plan.Name,
		mode:      plan.ThreadGroup.Mode,
		startedAt: time.Now().UTC(),
		buckets:   make(map[int]*trendBucket),
	}
}

// Record stores one completed sample.
func (c *Collector) Record(sample SampleResult, activeVUs int) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.totalReqs++
	c.totalBytes += int64(sample.Bytes)
	c.sumLatency += sample.LatencyMs
	if c.totalReqs == 1 || sample.LatencyMs < c.minLatency {
		c.minLatency = sample.LatencyMs
	}
	if sample.LatencyMs > c.maxLatency {
		c.maxLatency = sample.LatencyMs
	}
	isErr := sample.Error != "" || sample.StatusCode >= 400 || sample.StatusCode == 0
	if isErr {
		c.errorCount++
	} else {
		c.successCount++
	}
	if len(c.latencies) < MaxLatencySamples {
		c.latencies = append(c.latencies, sample.LatencyMs)
	}

	sec := int(sample.Timestamp.Sub(c.startedAt).Seconds())
	if sec < 0 {
		sec = 0
	}
	b := c.buckets[sec]
	if b == nil {
		b = &trendBucket{}
		c.buckets[sec] = b
	}
	b.requests++
	if isErr {
		b.errors++
	}
	b.sumLatency += sample.LatencyMs
	if activeVUs > b.activeVUs {
		b.activeVUs = activeVUs
	}

	if len(c.results) >= MaxResultTree {
		copy(c.results, c.results[1:])
		c.results[len(c.results)-1] = sample
	} else {
		c.results = append(c.results, sample)
	}
}

// Finish stamps the end time of the run.
func (c *Collector) Finish() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.finishedAt = time.Now().UTC()
}

// Snapshot builds a point-in-time Report.
func (c *Collector) Snapshot(includeRaw bool) Report {
	c.mu.Lock()
	defer c.mu.Unlock()

	end := c.finishedAt
	if end.IsZero() {
		end = time.Now().UTC()
	}
	dur := end.Sub(c.startedAt)
	if dur < time.Millisecond {
		dur = time.Millisecond
	}

	m := Metrics{
		TotalRequests: c.totalReqs,
		SuccessCount:  c.successCount,
		ErrorCount:    c.errorCount,
		TotalBytes:    c.totalBytes,
		DurationMs:    dur.Milliseconds(),
		MinMs:         c.minLatency,
		MaxMs:         c.maxLatency,
	}
	if c.totalReqs > 0 {
		m.ErrorRate = float64(c.errorCount) / float64(c.totalReqs)
		m.AvgMs = c.sumLatency / float64(c.totalReqs)
		m.TPS = float64(c.totalReqs) / dur.Seconds()
	}
	if len(c.latencies) > 0 {
		sorted := slices.Clone(c.latencies)
		slices.Sort(sorted)
		m.P50Ms = percentile(sorted, 50)
		m.P90Ms = percentile(sorted, 90)
		m.P95Ms = percentile(sorted, 95)
		m.P99Ms = percentile(sorted, 99)
	}

	var keys []int
	for k := range c.buckets {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	trend := make([]TrendPoint, 0, len(keys))
	for _, k := range keys {
		b := c.buckets[k]
		avg := 0.0
		if b.requests > 0 {
			avg = b.sumLatency / float64(b.requests)
		}
		trend = append(trend, TrendPoint{
			Second:       k,
			ActiveVUs:    b.activeVUs,
			Requests:     b.requests,
			TPS:          float64(b.requests),
			AvgLatencyMs: avg,
			ErrorCount:   b.errors,
		})
	}

	rep := Report{
		PlanID:     c.planID,
		PlanName:   c.planName,
		Mode:       c.mode,
		StartedAt:  c.startedAt,
		FinishedAt: c.finishedAt,
		Metrics:    m,
		Trend:      trend,
		ResultTree: slices.Clone(c.results),
	}
	if includeRaw {
		rep.RawLatencies = slices.Clone(c.latencies)
	}
	return rep
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 100 {
		return sorted[len(sorted)-1]
	}
	idx := int(math.Ceil(p/100.0*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// RunOptions configures a local load test execution.
type RunOptions struct {
	Sender        service.RequestService
	OnProgress    func(Report)
	IncludeRaw    bool
	ProgressEvery time.Duration
}

// Run executes plan to completion or context cancellation and returns the final Report.
func Run(ctx context.Context, plan Plan, opts RunOptions) (Report, error) {
	return runShard(ctx, plan, opts, 0, 1)
}

func runShard(ctx context.Context, plan Plan, opts RunOptions, shardIndex, shardCount int) (Report, error) {
	if err := plan.Validate(); err != nil {
		return Report{}, err
	}
	sender := opts.Sender
	if sender == nil {
		sender = request.New()
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if plan.ThreadGroup.DurationMs > 0 {
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(plan.ThreadGroup.DurationMs)*time.Millisecond)
		defer cancel()
	}

	collector := NewCollector(plan)
	maxVUs := plan.ThreadGroup.MaxConcurrency()
	var activeCount atomic.Int32
	startTime := time.Now()

	// Optional periodic progress callback.
	var progressDone chan struct{}
	if opts.OnProgress != nil {
		interval := opts.ProgressEvery
		if interval <= 0 {
			interval = 250 * time.Millisecond
		}
		progressDone = make(chan struct{})
		go func() {
			defer close(progressDone)
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-runCtx.Done():
					return
				case <-ticker.C:
					opts.OnProgress(collector.Snapshot(false))
				}
			}
		}()
	}

	var wg sync.WaitGroup
	for offset := shardIndex; offset < maxVUs; offset += shardCount {
		wg.Go(func() {
			runVU(runCtx, offset+1, startTime, plan, sender, collector, &activeCount)
		})
	}
	wg.Wait()
	if progressDone != nil {
		if cancel != nil {
			cancel()
		}
		<-progressDone
	}
	collector.Finish()
	report := collector.Snapshot(opts.IncludeRaw)
	report.Stopped = ctx.Err() != nil
	return report, nil
}

func runVU(ctx context.Context, vuID int, startTime time.Time, plan Plan, sender service.RequestService, collector *Collector, activeCount *atomic.Int32) {
	iterations := plan.ThreadGroup.Iterations
	useDuration := plan.ThreadGroup.DurationMs > 0

	for iter := 0; ; iter++ {
		if ctx.Err() != nil {
			return
		}
		if !useDuration && iter >= iterations {
			return
		}
		// Gate VU activity according to the thread group schedule.
		for {
			if ctx.Err() != nil {
				return
			}
			elapsed := time.Since(startTime)
			target := ComputeTargetVUs(plan.ThreadGroup, elapsed)
			if vuID <= target {
				break
			}
			if plan.ThreadGroup.Mode == ModeSpike && plan.ThreadGroup.spikeEnded(elapsed) {
				return
			}
			if !sleepContext(ctx, 25*time.Millisecond) {
				return
			}
		}

		cur := int(activeCount.Add(1))
		vuVars := slices.Clone(plan.Variables)
		for _, step := range plan.Steps {
			if ctx.Err() != nil {
				activeCount.Add(-1)
				return
			}
			stepStart := time.Now()
			resp, err := sender.Send(ctx, step.Request, vuVars)
			elapsedMs := float64(time.Since(stepStart).Microseconds()) / 1000.0

			sample := SampleResult{
				Timestamp: time.Now().UTC(),
				VUID:      vuID,
				StepName:  step.Name,
				Method:    string(step.Request.Method),
				URL:       step.Request.URL,
				LatencyMs: elapsedMs,
			}
			if err != nil {
				if ctx.Err() != nil {
					activeCount.Add(-1)
					return
				}
				sample.Error = err.Error()
			} else {
				sample.StatusCode = resp.StatusCode
				sample.Bytes = len(resp.Body)
				if resp.Duration > 0 {
					sample.LatencyMs = float64(resp.Duration.Microseconds()) / 1000.0
				}
				for _, ext := range step.Extractors {
					if val, ok := ExtractValue(ext, resp); ok {
						vuVars = upsertVar(vuVars, ext.Name, val)
					}
				}
			}
			collector.Record(sample, cur)

			if step.ThinkTimeMs > 0 {
				if !sleepContext(ctx, time.Duration(step.ThinkTimeMs)*time.Millisecond) {
					activeCount.Add(-1)
					return
				}
			}
		}
		activeCount.Add(-1)
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func upsertVar(kvs []model.KV, key, value string) []model.KV {
	if key == "" {
		return kvs
	}
	for i := range kvs {
		if kvs[i].Key == key {
			kvs[i].Value = value
			kvs[i].Disabled = false
			return kvs
		}
	}
	return append(kvs, model.KV{Key: key, Value: value})
}

// ExtractValue extracts a variable from resp using ext.
func ExtractValue(ext Extractor, resp model.Response) (string, bool) {
	if ext.Name == "" || ext.Source == "" {
		return "", false
	}
	switch ext.Kind {
	case ExtractHeader:
		for _, h := range resp.Headers {
			if strings.EqualFold(h.Key, ext.Source) {
				return h.Value, true
			}
		}
		return "", false
	case ExtractJSON:
		return extractJSONPath(resp.Body, ext.Source)
	default:
		return "", false
	}
}

// extractJSONPath evaluates simple dot and array-index paths like "$.data.items[0].id"
// or "token" against JSON bytes.
func extractJSONPath(body []byte, path string) (string, bool) {
	var cur any
	if err := json.Unmarshal(body, &cur); err != nil {
		return "", false
	}
	path = strings.TrimSpace(path)
	path = strings.TrimPrefix(path, "$.")
	path = strings.TrimPrefix(path, "$")
	if path == "" {
		return formatScalar(cur)
	}
	segments := strings.Split(path, ".")
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		// Handle optional array index suffix like items[0].
		key := seg
		index := -1
		if lb := strings.IndexByte(seg, '['); lb >= 0 && strings.HasSuffix(seg, "]") {
			key = seg[:lb]
			idx, err := strconv.Atoi(seg[lb+1 : len(seg)-1])
			if err != nil || idx < 0 {
				return "", false
			}
			index = idx
		}
		if key != "" {
			obj, ok := cur.(map[string]any)
			if !ok {
				return "", false
			}
			cur, ok = obj[key]
			if !ok {
				return "", false
			}
		}
		if index >= 0 {
			arr, ok := cur.([]any)
			if !ok || index >= len(arr) {
				return "", false
			}
			cur = arr[index]
		}
	}
	return formatScalar(cur)
}

func formatScalar(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case string:
		return x, true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return "", false
		}
		return string(b), true
	}
}

// ExportJSON writes rep as indented JSON.
func ExportJSON(w io.Writer, rep Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

// ExportCSV writes summary metrics and result tree rows as CSV.
func ExportCSV(w io.Writer, rep Report) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"timestamp", "vu_id", "step", "method", "url", "status_code", "latency_ms", "bytes", "error"}); err != nil {
		return err
	}
	for _, s := range rep.ResultTree {
		if err := cw.Write([]string{
			s.Timestamp.Format(time.RFC3339Nano),
			strconv.Itoa(s.VUID),
			s.StepName,
			s.Method,
			s.URL,
			strconv.Itoa(s.StatusCode),
			fmt.Sprintf("%.2f", s.LatencyMs),
			strconv.Itoa(s.Bytes),
			s.Error,
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
