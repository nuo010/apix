package stats

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/netlog"
)

func TestComputeAndExport(t *testing.T) {
	events := []netlog.Event{
		{StatusCode: 200, Duration: 50 * time.Millisecond, Size: 1000},
		{StatusCode: 201, Duration: 150 * time.Millisecond, Size: 2000},
		{StatusCode: 404, Duration: 400 * time.Millisecond, Size: 500, ErrorCategory: "http_4xx"},
		{StatusCode: 500, Duration: 1200 * time.Millisecond, Size: 500, ErrorCategory: "http_5xx"},
		{Error: "context deadline exceeded", Duration: 3500 * time.Millisecond, ErrorCategory: "timeout"},
	}

	s := Compute(nil, events)
	if s.Total != 5 || s.Success2xx != 2 || s.Client4xx != 1 || s.Server5xx != 1 || s.NetworkErr != 1 {
		t.Fatalf("counts = %+v", s)
	}
	if s.TotalBytes != 4000 || s.MaxBytes != 2000 || s.AvgBytes != 800 {
		t.Fatalf("bytes = %+v", s)
	}
	if s.MinMs != 50 || s.MaxMs != 3500 || s.P50Ms != 400 {
		t.Fatalf("latencies = %+v", s)
	}
	if len(s.Errors) != 3 {
		t.Fatalf("errors = %+v", s.Errors)
	}

	rawJSON, err := ExportJSON(s)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Summary
	if err := json.Unmarshal(rawJSON, &decoded); err != nil || decoded.Total != 5 {
		t.Fatalf("json roundtrip failed: %v, %+v", err, decoded)
	}

	csvText, err := ExportCSV(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(csvText, "total,5") || !strings.Contains(csvText, "error_timeout,1") {
		t.Fatalf("unexpected CSV:\n%s", csvText)
	}
}
