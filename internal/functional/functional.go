// Package functional orchestrates cross-collection functional test suites
// persisted in functional_config.json, with assertions summaries and CI reports.
package functional

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/apix/apix/internal/execution"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/runner"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/storage"
)

const ConfigFileName = "functional_config.json"

var (
	ErrNotFound    = errors.New("functional test suite not found")
	ErrInvalidName = errors.New("suite name must not be empty")
)

// Suite is a cross-collection functional test configuration.
type Suite struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Description      string `json:"description,omitempty"`
	EnvironmentID    string `json:"environmentId,omitempty"`
	Bail             bool   `json:"bail,omitempty"`
	UseCookieSession bool   `json:"useCookieSession,omitempty"`
	Steps            []Step `json:"steps,omitempty"`
}

// Step references a saved request inside any collection.
type Step struct {
	ID           string `json:"id"`
	Name         string `json:"name,omitempty"`
	CollectionID string `json:"collectionId"`
	RequestID    string `json:"requestId"`
	Disabled     bool   `json:"disabled,omitempty"`
}

// Clone returns a deep copy of Suite.
func (s Suite) Clone() Suite {
	s.Steps = slices.Clone(s.Steps)
	return s
}

type configFile struct {
	Version int     `json:"version"`
	Suites  []Suite `json:"suites"`
}

// Store persists functional test suites in <dir>/functional_config.json (or a
// custom config path).
type Store struct {
	mu     sync.RWMutex
	path   string
	suites []Suite
}

// OpenStore opens functional_config.json inside dir.
func OpenStore(dir string) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("functional store directory is empty")
	}
	return OpenFile(filepath.Join(dir, ConfigFileName))
}

// OpenFile opens a specific functional config JSON file.
func OpenFile(path string) (*Store, error) {
	s := &Store{path: path}
	var saved configFile
	if err := storage.ReadJSON(path, &saved); err == nil {
		s.suites = saved.Suites
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

// Path returns the backing JSON file path.
func (s *Store) Path() string { return s.path }

// List returns deep copies of all suites.
func (s *Store) List() []Suite {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Suite, len(s.suites))
	for i, suite := range s.suites {
		out[i] = suite.Clone()
	}
	return out
}

// Get returns a suite by ID or name.
func (s *Store) Get(idOrName string) (Suite, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, suite := range s.suites {
		if suite.ID == idOrName || strings.EqualFold(suite.Name, idOrName) {
			return suite.Clone(), true
		}
	}
	return Suite{}, false
}

// Save creates or updates a suite and persists functional_config.json.
func (s *Store) Save(suite Suite) (Suite, error) {
	suite.Name = strings.TrimSpace(suite.Name)
	if suite.Name == "" {
		return Suite{}, ErrInvalidName
	}
	if suite.ID == "" {
		suite.ID = storage.NewID()
	}
	suite = suite.Clone()
	for i := range suite.Steps {
		if suite.Steps[i].ID == "" {
			suite.Steps[i].ID = storage.NewID()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := false
	for i := range s.suites {
		if s.suites[i].ID == suite.ID {
			s.suites[i] = suite
			updated = true
			break
		}
	}
	if !updated {
		s.suites = append(s.suites, suite)
	}
	if err := storage.WriteJSON(s.path, configFile{Version: 1, Suites: s.suites}); err != nil {
		return Suite{}, err
	}
	return suite.Clone(), nil
}

// Delete removes a suite by ID.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, suite := range s.suites {
		if suite.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	s.suites = append(s.suites[:idx], s.suites[idx+1:]...)
	return storage.WriteJSON(s.path, configFile{Version: 1, Suites: s.suites})
}

// RunOptions overrides suite execution flags at call time.
type RunOptions struct {
	Bail          bool
	EnvironmentID string
}

// AssertionSummary records one assertion outcome from a step's test script.
type AssertionSummary struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Error  string `json:"error,omitempty"`
}

// StepResult records the execution result of one step in a Suite.
type StepResult struct {
	Ordinal      int                `json:"ordinal"`
	StepID       string             `json:"stepId"`
	Name         string             `json:"name"`
	CollectionID string             `json:"collectionId"`
	RequestID    string             `json:"requestId"`
	Method       string             `json:"method,omitempty"`
	Outcome      runner.Outcome     `json:"outcome"`
	StatusCode   int                `json:"statusCode,omitempty"`
	DurationMs   int64              `json:"durationMs"`
	Error        string             `json:"error,omitempty"`
	Assertions   []AssertionSummary `json:"assertions,omitempty"`
}

// SuiteReport is the structured execution summary for GUI and headless CLI.
type SuiteReport struct {
	SuiteID          string         `json:"suiteId"`
	SuiteName        string         `json:"suiteName"`
	Outcome          runner.Outcome `json:"outcome"`
	DurationMs       int64          `json:"durationMs"`
	TotalSteps       int            `json:"totalSteps"`
	PassedSteps      int            `json:"passedSteps"`
	FailedSteps      int            `json:"failedSteps"`
	SkippedSteps     int            `json:"skippedSteps"`
	TotalAssertions  int            `json:"totalAssertions"`
	PassedAssertions int            `json:"passedAssertions"`
	FailedAssertions int            `json:"failedAssertions"`
	Steps            []StepResult   `json:"steps"`
}

// Run executes suite steps sequentially across collections, propagating captured
// response variables across steps and honoring bail-on-failure.
func Run(
	ctx context.Context,
	sender service.RequestService,
	collections []model.Collection,
	environments []model.Environment,
	settings model.Settings,
	suite Suite,
	opts RunOptions,
) SuiteReport {
	start := time.Now()
	report := SuiteReport{
		SuiteID:   suite.ID,
		SuiteName: suite.Name,
		Outcome:   runner.Passed,
		Steps:     make([]StepResult, 0, len(suite.Steps)),
	}

	colByID := make(map[string]model.Collection, len(collections))
	for _, col := range collections {
		colByID[col.ID] = col
	}

	envID := suite.EnvironmentID
	if strings.TrimSpace(opts.EnvironmentID) != "" {
		envID = opts.EnvironmentID
	}
	var envVars []model.KV
	for _, env := range environments {
		if env.ID == envID {
			envVars = slices.Clone(env.Variables)
			break
		}
	}

	bail := suite.Bail || opts.Bail
	runCtx := ctx
	if suite.UseCookieSession {
		runCtx = request.WithCookieSession(ctx, request.NewCookieSession())
	}

	var captured []model.KV
	stopped := false
	ordinal := 0

	for _, step := range suite.Steps {
		if step.Disabled {
			continue
		}
		ordinal++
		report.TotalSteps++
		sr := StepResult{
			Ordinal:      ordinal,
			StepID:       step.ID,
			Name:         step.Name,
			CollectionID: step.CollectionID,
			RequestID:    step.RequestID,
		}
		if ctx.Err() != nil {
			sr.Outcome = runner.Skipped
			sr.Error = "cancelled"
			report.SkippedSteps++
			report.Outcome = runner.Cancelled
			report.Steps = append(report.Steps, sr)
			continue
		}
		if stopped {
			sr.Outcome = runner.Skipped
			sr.Error = "skipped due to bail on previous failure"
			report.SkippedSteps++
			report.Steps = append(report.Steps, sr)
			continue
		}

		stepStart := time.Now()
		col, ok := colByID[step.CollectionID]
		if !ok {
			sr.Outcome = runner.Failed
			sr.Error = fmt.Sprintf("collection %q not found", step.CollectionID)
			sr.DurationMs = time.Since(stepStart).Milliseconds()
			report.FailedSteps++
			report.Outcome = runner.Failed
			report.Steps = append(report.Steps, sr)
			if bail {
				stopped = true
			}
			continue
		}
		item := model.FindItem(col.Items, step.RequestID)
		if item == nil || item.Type != model.ItemRequest || item.Request == nil {
			sr.Outcome = runner.Failed
			sr.Error = fmt.Sprintf("request %q not found in collection %q", step.RequestID, col.Name)
			sr.DurationMs = time.Since(stepStart).Milliseconds()
			report.FailedSteps++
			report.Outcome = runner.Failed
			report.Steps = append(report.Steps, sr)
			if bail {
				stopped = true
			}
			continue
		}
		req := *item.Request
		if sr.Name == "" {
			sr.Name = req.Name
		}
		sr.Method = string(req.Method)

		vars := make([]model.KV, 0, len(col.Variables)+len(envVars)+len(captured))
		vars = append(vars, col.Variables...)
		vars = append(vars, envVars...)
		vars = append(vars, captured...)

		plan, err := execution.New(execution.Input{
			Request:    req,
			Collection: col,
			Variables:  vars,
			Settings:   settings,
		})
		if err != nil {
			sr.Outcome = runner.Failed
			sr.Error = err.Error()
			sr.DurationMs = time.Since(stepStart).Milliseconds()
			report.FailedSteps++
			report.Outcome = runner.Failed
			report.Steps = append(report.Steps, sr)
			if bail {
				stopped = true
			}
			continue
		}

		res := plan.Run(runCtx, sender)
		sr.DurationMs = time.Since(stepStart).Milliseconds()
		if res.Response != nil {
			sr.StatusCode = res.Response.StatusCode
		}
		for _, a := range res.Tests.Assertions {
			sr.Assertions = append(sr.Assertions, AssertionSummary{
				Name:   a.Name,
				Passed: a.Passed,
				Error:  a.Error,
			})
			report.TotalAssertions++
			if a.Passed {
				report.PassedAssertions++
			} else {
				report.FailedAssertions++
			}
		}

		if ctx.Err() != nil {
			sr.Outcome = runner.Cancelled
			sr.Error = ctx.Err().Error()
			report.Outcome = runner.Cancelled
			report.Steps = append(report.Steps, sr)
			continue
		}

		if res.Failed() {
			sr.Outcome = runner.Failed
			switch {
			case res.Err != nil:
				sr.Error = res.Err.Error()
			case res.Pre.Err != nil:
				sr.Error = "pre-script: " + res.Pre.Err.Error()
			case res.Tests.Err != nil:
				sr.Error = "test-script: " + res.Tests.Err.Error()
			default:
				sr.Error = "assertion failed"
			}
			report.FailedSteps++
			report.Outcome = runner.Failed
			if bail {
				stopped = true
			}
		} else {
			sr.Outcome = runner.Passed
			report.PassedSteps++
			captured = mergeCapturedVars(captured, res.Captures)
		}
		report.Steps = append(report.Steps, sr)
	}

	if ctx.Err() != nil {
		report.Outcome = runner.Cancelled
	}
	report.DurationMs = time.Since(start).Milliseconds()
	return report
}

func mergeCapturedVars(existing, incoming []model.KV) []model.KV {
	out := slices.Clone(existing)
	for _, kv := range incoming {
		idx := slices.IndexFunc(out, func(row model.KV) bool { return row.Key == kv.Key })
		if idx >= 0 {
			out[idx] = kv
		} else {
			out = append(out, kv)
		}
	}
	return out
}

// HeadlessCommand returns a copyable CLI command for running suite via apix-functional.
func HeadlessCommand(suite Suite, dataDir string) string {
	var b strings.Builder
	b.WriteString("apix-functional")
	if strings.TrimSpace(dataDir) != "" {
		b.WriteString(" --data-dir ")
		b.WriteString(strconv.Quote(dataDir))
	}
	b.WriteString(" --suite ")
	b.WriteString(strconv.Quote(suite.ID))
	if suite.EnvironmentID != "" {
		b.WriteString(" --environment ")
		b.WriteString(strconv.Quote(suite.EnvironmentID))
	}
	if suite.Bail {
		b.WriteString(" --bail")
	}
	return b.String()
}
