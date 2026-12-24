// Package execution runs one request without GUI or persistence dependencies.
package execution

import (
	"context"
	"strings"
	"time"

	"github.com/apix/apix/internal/auth"
	"github.com/apix/apix/internal/cookies"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/script"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/vars"
)

// Input is a single send's scope. Variables are already ordered by precedence
// (global followed by collection followed by environment, for example). Collection is needed only
// for inherited auth; Request.ID must identify an actual item in that tree.
type Input struct {
	Request        model.Request
	Collection     model.Collection
	Variables      []model.KV
	Globals        []model.KV
	IterationData  []model.KV
	Iteration      int
	IterationCount int
	CookieJar      *cookies.Store
	ModuleDir      string
	Settings       model.Settings
}

// Plan owns an immutable snapshot with resolved, unexpanded authentication and
// transport options. New must be called before the caller changes its input.
// A plan may be run more than once, including concurrently.
type Plan struct {
	request        model.Request
	values         []model.KV
	globals        []model.KV
	iterationData  []model.KV
	iteration      int
	iterationCount int
	cookieJar      *cookies.Store
	moduleDir      string
	history        model.Request
	settings       model.Settings
	preScripts     []string
	testScripts    []string
}

// New clones the input, resolves inherited authentication by Request.ID, and
// resolves transport options. It never runs scripts, expands values, or sends.
// Missing inheritance context is the only construction failure.
func New(in Input) (*Plan, error) {
	req := in.Request.Clone()
	req.Headers = ResolveHeaders(in.Collection, req.ID, req.Headers)
	cfg, _, err := auth.Resolve(in.Collection, req.ID, req.Auth)
	if err != nil {
		return nil, err
	}
	history := req.Clone()
	history.Auth = cfg
	req.Auth = cfg
	req.Options = req.Options.Resolve(in.Settings)
	pre, tests := inheritedScripts(in.Collection, req.ID)
	if source := strings.TrimSpace(req.PreScript); source != "" {
		pre = append(pre, req.PreScript)
	}
	if source := strings.TrimSpace(req.TestScript); source != "" {
		tests = append([]string{req.TestScript}, tests...)
	}
	return &Plan{
		request:        req,
		values:         append([]model.KV(nil), in.Variables...),
		globals:        append([]model.KV(nil), in.Globals...),
		iterationData:  append([]model.KV(nil), in.IterationData...),
		iteration:      in.Iteration,
		iterationCount: in.IterationCount,
		cookieJar:      in.CookieJar,
		moduleDir:      in.ModuleDir,
		history:        history,
		settings:       in.Settings.Clone(),
		preScripts:     pre,
		testScripts:    tests,
	}, nil
}

// inheritedScripts returns the pre-request and test scripts of the collection
// and every folder containing requestID. Pre-request scripts run outermost
// first; test scripts run nearest-first so an inherited assertion sees the
// most specific scope's outcome.
func inheritedScripts(col model.Collection, requestID string) (pre, tests []string) {
	var folders []model.Item
	findFolderChain(col.Items, requestID, nil, &folders)
	add := func(dst []string, source string) []string {
		if strings.TrimSpace(source) != "" {
			return append(dst, source)
		}
		return dst
	}
	pre = add(pre, col.PreScript)
	for _, folder := range folders {
		pre = add(pre, folder.PreScript)
	}
	for i := len(folders) - 1; i >= 0; i-- {
		tests = add(tests, folders[i].TestScript)
	}
	return pre, add(tests, col.TestScript)
}

// ResolveHeaders preserves repeated values at the nearest enabled scope.
func ResolveHeaders(col model.Collection, requestID string, requestHeaders []model.KV) []model.KV {
	var folders []model.Item
	findFolderChain(col.Items, requestID, nil, &folders)
	merged := append([]model.KV(nil), col.Headers...)
	for _, folder := range folders {
		merged = mergeHeaderScope(merged, folder.Headers)
	}
	return mergeHeaderScope(merged, requestHeaders)
}

func mergeHeaderScope(inherited, own []model.KV) []model.KV {
	if len(inherited) == 0 {
		return append([]model.KV(nil), own...)
	}
	overridden := make(map[string]bool)
	for _, header := range own {
		if !header.Disabled {
			overridden[strings.ToLower(strings.TrimSpace(header.Key))] = true
		}
	}
	merged := inherited[:0]
	for _, header := range inherited {
		if !overridden[strings.ToLower(strings.TrimSpace(header.Key))] {
			merged = append(merged, header)
		}
	}
	return append(merged, own...)
}

func findFolderChain(items []model.Item, id string, chain []model.Item, out *[]model.Item) bool {
	for _, item := range items {
		if item.ID == id {
			*out = chain
			return true
		}
		if item.Type != model.ItemFolder {
			continue
		}
		next := append(append([]model.Item(nil), chain...), item)
		if findFolderChain(item.Items, id, next, out) {
			return true
		}
	}
	return false
}

// HasPreScript reports whether any pre-request script will run, including
// inherited ones, so callers can defer auth validation to Run.
func (p *Plan) HasPreScript() bool { return len(p.preScripts) > 0 }

// Request returns a copy before scripting and expansion, with resolved options.
func (p *Plan) Request() model.Request { return p.request.Clone() }

// Variables returns a copy of the original variable snapshot.
func (p *Plan) Variables() []model.KV { return append([]model.KV(nil), p.values...) }

// ValidateAuth supports immediate GUI feedback for script-free sends. Run
// always validates again after pre-script execution with its runtime variables.
func (p *Plan) ValidateAuth() error { return auth.Validate(vars.Apply(p.request, p.values).Auth) }

// Stage is the last stage entered, including on failure or cancellation.
type Stage string

const (
	StagePre        Stage = "pre"
	StageValidation Stage = "validation"
	StageTransport  Stage = "transport"
	StageTests      Stage = "tests"
	StageComplete   Stage = "complete"
)

// ScriptResult keeps script exceptions/timeouts separate from assertions and
// operational errors. Logs and assertions before an exception are retained.
type ScriptResult struct {
	Logs       []string
	Assertions []script.Result
	Err        error
}

// Result contains runtime data, which can include secrets and must not be
// serialized into reports or history indiscriminately. HistoryRequest is the
// original unexpanded draft with resolved unexpanded auth, without script edits.
// Err is validation, cancellation, or transport failure; script errors live in
// Pre/Tests. HTTP error statuses remain responses with Err == nil.
type Result struct {
	Stage            Stage
	Response         *model.Response
	Err              error
	Pre, Tests       ScriptResult
	TransportStarted bool
	Prepared         model.Request
	Variables        []model.KV
	Captures         []model.KV           `json:"-"`
	EnvMutations     []script.VarMutation `json:"-"`
	GlobalMutations  []script.VarMutation `json:"-"`
	FailedRedirects  []model.RedirectHop  `json:"-"`
	FailedDuration   time.Duration        `json:"-"`
	FailedTimeline   []model.Phase        `json:"-"`
	FailedResponse   *model.Response      `json:"-"`
	HistoryRequest   model.Request
	// SentRequest is the expanded request passed to the transport, after
	// pre-scripts and variable substitution. Nil before expansion.
	SentRequest *model.Request
}

// Failed reports operational/script failures and failed assertions. HTTP status
// alone does not fail execution; use a response assertion to require a status.
func (r Result) Failed() bool {
	if r.Err != nil || r.Pre.Err != nil || r.Tests.Err != nil {
		return true
	}
	for _, assertion := range r.Tests.Assertions {
		if !assertion.Passed {
			return true
		}
	}
	return false
}

// Run executes pre-script, one variable expansion, auth validation, transport,
// then response tests. Pre-script failure aborts transport. Cancellation is
// checked between stages; running scripts remain bounded by DefaultTimeout.
// The service receives the expanded request and nil variables, preventing a
// second substitution of placeholders that occur inside variable values.
// Neither the engine nor scripts persist changes to inputs or variables.
func (p *Plan) Run(ctx context.Context, svc service.RequestService) Result {
	r := Result{Stage: StagePre, Prepared: p.Request(), Variables: p.Variables(), HistoryRequest: p.history.Clone()}
	// pm.sendRequest uses the same service, transport and send context as the
	// main request, so proxy, persistent cookies and client certificates apply.
	subRequest := func(subCtx context.Context, req model.Request) (model.Response, error) {
		req.Options = req.Options.Resolve(p.settings)
		return svc.Send(subCtx, req, nil)
	}
	if r.Err = ctx.Err(); r.Err != nil {
		return r
	}
	for _, source := range p.preScripts {
		if r.Err = ctx.Err(); r.Err != nil {
			return r
		}
		preOut := script.RunPreWithOptions(source, &r.Prepared, r.Variables, 0, script.RunOptions{
			Context:        ctx,
			EventName:      "prerequest",
			Globals:        p.globals,
			IterationData:  p.iterationData,
			Iteration:      p.iteration,
			IterationCount: p.iterationCount,
			CookieJar:      p.cookieJar,
			ModuleDir:      p.moduleDir,
			SendRequest:    subRequest,
		})
		r.Variables, r.Pre.Logs, r.Pre.Err = preOut.Vars, append(r.Pre.Logs, preOut.Logs...), preOut.Err
		r.EnvMutations = append(r.EnvMutations, preOut.EnvMutations...)
		r.GlobalMutations = append(r.GlobalMutations, preOut.GlobalMutations...)
		if r.Pre.Err != nil {
			r.Err = ctx.Err()
			return r
		}
	}
	if r.Err = ctx.Err(); r.Err != nil || r.Pre.Err != nil {
		return r
	}
	r.Stage = StageValidation
	expanded := ExpandRequest(r.Prepared, p.settings, r.Variables)
	sent := expanded.Clone()
	r.SentRequest = &sent
	if r.Err = auth.Validate(expanded.Auth); r.Err != nil {
		return r
	}
	if r.Err = ctx.Err(); r.Err != nil {
		return r
	}
	r.Stage, r.TransportStarted = StageTransport, true
	resp, err := svc.Send(ctx, expanded, nil)
	r.Err = err
	if ctx.Err() != nil {
		r.Err = ctx.Err()
	}
	if r.Err != nil {
		r.FailedRedirects = resp.Redirects
		r.FailedDuration, r.FailedTimeline = resp.Duration, resp.Timeline
		r.FailedResponse = &resp
		return r
	}
	r.Response = &resp
	r.Stage = StageTests
	for _, source := range p.testScripts {
		if r.Err = ctx.Err(); r.Err != nil {
			return r
		}
		testOut := script.RunTestsWithOptions(source, expanded, resp, r.Variables, 0, script.RunOptions{
			Context:        ctx,
			EventName:      "test",
			Globals:        p.globals,
			IterationData:  p.iterationData,
			Iteration:      p.iteration,
			IterationCount: p.iterationCount,
			CookieJar:      p.cookieJar,
			ModuleDir:      p.moduleDir,
			SendRequest:    subRequest,
		})
		r.Tests.Assertions = append(r.Tests.Assertions, testOut.Results...)
		r.Tests.Logs = append(r.Tests.Logs, testOut.Logs...)
		r.Captures = append(r.Captures, testOut.Captures...)
		r.Tests.Err = testOut.Err
		r.EnvMutations = append(r.EnvMutations, testOut.EnvMutations...)
		r.GlobalMutations = append(r.GlobalMutations, testOut.GlobalMutations...)
		if r.Tests.Err != nil {
			r.Err = ctx.Err()
			return r
		}
	}
	if r.Err = ctx.Err(); r.Err != nil {
		return r
	}
	r.Stage = StageComplete
	return r
}
