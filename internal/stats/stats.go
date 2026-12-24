// Package stats computes response time distributions, payload size totals,
// and error categorizations from history and network event records, with JSON/CSV export.
package stats

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/netlog"
)

// Bucket counts requests falling into one latency range.
type Bucket struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// CategoryCount counts errors in one diagnostic category.
type CategoryCount struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// Summary holds aggregated response metrics.
type Summary struct {
	Total       int             `json:"total"`
	Success2xx  int             `json:"success2xx"`
	Redirect3xx int             `json:"redirect3xx"`
	Client4xx   int             `json:"client4xx"`
	Server5xx   int             `json:"server5xx"`
	NetworkErr  int             `json:"networkErrors"`
	SuccessRate float64         `json:"successRate"`
	MinMs       float64         `json:"minMs"`
	AvgMs       float64         `json:"avgMs"`
	P50Ms       float64         `json:"p50Ms"`
	P90Ms       float64         `json:"p90Ms"`
	P95Ms       float64         `json:"p95Ms"`
	P99Ms       float64         `json:"p99Ms"`
	MaxMs       float64         `json:"maxMs"`
	TotalBytes  int64           `json:"totalBytes"`
	AvgBytes    int64           `json:"avgBytes"`
	MaxBytes    int64           `json:"maxBytes"`
	Buckets     []Bucket        `json:"latencyBuckets"`
	Errors      []CategoryCount `json:"errorCategories"`
}

type sample struct {
	statusCode int
	duration   time.Duration
	size       int64
	errMsg     string
	errCat     string
}

// Compute aggregates statistics from network events (preferred when non-empty
// because they include exact payload sizes) or from history entries.
func Compute(entries []model.HistoryEntry, events []netlog.Event) Summary {
	var samples []sample
	if len(events) > 0 {
		samples = make([]sample, 0, len(events))
		for _, e := range events {
			samples = append(samples, sample{
				statusCode: e.StatusCode,
				duration:   e.Duration,
				size:       e.Size,
				errMsg:     e.Error,
				errCat:     e.ErrorCategory,
			})
		}
	} else {
		samples = make([]sample, 0, len(entries))
		for _, e := range entries {
			samples = append(samples, sample{
				statusCode: e.StatusCode,
				duration:   e.Duration,
				errMsg:     e.Error,
				errCat:     netlog.CategorizeError(e.StatusCode, e.Error),
			})
		}
	}
	return computeSamples(samples)
}

func computeSamples(samples []sample) Summary {
	s := Summary{
		Total: len(samples),
		Buckets: []Bucket{
			{Label: "<100ms"},
			{Label: "100-300ms"},
			{Label: "300ms-1s"},
			{Label: "1-3s"},
			{Label: ">3s"},
		},
	}
	if len(samples) == 0 {
		return s
	}

	durations := make([]float64, 0, len(samples))
	errMap := make(map[string]int)
	var sumMs float64

	for _, item := range samples {
		if item.errMsg != "" || item.statusCode == 0 {
			s.NetworkErr++
		} else {
			switch item.statusCode / 100 {
			case 2:
				s.Success2xx++
			case 3:
				s.Redirect3xx++
			case 4:
				s.Client4xx++
			case 5:
				s.Server5xx++
			}
		}
		if item.errCat != "" {
			errMap[item.errCat]++
		}
		if item.duration > 0 {
			ms := float64(item.duration) / float64(time.Millisecond)
			durations = append(durations, ms)
			sumMs += ms
			switch {
			case ms < 100:
				s.Buckets[0].Count++
			case ms < 300:
				s.Buckets[1].Count++
			case ms < 1000:
				s.Buckets[2].Count++
			case ms < 3000:
				s.Buckets[3].Count++
			default:
				s.Buckets[4].Count++
			}
		}
		if item.size > 0 {
			s.TotalBytes += item.size
			if item.size > s.MaxBytes {
				s.MaxBytes = item.size
			}
		}
	}

	s.SuccessRate = float64(s.Success2xx) * 100 / float64(s.Total)
	s.AvgBytes = s.TotalBytes / int64(s.Total)

	if len(durations) > 0 {
		sort.Float64s(durations)
		s.MinMs = durations[0]
		s.MaxMs = durations[len(durations)-1]
		s.AvgMs = sumMs / float64(len(durations))
		s.P50Ms = percentile(durations, 50)
		s.P90Ms = percentile(durations, 90)
		s.P95Ms = percentile(durations, 95)
		s.P99Ms = percentile(durations, 99)
	}

	for cat, count := range errMap {
		s.Errors = append(s.Errors, CategoryCount{Category: cat, Count: count})
	}
	sort.Slice(s.Errors, func(i, j int) bool {
		if s.Errors[i].Count != s.Errors[j].Count {
			return s.Errors[i].Count > s.Errors[j].Count
		}
		return s.Errors[i].Category < s.Errors[j].Category
	})
	return s
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// ExportJSON renders s as indented JSON.
func ExportJSON(s Summary) ([]byte, error) {
	return json.MarshalIndent(s, "", "  ")
}

// ExportCSV renders s as a two-column metric/value CSV report.
func ExportCSV(s Summary) (string, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	rows := [][]string{
		{"metric", "value"},
		{"total", strconv.Itoa(s.Total)},
		{"success_2xx", strconv.Itoa(s.Success2xx)},
		{"redirect_3xx", strconv.Itoa(s.Redirect3xx)},
		{"client_4xx", strconv.Itoa(s.Client4xx)},
		{"server_5xx", strconv.Itoa(s.Server5xx)},
		{"network_errors", strconv.Itoa(s.NetworkErr)},
		{"success_rate_pct", fmt.Sprintf("%.2f", s.SuccessRate)},
		{"min_ms", fmt.Sprintf("%.2f", s.MinMs)},
		{"avg_ms", fmt.Sprintf("%.2f", s.AvgMs)},
		{"p50_ms", fmt.Sprintf("%.2f", s.P50Ms)},
		{"p90_ms", fmt.Sprintf("%.2f", s.P90Ms)},
		{"p95_ms", fmt.Sprintf("%.2f", s.P95Ms)},
		{"p99_ms", fmt.Sprintf("%.2f", s.P99Ms)},
		{"max_ms", fmt.Sprintf("%.2f", s.MaxMs)},
		{"total_bytes", strconv.FormatInt(s.TotalBytes, 10)},
		{"avg_bytes", strconv.FormatInt(s.AvgBytes, 10)},
		{"max_bytes", strconv.FormatInt(s.MaxBytes, 10)},
	}
	for _, b := range s.Buckets {
		rows = append(rows, []string{"bucket_" + b.Label, strconv.Itoa(b.Count)})
	}
	for _, e := range s.Errors {
		rows = append(rows, []string{"error_" + e.Category, strconv.Itoa(e.Count)})
	}
	if err := w.WriteAll(rows); err != nil {
		return "", err
	}
	return buf.String(), nil
}
