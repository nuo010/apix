package runner

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/apix/apix/internal/execution"
	"github.com/apix/apix/internal/service"
)

// ReportVersion versions only this report DTO, independently of model schemas.
const ReportVersion = 1

// Counts includes every request. Cancelled counts an interrupted attempt;
// unattempted requests count as Skipped, including pre-cancelled runs.
type Counts struct {
	Total     int `json:"total"`
	Passed    int `json:"passed"`
	Failed    int `json:"failed"`
	Cancelled int `json:"cancelled"`
	Skipped   int `json:"skipped"`
}

// Assertions contains counts only; assertion names and errors are untrusted.
type Assertions struct {
	Passed int `json:"passed"`
	Failed int `json:"failed"`
}

// Report is the v1 export allowlist. It contains no caller-supplied strings or
// identifiers. Ordinals identify positions within this run, not stored entities.
// Status codes, elapsed times, counts and outcomes are intentional disclosures.
// Serialize Result or Result.Report(); never add raw diagnostic fields to this
// DTO. Modifying a projected DTO afterwards is outside this safety contract.
type Report struct {
	Version    int             `json:"version"`
	Outcome    Outcome         `json:"outcome"`
	DurationNS int64           `json:"durationNs"`
	Iterations int             `json:"iterations,omitempty"`
	Counts     Counts          `json:"counts"`
	Assertions Assertions      `json:"assertions"`
	Requests   []RequestReport `json:"requests"`
}

// RequestReport deliberately omits IDs, names, URLs, methods, raw request and
// response fields, variables, scripts, logs, and arbitrary error strings.
type RequestReport struct {
	Ordinal    int             `json:"ordinal"`
	Iteration  int             `json:"iteration,omitempty"`
	Outcome    Outcome         `json:"outcome"`
	Code       Code            `json:"code"`
	Stage      execution.Stage `json:"stage"`
	Sent       bool            `json:"sent"`
	StatusCode int             `json:"statusCode,omitempty"`
	DurationNS int64           `json:"durationNs"`
	Assertions Assertions      `json:"assertions"`
}

// Report projects only allowlisted metadata, including when callers have
// modified exported diagnostic fields. Unknown enum values become fixed codes.
func (r Result) Report() Report {
	report := Report{Version: ReportVersion, Outcome: safeOutcome(r.Outcome), DurationNS: elapsed(r.Duration), Requests: make([]RequestReport, 0, len(r.Requests))}
	for _, request := range r.Requests {
		report.record(request)
	}
	return report
}

// RunReport uses Run's execution loop and v1 projection, discarding each raw
// execution result before the next request. Its duration starts after snapshotting.
func (s Snapshot) RunReport(ctx context.Context, sender service.RequestService, options Options) Report {
	return s.runReport(ctx, sender, options, IterationData{})
}

var ErrIterationLimit = errors.New("iteration request limit exceeded")

// RunDataReport runs the selected requests once per row, in file order. The
// projected aggregate includes skipped positions after failure or cancellation.
func (s Snapshot) RunDataReport(ctx context.Context, sender service.RequestService, options Options, data IterationData) (Report, error) {
	if len(data.rows) == 0 {
		return Report{}, ErrInvalidDataFile
	}
	if len(s.requests) > maxIterationRequests/len(data.rows) {
		return Report{}, ErrIterationLimit
	}
	return s.runReport(ctx, sender, options, data), nil
}

func (s Snapshot) runReport(ctx context.Context, sender service.RequestService, options Options, data IterationData) Report {
	start := time.Now()
	report := Report{Version: ReportVersion, Iterations: len(data.rows), Requests: make([]RequestReport, 0)}
	report.Outcome = s.run(ctx, sender, options, data, report.record)
	if ctx.Err() != nil {
		report.Outcome = Cancelled
	}
	report.DurationNS = elapsed(time.Since(start))
	return report
}

func (r *Report) record(request RequestResult) {
	r.Counts.Total++
	entry := request.report(r.Counts.Total)
	r.Requests = append(r.Requests, entry)
	switch entry.Outcome {
	case Passed:
		r.Counts.Passed++
	case Failed:
		r.Counts.Failed++
	case Cancelled:
		r.Counts.Cancelled++
	case Skipped:
		r.Counts.Skipped++
	}
	r.Assertions.Passed += entry.Assertions.Passed
	r.Assertions.Failed += entry.Assertions.Failed
}

// MarshalJSON makes ordinary json.Marshal(Result) safe by default.
func (r Result) MarshalJSON() ([]byte, error) { return json.Marshal(r.Report()) }

// MarshalJSON also protects individual request diagnostics from accidental JSON
// exposure. Only its numeric position is retained from the original identity.
func (r RequestResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(r.report(max(0, r.Ordinal)))
}

func (r RequestResult) report(ordinal int) RequestReport {
	entry := RequestReport{Ordinal: ordinal, Iteration: max(0, r.Iteration), Outcome: safeOutcome(r.Outcome), Code: safeCode(r.Code), Stage: safeStage(r.Stage), Sent: r.Sent, DurationNS: elapsed(r.Duration)}
	if r.Execution != nil {
		if response := r.Execution.Response; response != nil && response.StatusCode >= 100 && response.StatusCode <= 599 {
			entry.StatusCode = response.StatusCode
		}
		for _, assertion := range r.Execution.Tests.Assertions {
			if assertion.Passed {
				entry.Assertions.Passed++
			} else {
				entry.Assertions.Failed++
			}
		}
	}
	return entry
}

func elapsed(duration time.Duration) int64 { return int64(max(0, duration)) }

func safeOutcome(outcome Outcome) Outcome {
	switch outcome {
	case Passed, Failed, Cancelled, Skipped:
		return outcome
	default:
		return Failed
	}
}

func safeCode(code Code) Code {
	switch code {
	case CodeOK, CodeAssertion, CodePreScript, CodeTestScript, CodeAuth, CodeTransport, CodeCancelled, CodeUnsupportedMethod, CodeUnsupportedProtocol, CodeSkippedFailure, CodeSkippedCancellation:
		return code
	default:
		return CodeTransport
	}
}

func safeStage(stage execution.Stage) execution.Stage {
	switch stage {
	case "pending", "prepare", execution.StagePre, execution.StageValidation, execution.StageTransport, execution.StageTests, execution.StageComplete:
		return stage
	default:
		return "pending"
	}
}
