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
// The on-screen table paints a window of the newest rows and shows this count.
const MaxResultTree = 100000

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
	// FirstByteMs is the time from send start to the first response byte (TTFB).
	FirstByteMs float64 `json:"firstByteMs,omitempty"`
	// ConnectMs sums the DNS, TCP connect and TLS phases; zero when the
	// connection was reused.
	ConnectMs float64 `json:"connectMs,omitempty"`
	Bytes     int     `json:"bytes"`
	SentBytes int     `json:"sentBytes,omitempty"`
	Error     string  `json:"error,omitempty"`
}

// SlowSampleMs is the latency at or above which an otherwise successful
// sample is kept when efficient mode is on.
const SlowSampleMs = 1000

// APIReport is one request name in the load-test report.
type APIReport struct {
	Name          string  `json:"name"`
	Method        string  `json:"method"`
	Total         int64   `json:"total"`
	Success       int64   `json:"success"`
	Fail          int64   `json:"fail"`
	ErrorRate     float64 `json:"errorRate"`
	TPS           float64 `json:"tps"`
	SentBytes     int64   `json:"sentBytes"`
	ReceivedBytes int64   `json:"receivedBytes"`
	SentKBps      float64 `json:"sentKBps"`
	RecvKBps      float64 `json:"recvKBps"`
	AvgMs         float64 `json:"avgMs"`
	MinMs         float64 `json:"minMs"`
	P50Ms         float64 `json:"p50Ms"`
	P90Ms         float64 `json:"p90Ms"`
	P95Ms         float64 `json:"p95Ms"`
	P99Ms         float64 `json:"p99Ms"`
	MaxMs         float64 `json:"maxMs"`
}

// TrendPoint aggregates activity in a single 1-second time bucket.
type TrendPoint struct {
	Second       int     `json:"second"`
	ActiveVUs    int     `json:"activeVUs"`
	Requests     int64   `json:"requests"`
	TPS          float64 `json:"tps"`
	AvgLatencyMs float64 `json:"avgLatencyMs"`
	MaxLatencyMs float64 `json:"maxLatencyMs"`
	ErrorCount   int64   `json:"errorCount"`
}

// Metrics summarizes performance statistics across a load test run.
type Metrics struct {
	TotalRequests int64   `json:"totalRequests"`
	SuccessCount  int64   `json:"successCount"`
	ErrorCount    int64   `json:"errorCount"`
	ErrorRate     float64 `json:"errorRate"`
	TotalBytes    int64   `json:"totalBytes"`
	SentBytes     int64   `json:"sentBytes,omitempty"`
	SentKBps      float64 `json:"sentKBps,omitempty"`
	RecvKBps      float64 `json:"recvKBps,omitempty"`
	DurationMs    int64   `json:"durationMs"`
	TPS           float64 `json:"tps"`
	MinMs         float64 `json:"minMs"`
	AvgMs         float64 `json:"avgMs"`
	P50Ms         float64 `json:"p50Ms"`
	P90Ms         float64 `json:"p90Ms"`
	P95Ms         float64 `json:"p95Ms"`
	P99Ms         float64 `json:"p99Ms"`
	MaxMs         float64 `json:"maxMs"`
	PeakVUs       int     `json:"peakVUs,omitempty"`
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
	APIs       []APIReport    `json:"apis,omitempty"`
	ResultTree []SampleResult `json:"resultTree"`
	WorkerID   string         `json:"workerId,omitempty"`
	Stopped    bool           `json:"stopped,omitempty"`
	ActiveVUs  int            `json:"activeVUs,omitempty"`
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
	sentBytes    int64
	sumLatency   float64
	minLatency   float64
	maxLatency   float64
	latencies    []float64
	buckets      map[int]*trendBucket
	results      []SampleResult
	apis         map[string]*apiBucket
	efficient    bool
	active       int
	peak         int
}

type apiBucket struct {
	name, method         string
	total, success, fail int64
	sent, recv           int64
	sumLat               float64
	minLat, maxLat       float64
	lat                  []float64
}

type trendBucket struct {
	requests   int64
	errors     int64
	sumLatency float64
	maxLatency float64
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
		apis:      make(map[string]*apiBucket),
		efficient: plan.Efficient,
	}
}

// Record stores one completed sample.
func (c *Collector) Record(sample SampleResult, activeVUs int) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.totalReqs++
	c.totalBytes += int64(sample.Bytes)
	c.sentBytes += int64(sample.SentBytes)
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
	if sample.LatencyMs > b.maxLatency {
		b.maxLatency = sample.LatencyMs
	}
	if activeVUs > b.activeVUs {
		b.activeVUs = activeVUs
	}
	if activeVUs > c.peak {
		c.peak = activeVUs
	}
	c.noteAPI(sample, isErr)

	keep := !c.efficient || isErr || sample.LatencyMs >= SlowSampleMs
	if !keep {
		return
	}
	if len(c.results) >= MaxResultTree {
		copy(c.results, c.results[1:])
		c.results[len(c.results)-1] = sample
	} else {
		c.results = append(c.results, sample)
	}
}

func (c *Collector) noteAPI(sample SampleResult, isErr bool) {
	name := sample.StepName
	if name == "" {
		name = sample.URL
	}
	key := sample.Method + " " + name
	b := c.apis[key]
	if b == nil {
		b = &apiBucket{name: name, method: sample.Method, minLat: sample.LatencyMs}
		c.apis[key] = b
	}
	b.total++
	b.sent += int64(sample.SentBytes)
	b.recv += int64(sample.Bytes)
	b.sumLat += sample.LatencyMs
	if sample.LatencyMs < b.minLat {
		b.minLat = sample.LatencyMs
	}
	if sample.LatencyMs > b.maxLat {
		b.maxLat = sample.LatencyMs
	}
	if len(b.lat) < MaxLatencySamples {
		b.lat = append(b.lat, sample.LatencyMs)
	}
	if isErr {
		b.fail++
	} else {
		b.success++
	}
}

func (c *Collector) apiReports(seconds float64) []APIReport {
	if seconds <= 0 {
		seconds = 0.001
	}
	keys := make([]string, 0, len(c.apis))
	for k := range c.apis {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]APIReport, 0, len(keys))
	for _, k := range keys {
		b := c.apis[k]
		row := APIReport{
			Name:          b.name,
			Method:        b.method,
			Total:         b.total,
			Success:       b.success,
			Fail:          b.fail,
			SentBytes:     b.sent,
			ReceivedBytes: b.recv,
			SentKBps:      float64(b.sent) / 1024 / seconds,
			RecvKBps:      float64(b.recv) / 1024 / seconds,
			MinMs:         b.minLat,
			MaxMs:         b.maxLat,
		}
		if b.total > 0 {
			row.ErrorRate = float64(b.fail) / float64(b.total)
			row.AvgMs = b.sumLat / float64(b.total)
			row.TPS = float64(b.total) / seconds
		}
		if len(b.lat) > 0 {
			sorted := slices.Clone(b.lat)
			slices.Sort(sorted)
			row.P50Ms = percentile(sorted, 50)
			row.P90Ms = percentile(sorted, 90)
			row.P95Ms = percentile(sorted, 95)
			row.P99Ms = percentile(sorted, 99)
		}
		out = append(out, row)
	}
	return out
}

// NoteActive records the number of virtual users currently inside the schedule.
func (c *Collector) NoteActive(n int) {
	if c == nil || n < 0 {
		return
	}
	c.mu.Lock()
	c.active = n
	if n > c.peak {
		c.peak = n
	}
	c.mu.Unlock()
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
		SentBytes:     c.sentBytes,
		DurationMs:    dur.Milliseconds(),
		MinMs:         c.minLatency,
		MaxMs:         c.maxLatency,
		PeakVUs:       c.peak,
	}
	if c.totalReqs > 0 {
		m.ErrorRate = float64(c.errorCount) / float64(c.totalReqs)
		m.AvgMs = c.sumLatency / float64(c.totalReqs)
		m.TPS = float64(c.totalReqs) / dur.Seconds()
		m.SentKBps = float64(c.sentBytes) / 1024 / dur.Seconds()
		m.RecvKBps = float64(c.totalBytes) / 1024 / dur.Seconds()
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
			MaxLatencyMs: b.maxLatency,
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
		APIs:       c.apiReports(dur.Seconds()),
		ResultTree: slices.Clone(c.results),
		ActiveVUs:  c.active,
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
	plan = plan.withGroups()
	if err := plan.Validate(); err != nil {
		return Report{}, err
	}
	sender := opts.Sender
	if sender == nil {
		sender = request.New()
	}
	if shardCount < 1 {
		shardCount = 1
	}

	// runCtx is cancelled when every virtual user has returned. Count mode has
	// no deadline, so the progress goroutine would otherwise block Run forever.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	for i := range plan.ThreadGroups {
		if plan.ThreadGroups[i].Enabled && plan.ThreadGroups[i].Mode != "" {
			plan.ThreadGroup.Mode = plan.ThreadGroups[i].Mode
			break
		}
	}
	collector := NewCollector(plan)
	var activeCount atomic.Int32
	startTime := time.Now()

	var progressDone chan struct{}
	if opts.OnProgress != nil {
		publish := func() {
			collector.NoteActive(int(activeCount.Load()))
			opts.OnProgress(collector.Snapshot(false))
		}
		publish()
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
					publish()
				}
			}
		}()
	}

	var wg sync.WaitGroup
	for _, group := range plan.ThreadGroups {
		if !group.Enabled {
			continue
		}
		wg.Go(func() {
			runThreadGroup(runCtx, group, startTime, plan.Variables, sender, collector, &activeCount, shardIndex, shardCount)
		})
	}
	wg.Wait()
	cancel()
	if progressDone != nil {
		<-progressDone
	}
	collector.Finish()
	report := collector.Snapshot(opts.IncludeRaw)
	report.Stopped = ctx.Err() != nil
	report.ActiveVUs = 0
	return report, nil
}

func runThreadGroup(ctx context.Context, group ThreadGroup, start time.Time, variables []model.KV, sender service.RequestService, collector *Collector, activeCount *atomic.Int32, shardIndex, shardCount int) {
	maxVUs := group.MaxConcurrency()
	groupCtx := ctx
	deadline := time.Time{}
	if group.DurationMs > 0 {
		deadline = start.Add(time.Duration(group.DurationMs) * time.Millisecond)
		grace := time.Duration(max(0, group.GraceMs)) * time.Millisecond
		var cancel context.CancelFunc
		groupCtx, cancel = context.WithDeadline(ctx, deadline.Add(grace))
		defer cancel()
	}
	var wg sync.WaitGroup
	for offset := shardIndex; offset < maxVUs; offset += shardCount {
		vuID := offset + 1
		wg.Go(func() {
			runVU(groupCtx, vuID, start, deadline, group, variables, sender, collector, activeCount)
		})
	}
	wg.Wait()
}

func runVU(ctx context.Context, vuID int, startTime time.Time, deadline time.Time, group ThreadGroup, variables []model.KV, sender service.RequestService, collector *Collector, activeCount *atomic.Int32) {
	timed := !deadline.IsZero()
	iterations := group.Iterations
	if iterations < 1 {
		iterations = 1
	}
	admitted := false
	release := func() {
		if admitted {
			activeCount.Add(-1)
			admitted = false
		}
	}
	defer release()

	for iter := 0; ; {
		if ctx.Err() != nil {
			return
		}
		if timed {
			if !time.Now().Before(deadline) {
				return
			}
			target := ComputeTargetVUs(group, time.Since(startTime))
			if vuID > target {
				release()
				if !sleepContext(ctx, 20*time.Millisecond) {
					return
				}
				continue
			}
		} else if iter >= iterations {
			return
		}
		if !admitted {
			cur := int(activeCount.Add(1))
			admitted = true
			collector.NoteActive(cur)
		}
		vuVars := slices.Clone(variables)
		for _, step := range group.Steps {
			if ctx.Err() != nil {
				return
			}
			if timed && !time.Now().Before(deadline) {
				return
			}
			req := step.Request
			if req.Options.TimeoutMs == 0 {
				req.Options.TimeoutMs = 10000
			}
			stepStart := time.Now()
			resp, err := sender.Send(ctx, req, vuVars)
			elapsedMs := float64(time.Since(stepStart)) / float64(time.Millisecond)
			sample := SampleResult{
				Timestamp: time.Now().UTC(),
				VUID:      vuID,
				StepName:  step.Name,
				Method:    string(req.Method),
				URL:       req.URL,
				LatencyMs: elapsedMs,
				SentBytes: requestSentBytes(req),
			}
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				sample.Error = err.Error()
			} else {
				sample.StatusCode = resp.StatusCode
				sample.Bytes = len(resp.Body)
				if resp.Duration > 0 {
					sample.LatencyMs = float64(resp.Duration) / float64(time.Millisecond)
				}
				sample.ConnectMs, sample.FirstByteMs = samplePhaseMs(resp.Timeline)
				for _, ext := range step.Extractors {
					if val, ok := ExtractValue(ext, resp); ok {
						vuVars = upsertVar(vuVars, ext.Name, val)
					}
				}
			}
			collector.Record(sample, int(activeCount.Load()))
			if step.ThinkTimeMs > 0 && !sleepContext(ctx, time.Duration(step.ThinkTimeMs)*time.Millisecond) {
				return
			}
		}
		iter++
	}
}

// samplePhaseMs derives the connect cost and the time to first byte from the
// response timeline. Reused connections skip the DNS/connect/TLS phases, so a
// zero connect time is meaningful. The download phase start marks the first
// response byte; its absence (an empty body still downloads headers, so this is
// rare) leaves FirstByteMs at zero and the table shows a dash.
func samplePhaseMs(timeline []model.Phase) (connectMs, firstByteMs float64) {
	for _, p := range timeline {
		switch p.Kind {
		case model.PhaseDNS, model.PhaseConnect, model.PhaseTLS:
			connectMs += float64(p.Duration) / float64(time.Millisecond)
		case model.PhaseDownload:
			if firstByteMs == 0 {
				firstByteMs = float64(p.Start) / float64(time.Millisecond)
			}
		}
	}
	return connectMs, firstByteMs
}

func requestSentBytes(req model.Request) int {
	n := len(req.Method) + len(req.URL) + len(req.Body.Text)
	for _, row := range req.Headers {
		if row.Disabled || strings.TrimSpace(row.Key) == "" {
			continue
		}
		n += len(row.Key) + len(row.Value)
	}
	for _, row := range req.Params {
		if row.Disabled || strings.TrimSpace(row.Key) == "" {
			continue
		}
		n += len(row.Key) + len(row.Value)
	}
	return n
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
	if err := cw.Write([]string{"timestamp", "vu_id", "step", "method", "url", "status_code", "latency_ms", "first_byte_ms", "connect_ms", "bytes", "error"}); err != nil {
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
			fmt.Sprintf("%.2f", s.FirstByteMs),
			fmt.Sprintf("%.2f", s.ConnectMs),
			strconv.Itoa(s.Bytes),
			s.Error,
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
