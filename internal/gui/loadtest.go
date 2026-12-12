package gui

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/loadtest"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type loadtestState struct {
	loaded        bool
	plans         []loadtest.Plan
	selected      int
	concurrency   string
	durationMs    string
	iterations    string
	byIterations  bool
	execMode      string
	grace         string
	rampUpMs      string
	stairSteps    string
	stairHoldMs   string
	spikeBase     string
	spikePeak     string
	spikeAtMs     string
	spikeDurMs    string
	workersInput  string
	syncedPlanID  string
	planPick      string
	focus         string
	stepFocus     int
	stepSyncID    string
	groupFocus    int
	stepTab       int
	thinkEdit     string
	extName       string
	extSource     string
	extKind       loadtest.ExtractorKind
	spikeDown     string
	resultTab     int
	trendOn       bool
	efficient     bool
	reportLive    bool
	resultQuery   string
	remote        bool
	confirmDelete bool
	paramTable    kvTableState
	headerTable   kvTableState
	progress      *loadtestProgress
	progressWake  *ui.EffectState[struct{}, int]
	progressSeq   int
	runJob        *loadtestRunWork
	runEffect     *ui.EffectState[loadtest.Report, *loadtestRunWork]
	exportJob     *loadtestExportWork
	exportEffect  *ui.EffectState[struct{}, *loadtestExportWork]
	report        *loadtest.Report
	lastErr       string
	formErr       string
	runFailed     bool
	stopRun       context.CancelFunc
}

type loadtestRunWork struct {
	plan     loadtest.Plan
	workers  []string
	sender   service.RequestService
	stop     context.Context
	progress *loadtestProgress
}

// loadtestProgress carries the latest sample snapshot from the run goroutine
// back to the UI thread.
type loadtestProgress struct {
	mu     sync.Mutex
	report loadtest.Report
	ready  chan struct{}
}

func (p *loadtestProgress) publish(rep loadtest.Report) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.report = rep
	p.mu.Unlock()
	select {
	case p.ready <- struct{}{}:
	default:
	}
}

func (a *App) loadtestProgressBox() *loadtestProgress {
	if a.loadtest.progress == nil {
		a.loadtest.progress = &loadtestProgress{ready: make(chan struct{}, 1)}
	}
	return a.loadtest.progress
}

type loadtestExportWork struct {
	path   string
	format string
	report loadtest.Report
}

func (a *App) ensureLoadTestPlans() {
	s := &a.loadtest
	if s.loaded {
		return
	}
	s.loaded = true
	s.trendOn = true
	s.efficient = true
	s.reportLive = true
	if plans, err := loadtest.LoadConfig(""); err == nil && len(plans) > 0 {
		s.plans = plans
	}
	if len(s.plans) == 0 {
		p := loadtest.DefaultPlan(a.S.P3.LoadTestTitle + " 1")
		p.Steps[0].Request.URL = "http://127.0.0.1:8080/health"
		s.plans = []loadtest.Plan{p}
	}
	for i := range s.plans {
		ensureLoadTestGroups(&s.plans[i], a.S.P3.LoadTestThreadGroup)
	}
	s.syncFieldsFromSelected()
}

func ensureLoadTestGroups(p *loadtest.Plan, groupName string) {
	if len(p.ThreadGroups) == 0 {
		g := p.ThreadGroup
		g.Enabled = true
		if g.Name == "" {
			g.Name = groupName
		}
		if g.ID == "" {
			g.ID = storage.NewID()
		}
		if len(g.Steps) == 0 {
			g.Steps = p.Steps
		}
		p.ThreadGroups = []loadtest.ThreadGroup{g}
	}
	for i := range p.ThreadGroups {
		if p.ThreadGroups[i].Name == "" {
			p.ThreadGroups[i].Name = groupName
		}
		if p.ThreadGroups[i].ID == "" {
			p.ThreadGroups[i].ID = storage.NewID()
		}
	}
	if len(p.ThreadGroups) == 1 && len(p.ThreadGroups[0].Steps) == 0 && len(p.Steps) > 0 {
		p.ThreadGroups[0].Steps = p.Steps
	}
	if len(p.ThreadGroups) > 0 {
		p.Steps = p.ThreadGroups[0].Steps
	}
}

func (s *loadtestState) currentPlan() *loadtest.Plan {
	if len(s.plans) == 0 {
		return nil
	}
	if s.selected < 0 || s.selected >= len(s.plans) {
		s.selected = 0
	}
	return &s.plans[s.selected]
}

func (s *loadtestState) selectedGroup(p *loadtest.Plan) *loadtest.ThreadGroup {
	if p == nil || len(p.ThreadGroups) == 0 {
		return nil
	}
	if s.groupFocus < 0 || s.groupFocus >= len(p.ThreadGroups) {
		s.groupFocus = 0
	}
	return &p.ThreadGroups[s.groupFocus]
}

func (s *loadtestState) syncFieldsFromSelected() {
	p := s.currentPlan()
	tg := s.selectedGroup(p)
	if p == nil || tg == nil {
		return
	}
	key := p.ID + "/" + tg.ID + "/" + string(tg.Mode)
	if s.syncedPlanID == key {
		return
	}
	s.syncedPlanID = key
	s.planPick = p.Name
	if s.focus == "" {
		s.focus = "group"
	}
	start := tg.Concurrency
	end := tg.Concurrency
	switch tg.Mode {
	case loadtest.ModeRampUp:
		start = tg.RampStart
		if start <= 0 {
			start = tg.SpikeBase
		}
	case loadtest.ModeStairs:
		start = tg.StairStart
		if start <= 0 {
			start = tg.SpikeBase
		}
	case loadtest.ModeSpike:
		start = tg.SpikeBase
		end = tg.SpikePeak
	}
	if start < 1 {
		start = 1
	}
	if end < 1 {
		end = 1
	}
	s.concurrency = strconv.Itoa(start)
	s.spikeBase = strconv.Itoa(max(1, tg.SpikeBase))
	s.spikePeak = strconv.Itoa(end)
	s.byIterations = tg.Mode == "" || tg.Mode == loadtest.ModeFixed && tg.DurationMs == 0
	s.execMode = "time"
	if s.byIterations {
		s.execMode = "count"
	}
	s.durationMs = ""
	if tg.DurationMs > 0 {
		s.durationMs = strconv.Itoa(loadtestMillisToSeconds(tg.DurationMs))
	} else if tg.Mode != "" && tg.Mode != loadtest.ModeFixed {
		s.durationMs = "60"
	}
	loops := tg.Iterations
	if loops < 1 {
		loops = 1
	}
	s.iterations = strconv.Itoa(loops)
	s.grace = strconv.Itoa(loadtestMillisToSeconds(tg.GraceMs))
	s.rampUpMs = strconv.Itoa(loadtestMillisToSeconds(tg.RampUpMs))
	if tg.RampUpMs == 0 {
		s.rampUpMs = "30"
	}
	steps := tg.StairSteps
	if steps < 1 {
		steps = 1
	}
	s.stairSteps = strconv.Itoa(steps)
	s.stairHoldMs = strconv.Itoa(loadtestMillisToSeconds(tg.StairHoldMs))
	if tg.StairHoldMs == 0 {
		s.stairHoldMs = "10"
	}
	s.spikeAtMs = strconv.Itoa(loadtestMillisToSeconds(tg.SpikeAtMs))
	if tg.SpikeAtMs == 0 {
		s.spikeAtMs = "10"
	}
	s.spikeDurMs = strconv.Itoa(loadtestMillisToSeconds(tg.SpikeDurationMs))
	s.spikeDown = strconv.Itoa(loadtestMillisToSeconds(tg.SpikeRampDownMs))
}

func loadtestMillisToSeconds(ms int) int {
	if ms <= 0 {
		return 0
	}
	return ms / 1000
}

func (a *App) loadTestParameters(tg loadtest.ThreadGroup) (loadtest.ThreadGroup, error) {
	s, l := &a.loadtest, a.S.P3
	if s.execMode == "count" {
		s.byIterations = true
	} else if s.execMode == "time" {
		s.byIterations = false
	}
	if tg.Mode == "" {
		tg.Mode = loadtest.ModeFixed
	}
	if !slices.Contains(loadtest.LoadModes, tg.Mode) {
		return tg, fmt.Errorf("%s", l.LoadTestBadMode)
	}
	parse := func(text, label string, min int, milliseconds bool) (int, error) {
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || n < min || (milliseconds && int64(n) > math.MaxInt64/int64(time.Millisecond)) {
			return 0, fmt.Errorf(l.LoadTestBadNumber, label, min)
		}
		if milliseconds {
			n *= 1000
		}
		return n, nil
	}
	grace, err := parse(s.grace, l.LoadTestGrace, 0, true)
	if err != nil {
		return tg, err
	}
	tg.GraceMs = grace
	switch tg.Mode {
	case loadtest.ModeRampUp:
		start, err := parse(s.concurrency, l.LoadTestStartUsers, 1, false)
		if err != nil {
			return tg, err
		}
		end, err := parse(s.spikePeak, l.LoadTestSpikePeak, 1, false)
		if err != nil {
			return tg, err
		}
		if end < start {
			return tg, fmt.Errorf("%s", l.LoadTestBadSpike)
		}
		ramp, err := parse(s.rampUpMs, l.LoadTestRampUpMs, 1, true)
		if err != nil {
			return tg, err
		}
		dur, err := parse(s.durationMs, l.LoadTestDurationMs, 1, true)
		if err != nil {
			return tg, err
		}
		tg.RampStart, tg.SpikeBase, tg.Concurrency = start, start, end
		tg.RampUpMs, tg.DurationMs, tg.Iterations = ramp, dur, 0
		return tg, nil
	case loadtest.ModeStairs:
		start, err := parse(s.concurrency, l.LoadTestStartUsers, 1, false)
		if err != nil {
			return tg, err
		}
		end, err := parse(s.spikePeak, l.LoadTestSpikePeak, 1, false)
		if err != nil {
			return tg, err
		}
		if end < start {
			return tg, fmt.Errorf("%s", l.LoadTestBadSpike)
		}
		step, err := parse(s.stairSteps, l.LoadTestStairSteps, 1, false)
		if err != nil {
			return tg, err
		}
		hold, err := parse(s.stairHoldMs, l.LoadTestStairHoldMs, 1, true)
		if err != nil {
			return tg, err
		}
		dur, err := parse(s.durationMs, l.LoadTestDurationMs, 1, true)
		if err != nil {
			return tg, err
		}
		tg.StairStart, tg.SpikeBase, tg.Concurrency = start, start, end
		tg.StairSteps, tg.StairHoldMs = step, hold
		tg.DurationMs, tg.Iterations = dur, 0
		return tg, nil
	case loadtest.ModeSpike:
		base, err := parse(s.spikeBase, l.LoadTestSpikeBase, 1, false)
		if err != nil {
			return tg, err
		}
		peak, err := parse(s.spikePeak, l.LoadTestSpikePeak, 1, false)
		if err != nil {
			return tg, err
		}
		if peak < base {
			return tg, fmt.Errorf("%s", l.LoadTestBadSpike)
		}
		up, err := parse(s.spikeAtMs, l.LoadTestSpikeAtMs, 1, true)
		if err != nil {
			return tg, err
		}
		hold, err := parse(s.spikeDurMs, l.LoadTestSpikeDurMs, 0, true)
		if err != nil {
			return tg, err
		}
		down, err := parse(s.spikeDown, l.LoadTestSpikeDown, 0, true)
		if err != nil {
			return tg, err
		}
		dur, err := parse(s.durationMs, l.LoadTestDurationMs, 1, true)
		if err != nil {
			return tg, err
		}
		tg.SpikeBase, tg.SpikePeak, tg.Concurrency = base, peak, peak
		tg.SpikeAtMs, tg.SpikeDurationMs, tg.SpikeRampDownMs = up, hold, down
		tg.DurationMs, tg.Iterations = dur, 0
		return tg, nil
	default:
		users, err := parse(s.concurrency, l.LoadTestConcurrency, 1, false)
		if err != nil {
			return tg, err
		}
		tg.Concurrency = users
		if s.byIterations {
			n, err := parse(s.iterations, l.LoadTestIterations, 1, false)
			if err != nil {
				return tg, err
			}
			tg.Iterations = n
			tg.DurationMs = 0
			return tg, nil
		}
		n, err := parse(s.durationMs, l.LoadTestDurationMs, 1, true)
		if err != nil {
			return tg, err
		}
		tg.DurationMs = n
		tg.Iterations = 0
		return tg, nil
	}
}

func (a *App) commitLoadTestForm() error {
	s := &a.loadtest
	p := s.currentPlan()
	g := s.selectedGroup(p)
	if p == nil || g == nil {
		return nil
	}
	s.syncStepEditor(p)
	parsed, err := a.loadTestParameters(*g)
	if err != nil {
		return err
	}
	parsed.ID, parsed.Name, parsed.Enabled, parsed.Steps = g.ID, g.Name, g.Enabled, g.Steps
	p.ThreadGroups[s.groupFocus] = parsed
	mirrorLoadTestLegacy(p)
	return nil
}

func mirrorLoadTestLegacy(p *loadtest.Plan) {
	if p == nil || len(p.ThreadGroups) == 0 {
		return
	}
	g := p.ThreadGroups[0]
	steps := g.Steps
	g.Steps = nil
	p.ThreadGroup = g
	p.Steps = steps
}

func (a *App) startLoadTest(p *loadtest.Plan) error {
	s, l := &a.loadtest, a.S.P3
	if err := a.commitLoadTestForm(); err != nil {
		return err
	}
	enabled := 0
	for _, g := range p.ThreadGroups {
		if g.Enabled {
			enabled++
		}
	}
	if enabled == 0 {
		return fmt.Errorf("%s", l.LoadTestNoEnabled)
	}
	plan := p.Clone()
	plan.Efficient = s.efficient
	for gi := range plan.ThreadGroups {
		if !plan.ThreadGroups[gi].Enabled {
			continue
		}
		for i := range plan.ThreadGroups[gi].Steps {
			step := &plan.ThreadGroups[gi].Steps[i]
			raw := strings.TrimSpace(step.Request.URL)
			step.Request.URL = raw
			if strings.Contains(raw, "{{") && strings.Contains(raw, "}}") {
				continue
			}
			if !strings.Contains(raw, "://") {
				raw = "http://" + raw
			}
			u, err := url.Parse(raw)
			if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
				return fmt.Errorf(l.LoadTestBadTarget, i+1)
			}
			step.Request.URL = raw
		}
	}
	if err := plan.Validate(); err != nil {
		return err
	}
	var workers []string
	if !s.remote {
		s.workersInput = ""
	}
	for i, entry := range strings.Split(s.workersInput, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		u, err := url.Parse(entry)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return fmt.Errorf(l.LoadTestBadWorker, i+1)
		}
		workers = append(workers, strings.TrimRight(entry, "/"))
	}
	p.ThreadGroup = plan.ThreadGroup
	stop, cancel := context.WithCancel(context.Background())
	s.stopRun = cancel
	s.report, s.runFailed = nil, false
	s.runJob = &loadtestRunWork{plan: plan, workers: workers, sender: a.Svc.Requests, stop: stop, progress: a.loadtestProgressBox()}
	return nil
}

func (a *App) declareLoadTest(c ui.C) {
	s := &a.loadtest
	box := a.loadtestProgressBox()
	if s.progressWake == nil {
		s.progressWake = ui.NewEffect[struct{}, int](func(ctx context.Context) (struct{}, error) {
			select {
			case <-ctx.Done():
				return struct{}{}, ctx.Err()
			case <-box.ready:
				return struct{}{}, nil
			}
		})
	}
	if s.runJob != nil {
		if s.runEffect == nil {
			s.runEffect = ui.NewEffectKeyed(runLoadTestWork).Sequential()
		}
		ui.Effect(c.Key("loadtest-run"), s.runEffect, s.runJob)
		if rep, err, ok := s.runEffect.Take(); ok {
			if s.stopRun != nil {
				s.stopRun()
				s.stopRun = nil
			}
			s.runJob = nil
			s.runFailed = err != nil
			if err != nil {
				s.lastErr = err.Error()
			} else {
				s.lastErr = ""
				r := rep
				s.report = &r
			}
		}
	}
	if _, _, ok := s.progressWake.Take(); ok {
		if s.runJob != nil {
			box.mu.Lock()
			rep := box.report
			box.mu.Unlock()
			s.report = &rep
		}
		s.progressSeq++
	}
	ui.Effect(c.Key("loadtest-progress"), s.progressWake, s.progressSeq)
	if s.exportJob != nil {
		if s.exportEffect == nil {
			s.exportEffect = ui.NewEffectKeyed(exportLoadTestWork).Sequential()
		}
		ui.Effect(c.Key("loadtest-export"), s.exportEffect, s.exportJob)
		if _, err, ok := s.exportEffect.Take(); ok {
			s.exportJob = nil
			if err != nil {
				a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
			} else {
				a.Toast(a.S.P3.LoadTestExported, "", ui.ToastSuccess)
			}
		}
	}
}

func runLoadTestWork(ctx context.Context, work *loadtestRunWork) (loadtest.Report, error) {
	if len(work.workers) > 0 {
		master := loadtest.NewMasterCoordinator(nil)
		for _, w := range work.workers {
			master.Register(w)
		}
		return master.ExecuteWithStop(ctx, work.plan, work.stop)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	unregister := context.AfterFunc(work.stop, cancel)
	defer unregister()
	if work.stop.Err() != nil {
		cancel()
	}
	var onProgress func(loadtest.Report)
	if work.progress != nil {
		onProgress = work.progress.publish
	}
	return loadtest.Run(runCtx, work.plan, loadtest.RunOptions{
		Sender:        work.sender,
		OnProgress:    onProgress,
		ProgressEvery: 300 * time.Millisecond,
	})
}

func exportLoadTestWork(ctx context.Context, work *loadtestExportWork) (struct{}, error) {
	if err := ctx.Err(); err != nil {
		return struct{}{}, err
	}
	var buf bytes.Buffer
	var err error
	if work.format == "csv" {
		err = loadtest.ExportCSV(&buf, work.report)
	} else {
		err = loadtest.ExportJSON(&buf, work.report)
	}
	if err != nil {
		return struct{}{}, err
	}
	return struct{}{}, storage.WriteFileAtomic(work.path, buf.Bytes())
}

func (a *App) loadtestModeLabel(mode loadtest.LoadMode) string {
	l := a.S.P3
	switch mode {
	case loadtest.ModeRampUp:
		return l.LoadTestModeRampUp
	case loadtest.ModeStairs:
		return l.LoadTestModeStairs
	case loadtest.ModeSpike:
		return l.LoadTestModeSpike
	default:
		return l.LoadTestModeFixed
	}
}

func (s *loadtestState) syncStepEditor(p *loadtest.Plan) {
	g := s.selectedGroup(p)
	if s.focus != "step" || g == nil || s.stepFocus < 0 || s.stepFocus >= len(g.Steps) {
		return
	}
	step := &g.Steps[s.stepFocus]
	if s.stepSyncID != step.ID {
		s.stepSyncID = step.ID
		s.paramTable = kvTableState{}
		s.headerTable = kvTableState{}
		s.thinkEdit = strconv.Itoa(step.ThinkTimeMs)
		s.extName, s.extSource, s.extKind = "", "", loadtest.ExtractJSON
		if len(step.Extractors) > 0 {
			s.extName = step.Extractors[0].Name
			s.extSource = step.Extractors[0].Source
			s.extKind = step.Extractors[0].Kind
		}
		return
	}
	if n, err := strconv.Atoi(strings.TrimSpace(s.thinkEdit)); err == nil && n >= 0 {
		step.ThinkTimeMs = n
	}
	if strings.TrimSpace(s.extName) == "" && strings.TrimSpace(s.extSource) == "" {
		step.Extractors = nil
		return
	}
	if s.extKind == "" {
		s.extKind = loadtest.ExtractJSON
	}
	step.Extractors = []loadtest.Extractor{{Name: s.extName, Kind: s.extKind, Source: s.extSource}}
}

func (a *App) loadtestSelectPlan(name string) {
	s := &a.loadtest
	for i, p := range s.plans {
		if p.Name == name && i != s.selected {
			if err := a.commitLoadTestForm(); err != nil {
				s.lastErr = err.Error()
				if cur := s.currentPlan(); cur != nil {
					s.planPick = cur.Name
				}
				return
			}
			s.selected = i
			s.syncedPlanID = ""
			s.stepSyncID = ""
			s.focus = "group"
			s.groupFocus = 0
			s.syncFieldsFromSelected()
			return
		}
	}
}

func (a *App) loadtestPage(c ui.C) {
	c = c.Key("loadtest-page")
	a.ensureLoadTestPlans()
	s := &a.loadtest
	s.syncFieldsFromSelected()
	p := s.currentPlan()
	if p == nil {
		return
	}
	if s.planPick != "" && s.planPick != p.Name {
		a.loadtestSelectPlan(s.planPick)
		p = s.currentPlan()
	}
	if p == nil {
		return
	}
	s.planPick = p.Name
	if err := a.commitLoadTestForm(); err != nil {
		s.formErr = err.Error()
	} else {
		s.formErr = ""
	}

	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
		a.loadtestToolbar(c, p)
		ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).FillWidth().Children(func() {
			a.loadtestTree(c, p)
			ui.Divider(c).Vertical()
			ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Children(func() {
				ui.Column(c).Grow(1).MinHeight(0).FillWidth().Clip().Children(func() {
					a.loadtestProperty(c, p)
				})
				ui.Divider(c)
				ui.Column(c).Grow(1).MinHeight(0).FillWidth().Clip().Children(func() {
					a.loadtestResults(c)
				})
			})
		})
	})
	a.loadtestDeleteDialog(c)
}

func (a *App) loadtestDeleteDialog(c ui.C) {
	s, l := &a.loadtest, a.S.P3
	name := ""
	if p := s.currentPlan(); p != nil {
		name = p.Name
	}
	ui.Modal(c, &s.confirmDelete, l.LoadTestDeletePlan, func() {
		ui.Wrap(c, fmt.Sprintf(l.LoadTestDeleteConfirm, name)).FillWidth()
	}, func() {
		if ui.Button(c, a.S.Common.Cancel).Outline().Clicked() {
			s.confirmDelete = false
		}
		if ui.Button(c, l.LoadTestDeleteConfirmAction).Destructive().Clicked() {
			c.After(func() {
				s.confirmDelete = false
				a.deleteLoadTestPlan()
			})
		}
	})
}

func (a *App) loadtestToolbar(c ui.C, p *loadtest.Plan) {
	s, theme, l := &a.loadtest, c.Theme(), a.S.P3
	busy := s.runJob != nil
	names := make([]string, len(s.plans))
	for i := range s.plans {
		names[i] = s.plans[i].Name
	}
	ui.Column(c).FillWidth().Shrink(0).Background(theme.Card).Children(func() {
		ui.Row(c).FillWidth().Pad(Space2).Gap(Space2).Items(ui.Center).Children(func() {
			run := ui.Button(c, l.LoadTestRun).Icon(icons.Play).Tooltip(l.LoadTestRun).Disabled(busy)
			if run.Clicked() {
				c.After(func() {
					if err := a.startLoadTest(p); err != nil {
						s.lastErr = err.Error()
					} else {
						s.lastErr = ""
					}
				})
			}
			if ui.Button(c, l.LoadTestStop).Icon(icons.Square).Outline().Tooltip(l.LoadTestStop).Disabled(!busy).Clicked() {
				c.After(func() {
					if s.stopRun != nil {
						s.stopRun()
					}
				})
			}
			if ui.Button(c, l.LoadTestSavePlan).Icon(icons.Save).Outline().Tooltip(l.LoadTestSavePlan).Clicked() {
				c.After(func() { a.saveLoadTestPlans() })
			}
			ui.Select(c, &s.planPick, names, func(name string) string { return name }).Label(l.LoadTestTree).Width(Space6 * 8)
			if ui.Button(c, l.LoadTestNewPlan).Icon(icons.Plus).IconOnly().Outline().Tooltip(l.LoadTestNewPlan).Clicked() {
				c.After(func() { a.addLoadTestPlan() })
			}
			if ui.Button(c, l.LoadTestDuplicate).Icon(icons.Copy).IconOnly().Outline().Tooltip(l.LoadTestDuplicate).Clicked() {
				c.After(func() { a.duplicateLoadTestPlan() })
			}
			if ui.Button(c, l.LoadTestRename).Icon(icons.Pencil).IconOnly().Outline().Tooltip(l.LoadTestRename).Clicked() {
				c.After(func() { s.focus = "plan" })
			}
			if ui.Button(c, l.LoadTestDeletePlan).Icon(icons.Trash2).IconOnly().Outline().Tooltip(l.LoadTestDeletePlan).Disabled(len(s.plans) < 2).Clicked() {
				c.After(func() { s.confirmDelete = true })
			}
			ui.Text(c, l.LoadTestRemote).FontSize(theme.Metrics.FontSizeS)
			if settingsSwitch(c, &s.remote, l.LoadTestRemote).Changed() && !s.remote {
				s.workersInput = ""
			}
			if busy {
				active, total := 0, p.DispatchConcurrency()
				if s.report != nil {
					active = s.report.ActiveVUs
					totalReqs := s.report.Metrics.TotalRequests
					ui.Text(c, fmt.Sprintf("%s %d/%d", l.LoadTestUsersNow, active, total)).Bold()
					ui.Text(c, fmt.Sprintf("%s %d", l.LoadTestRequestsNow, totalReqs)).Bold()
				}
				ui.Spinner(c)
				ui.Text(c, l.LoadTestRunning).Muted()
			}
		})
		if s.remote {
			ui.Row(c).FillWidth().PadX(Space2).PadBottom(Space1).Gap(Space2).Items(ui.Center).Children(func() {
				ui.TextField(c, &s.workersInput, l.LoadTestWorkers, l.LoadTestWorkersHint).Width(Space6 * 14)
			})
		}
		if msg := s.formErr; msg == "" {
			msg = s.lastErr
			if msg != "" {
				ui.Wrap(c, msg).FillWidth().PadX(Space3).PadBottom(Space1).Color(theme.Danger)
			}
		} else {
			ui.Wrap(c, msg).FillWidth().PadX(Space3).PadBottom(Space1).Color(theme.Danger)
		}
	})
}

func (a *App) loadtestTree(c ui.C, p *loadtest.Plan) {
	s := &a.loadtest
	ui.Column(c).Width(Space6 * 11).Shrink(0).FillHeight().Background(a.palette.Sidebar).Children(func() {
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().FillHeight().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Children(func() {
				a.loadtestTreeRow(c.Key("plan"), "plan", 0, 0, p.Name, icons.Folder, s.focus == "plan", p)
				for i := range p.ThreadGroups {
					g := &p.ThreadGroups[i]
					selected := (s.focus == "group" || s.focus == "") && s.groupFocus == i
					a.loadtestTreeRow(c.Key(g.ID), "group", i, i, g.Name, icons.User, selected, p)
					for j := range g.Steps {
						step := g.Steps[j]
						label := string(step.Request.Method) + " " + step.Name
						stepSelected := s.focus == "step" && s.groupFocus == i && s.stepFocus == j
						a.loadtestTreeRow(c.Key(g.ID+"/"+step.ID), "step", i, j, label, gfx.Icon{}, stepSelected, p)
					}
				}
			})
		})
	})
}

func (a *App) loadtestTreeRow(c ui.C, kind string, groupIndex, index int, label string, icon gfx.Icon, selected bool, p *loadtest.Plan) {
	s, theme, l := &a.loadtest, c.Theme(), a.S.P3
	bg, fg := ui.Color{}, theme.Foreground
	pad := Space2
	if kind == "group" {
		pad = Space4
	}
	if kind == "step" {
		pad = Space6
	}
	if selected {
		bg = a.palette.RailActive
		fg = theme.Primary
	}
	row := ui.Row(c).FillWidth().Height(theme.Metrics.ControlHeight).PadLeft(pad).PadRight(Space2).Items(ui.Center).
		Radius(theme.Metrics.RadiusControl).Background(bg).
		HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).
		Hover(ui.Look{}.Background(theme.Hover)).Children(func() {
		if kind == "group" {
			ui.Checkbox(c, &p.ThreadGroups[groupIndex].Enabled, "")
		}
		if kind == "step" {
			method, name, _ := strings.Cut(label, " ")
			ui.Text(c, method).Color(a.palette.MethodColor(model.Method(method))).FontSize(theme.Metrics.FontSizeS).Bold()
			ui.Text(c, name).PadLeft(Space1).Grow(1).Ellipsis().Color(fg)
			return
		}
		if icon.ViewBox != 0 {
			ui.Icon(c, icon).Size(Space4, Space4).Color(fg)
		}
		ui.Text(c, label).PadLeft(Space1).Grow(1).Ellipsis().Color(fg)
	})
	if row.Clicked() {
		c.After(func() { a.loadtestChooseNode(kind, groupIndex, index) })
	}
	ui.ContextMenu(c, row, func(menu *ui.MenuItems) {
		switch kind {
		case "plan":
			if menu.Item(l.LoadTestAddGroup).Icon(icons.Plus).Clicked() {
				c.After(func() { a.addLoadTestGroup() })
			}
			if menu.Item(l.LoadTestAddStep).Icon(icons.Plus).Clicked() {
				c.After(func() { a.addLoadTestStep() })
			}
			if menu.Item(l.LoadTestRename).Icon(icons.Pencil).Clicked() {
				c.After(func() { s.focus = "plan" })
			}
			if menu.Item(l.LoadTestDeletePlan).Icon(icons.Trash2).Disabled(len(s.plans) < 2).Clicked() {
				c.After(func() { s.confirmDelete = true })
			}
		case "group":
			if menu.Item(l.LoadTestAddStep).Icon(icons.Plus).Clicked() {
				c.After(func() {
					a.loadtestChooseNode("group", groupIndex, groupIndex)
					a.addLoadTestStep()
				})
			}
			if menu.Item(l.LoadTestImportTab).Icon(icons.Copy).Clicked() {
				c.After(func() {
					a.loadtestChooseNode("group", groupIndex, groupIndex)
					a.importActiveRequestStep()
				})
			}
			if menu.Item(l.LoadTestRename).Icon(icons.Pencil).Clicked() {
				c.After(func() { a.loadtestChooseNode("group", groupIndex, groupIndex) })
			}
			if menu.Item(l.LoadTestDeleteNode).Icon(icons.Trash2).Disabled(len(p.ThreadGroups) < 2).Clicked() {
				c.After(func() { a.deleteLoadTestGroup(groupIndex) })
			}
		default:
			if menu.Item(l.LoadTestRename).Icon(icons.Pencil).Clicked() {
				c.After(func() { a.loadtestChooseNode("step", groupIndex, index) })
			}
			if menu.Item(l.LoadTestDeleteNode).Icon(icons.Trash2).Clicked() {
				c.After(func() {
					a.loadtestChooseNode("group", groupIndex, groupIndex)
					a.deleteLoadTestStep(index)
				})
			}
		}
	})
}

func (a *App) loadtestChooseNode(kind string, groupIndex, index int) {
	s := &a.loadtest
	if err := a.commitLoadTestForm(); err != nil {
		s.lastErr = err.Error()
		return
	}
	switch kind {
	case "group":
		if s.groupFocus != groupIndex {
			s.groupFocus = groupIndex
			s.syncedPlanID = ""
		}
		s.focus = "group"
	case "step":
		if s.groupFocus != groupIndex {
			s.groupFocus = groupIndex
			s.syncedPlanID = ""
		}
		p := s.currentPlan()
		g := s.selectedGroup(p)
		if g == nil || index < 0 || index >= len(g.Steps) {
			return
		}
		if s.stepFocus != index || s.focus != "step" {
			s.stepFocus = index
			s.stepSyncID = ""
		}
		s.focus = "step"
	default:
		s.focus = "plan"
	}
	s.syncFieldsFromSelected()
}

func (a *App) loadtestProperty(c ui.C, p *loadtest.Plan) {
	s, theme, l := &a.loadtest, c.Theme(), a.S.P3
	g := s.selectedGroup(p)
	switch s.focus {
	case "plan":
		ui.Column(c).FillWidth().FillHeight().Pad(Space3).Gap(Space2).Children(func() {
			ui.Text(c, l.LoadTestPlanName).FontSize(theme.Metrics.FontSizeS).Muted()
			ui.TextField(c, &p.Name, l.LoadTestPlanName, l.LoadTestPlanName).FillWidth()
		})
	case "step":
		ui.Scroll(c).Grow(1).FillWidth().FillHeight().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Pad(Space3).Gap(Space2).Children(func() {
				a.loadtestStepProperty(c, p)
			})
		})
	default:
		if g == nil {
			return
		}
		ui.Row(c).FillWidth().Grow(1).MinHeight(0).FillHeight().Gap(Space4).Pad(Space3).Items(ui.Start).Children(func() {
			ui.Scroll(c).Width(Space6 * 18).Shrink(0).MinHeight(0).FillHeight().Scrollbars().Children(func() {
				ui.Column(c).FillWidth().Gap(Space2).Children(func() {
					ui.TextField(c, &g.Name, l.LoadTestGroupName, l.LoadTestThreadGroup).FillWidth()
					ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
						ui.Text(c, l.LoadTestMode).Width(Space6 * 4).Shrink(0)
						ui.Select(c, &g.Mode, loadtest.LoadModes, a.loadtestModeLabel).Label(l.LoadTestMode).Grow(1)
					})
					ui.Row(c).FillWidth().Gap(Space2).Children(func() {
						if ui.Button(c, l.LoadTestAddStep).Icon(icons.Plus).Small().Outline().Clicked() {
							c.After(func() { a.addLoadTestStep() })
						}
						if ui.Button(c, l.LoadTestImportTab).Icon(icons.Copy).Small().Outline().Clicked() {
							c.After(func() { a.importActiveRequestStep() })
						}
					})
					a.loadtestModeFields(c, g)
				})
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
				ui.Text(c, a.loadtestModeLabel(g.Mode)).FontSize(theme.Metrics.FontSizeS).Muted()
				a.loadtestModePreview(c, *g)
			})
		})
	}
}

func (a *App) loadtestModeFields(c ui.C, g *loadtest.ThreadGroup) {
	s, l := &a.loadtest, a.S.P3
	switch g.Mode {
	case loadtest.ModeRampUp:
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.loadtestField(c, l.LoadTestStartUsers, &s.concurrency, "1")
			a.loadtestField(c, l.LoadTestSpikePeak, &s.spikePeak, "10")
		})
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.loadtestField(c, l.LoadTestRampUpMs, &s.rampUpMs, "30")
			a.loadtestField(c, l.LoadTestDurationMs, &s.durationMs, "60")
		})
	case loadtest.ModeStairs:
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.loadtestField(c, l.LoadTestStartUsers, &s.concurrency, "1")
			a.loadtestField(c, l.LoadTestSpikePeak, &s.spikePeak, "20")
		})
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.loadtestField(c, l.LoadTestStairSteps, &s.stairSteps, "5")
			a.loadtestField(c, l.LoadTestStairHoldMs, &s.stairHoldMs, "10")
		})
		a.loadtestField(c, l.LoadTestDurationMs, &s.durationMs, "60")
	case loadtest.ModeSpike:
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.loadtestField(c, l.LoadTestSpikeBase, &s.spikeBase, "1")
			a.loadtestField(c, l.LoadTestSpikePeak, &s.spikePeak, "20")
		})
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.loadtestField(c, l.LoadTestSpikeAtMs, &s.spikeAtMs, "10")
			a.loadtestField(c, l.LoadTestSpikeDurMs, &s.spikeDurMs, "5")
		})
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.loadtestField(c, l.LoadTestSpikeDown, &s.spikeDown, "10")
			a.loadtestField(c, l.LoadTestDurationMs, &s.durationMs, "60")
		})
	default:
		exec := []string{"count", "time"}
		ui.Row(c).FillWidth().Gap(Space4).Items(ui.Center).Children(func() {
			a.loadtestField(c, l.LoadTestConcurrency, &s.concurrency, "1")
			ui.Column(c).Shrink(0).Gap(Space1).Children(func() {
				ui.Text(c, l.LoadTestExecMode).FontSize(c.Theme().Metrics.FontSizeS).Muted()
				choice := ui.Choice(c, &s.execMode, exec, func(mode string) string {
					if mode == "time" {
						return l.LoadTestByTime
					}
					return l.LoadTestByCount
				})
				if choice.Changed() {
					c.After(func() {
						if s.execMode == "time" && strings.TrimSpace(s.durationMs) == "" {
							s.durationMs = "60"
						}
					})
				}
			})
		})
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.loadtestNumber(c, l.LoadTestIterations, &s.iterations, "1", s.execMode != "time")
			a.loadtestNumber(c, l.LoadTestDurationMs, &s.durationMs, "3", s.execMode == "time")
		})
	}
	a.loadtestField(c, l.LoadTestGrace, &s.grace, "5")
}

func (a *App) loadtestField(c ui.C, label string, value *string, placeholder string) {
	a.loadtestNumber(c, label, value, placeholder, true)
}

func (a *App) loadtestNumber(c ui.C, label string, value *string, placeholder string, enabled bool) {
	theme := c.Theme()
	ui.Column(c).Grow(1).MinWidth(Space6 * 4).Gap(Space1).Children(func() {
		ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Muted()
		ui.TextField(c, value, label, placeholder).FillWidth().Disabled(!enabled)
	})
}

func (a *App) loadtestModePreview(c ui.C, tg loadtest.ThreadGroup) {
	theme, l := c.Theme(), a.S.P3
	countMode := tg.Mode == "" || tg.Mode == loadtest.ModeFixed && tg.DurationMs == 0
	spanSec := loadtestMillisToSeconds(tg.DurationMs)
	if countMode || spanSec < 1 {
		spanSec = 60
	}
	maxVU := tg.MaxConcurrency()
	if maxVU < 1 {
		maxVU = 1
	}
	axisMax := loadtest.PreviewAxisMax(maxVU)
	phases := loadtest.PreviewPhaseSeconds(tg)
	var phaseLabel string
	if len(phases) > 0 {
		parts := make([]string, len(phases))
		for i, sec := range phases {
			parts[i] = strconv.Itoa(sec) + l.LoadTestSeconds
		}
		phaseLabel = l.LoadTestPhases + " " + strings.Join(parts, " ")
	}
	ui.Column(c).FillWidth().Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Height(Space6 * 7).Gap(Space1).Children(func() {
			ui.Column(c).Width(Space6 + Space2).Shrink(0).FillHeight().Children(func() {
				ui.Text(c, strconv.Itoa(axisMax)).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Text(c, l.LoadTestUsersNow).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Spacer(c)
				ui.Text(c, "0").FontSize(theme.Metrics.FontSizeS).Muted()
			})
			ui.Slot(c).Grow(1).MinWidth(0).Height(Space6*7).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Draw(func(d *ui.DrawContext) {
				r := d.Rect.Inset(gfx.Insets{Top: 10, Right: 8, Bottom: 8, Left: 8})
				if r.Width <= 0 || r.Height <= 0 {
					return
				}
				grid := theme.Border
				for _, frac := range []float32{0, 0.5, 1} {
					y := r.Y + r.Height*frac
					d.Canvas.Fill(gfx.Rect{X: r.X, Y: y, Width: r.Width, Height: 1}, grid)
				}
				const samples = 61
				mark := theme.Primary.WithAlpha(0.35)
				for _, sec := range phases {
					x := r.X + r.Width*float32(sec)/float32(spanSec)
					d.Canvas.Fill(gfx.Rect{X: x, Y: r.Y, Width: 1, Height: r.Height}, mark)
				}
				prevX, prevY := r.X, r.Y+r.Height
				span := time.Duration(spanSec) * time.Second
				for i := 0; i < samples; i++ {
					elapsed := time.Duration(0)
					if !countMode {
						elapsed = span * time.Duration(i) / time.Duration(samples-1)
					}
					vu := maxVU
					if !countMode {
						vu = loadtest.ComputeTargetVUs(tg, elapsed)
					}
					x := r.X + r.Width*float32(i)/float32(samples-1)
					y := r.Y + r.Height - r.Height*float32(vu)/float32(axisMax)
					if y > r.Y+r.Height-2 {
						y = r.Y + r.Height - 2
					}
					if i > 0 {
						d.Canvas.Fill(gfx.Rect{X: prevX, Y: min(prevY, y), Width: max(1, x-prevX), Height: 2}, theme.Primary)
						if y != prevY {
							hi, lo := prevY, y
							if hi < lo {
								hi, lo = lo, hi
							}
							d.Canvas.Fill(gfx.Rect{X: x - 1, Y: lo, Width: 2, Height: max(1, hi-lo)}, theme.Primary)
						}
					}
					if i == 0 || i == samples-1 {
						d.Canvas.Rounded(gfx.Rect{X: x - 3, Y: y - 3, Width: 6, Height: 6}, 3, theme.Card)
						d.Canvas.Rounded(gfx.Rect{X: x - 2, Y: y - 2, Width: 4, Height: 4}, 2, theme.Primary)
					}
					prevX, prevY = x, y
				}
			})
		})
		ui.Row(c).FillWidth().Gap(Space1).Children(func() {
			ui.Spacer(c).Width(Space6 + Space2)
			ui.Text(c, "0").FontSize(theme.Metrics.FontSizeS).Muted()
			ui.Spacer(c)
			if phaseLabel != "" {
				ui.Text(c, phaseLabel).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Spacer(c)
			}
			ui.Text(c, strconv.Itoa(spanSec)+" "+l.LoadTestSeconds).FontSize(theme.Metrics.FontSizeS).Muted()
		})
	})
}

func (a *App) loadtestStepProperty(c ui.C, p *loadtest.Plan) {
	s, theme, l := &a.loadtest, c.Theme(), a.S.P3
	g := s.selectedGroup(p)
	if g == nil || s.stepFocus < 0 || s.stepFocus >= len(g.Steps) {
		return
	}
	step := &g.Steps[s.stepFocus]
	ui.TextField(c, &step.Name, l.LoadTestColName, l.LoadTestRequestName).FillWidth()
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		ui.Select(c, &step.Request.Method, model.Methods, requestMethodLabel).Width(Space6 * 4)
		ui.TextField(c, &step.Request.URL, l.LoadTestStepURL, "https://example.test/api").Grow(1)
	})
	a.loadtestUnderlineTabs(c, []string{l.LoadTestParams, l.LoadTestHeaders, l.LoadTestBody, l.LoadTestSettings})
	switch s.stepTab {
	case 1:
		s.headerTable.requestStyle = true
		a.kvTableWithLabels(c, &s.headerTable, &step.Request.Headers, "", l.LoadTestKey, l.LoadTestValue, l.LoadTestNote, a.S.Request.AddHeader)
	case 2:
		mode := step.Request.Body.Mode
		if mode != model.BodyJSON && mode != model.BodyRaw {
			mode = model.BodyJSON
		}
		bodyModes := []model.BodyMode{model.BodyJSON, model.BodyRaw}
		if ui.Choice(c, &mode, bodyModes, func(m model.BodyMode) string {
			if m == model.BodyRaw {
				return l.LoadTestBodyText
			}
			return "JSON"
		}).Changed() {
			step.Request.Body.Mode = mode
		}
		ui.TextArea(c, &step.Request.Body.Text, l.LoadTestBody, "{}").FillWidth().Height(Space6 * 6)
	case 3:
		a.loadtestField(c, l.LoadTestThinkMs, &s.thinkEdit, "0")
		ui.Text(c, l.LoadTestExtractors).FontSize(theme.Metrics.FontSizeS).Bold()
		kinds := []loadtest.ExtractorKind{loadtest.ExtractJSON, loadtest.ExtractHeader}
		ui.Choice(c, &s.extKind, kinds, func(k loadtest.ExtractorKind) string {
			if k == loadtest.ExtractHeader {
				return "Header"
			}
			return "JSON"
		})
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			a.loadtestField(c, l.LoadTestExtractorName, &s.extName, "token")
			a.loadtestField(c, l.LoadTestExtractorPath, &s.extSource, "data.token")
		})
	default:
		s.paramTable.requestStyle = true
		a.kvTableWithLabels(c, &s.paramTable, &step.Request.Params, "", l.LoadTestKey, l.LoadTestValue, l.LoadTestNote, a.S.Request.AddParam)
	}
}

func (a *App) loadtestUnderlineTabs(c ui.C, labels []string) {
	s, theme := &a.loadtest, c.Theme()
	ui.Row(c).FillWidth().Height(theme.Metrics.ControlHeight + Space2).Gap(Space3).Items(ui.End).Children(func() {
		for i, label := range labels {
			fg := theme.MutedForeground
			mark := theme.Border
			if s.stepTab == i {
				fg = theme.Primary
				mark = theme.Primary
			}
			col := c.KeyInt(i)
			ui.Column(col).Shrink(0).Gap(0).Children(func() {
				tab := ui.Button(col.Key("tab"), label).Small().Ghost().Height(theme.Metrics.ControlHeight).Color(fg)
				if tab.Clicked() {
					n := i
					c.After(func() { s.stepTab = n })
				}
				ui.Row(c).Height(2).FillWidth().Background(mark)
			})
		}
	})
}

func (a *App) loadtestResults(c ui.C) {
	s, theme, l := &a.loadtest, c.Theme(), a.S.P3
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Pad(Space2).Gap(Space2).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			for i, label := range []string{l.LoadTestTrendTab, l.LoadTestReportTab, l.LoadTestResultsTab} {
				btn := ui.Button(c.KeyInt(i), label).Small().Height(theme.Metrics.ControlHeight - 4)
				if s.resultTab == i {
					btn.Background(theme.Primary).Color(theme.PrimaryForeground)
				} else {
					btn.Outline()
				}
				if btn.Clicked() {
					tab := i
					c.After(func() { s.resultTab = tab })
				}
			}
			if s.resultTab == 0 {
				ui.Checkbox(c, &s.trendOn, l.LoadTestTrendOn)
			}
			if s.resultTab == 1 {
				mode := "live"
				if !s.reportLive {
					mode = "end"
				}
				ui.Choice(c, &mode, []string{"live", "end"}, func(item string) string {
					if item == "end" {
						return l.LoadTestReportEnd
					}
					return l.LoadTestReportLive
				})
				if mode == "live" != s.reportLive {
					live := mode == "live"
					c.After(func() { s.reportLive = live })
				}
			}
			if s.resultTab == 2 {
				ui.Checkbox(c, &s.efficient, l.LoadTestEfficient).Tooltip(l.LoadTestEfficientHint)
			}
			ui.Spacer(c)
			if ui.Button(c, l.LoadTestExportJSON).Icon(icons.Download).Small().Outline().Tooltip(l.LoadTestExportJSON).Disabled(s.report == nil || s.runJob != nil || s.exportJob != nil).Clicked() {
				rep := *s.report
				c.After(func() { a.saveLoadTestReport("json", rep) })
			}
			if ui.Button(c, l.LoadTestExportCSV).Icon(icons.Download).Small().Outline().Tooltip(l.LoadTestExportCSV).Disabled(s.report == nil || s.runJob != nil || s.exportJob != nil).Clicked() {
				rep := *s.report
				c.After(func() { a.saveLoadTestReport("csv", rep) })
			}
		})
		if s.report == nil {
			if s.runFailed {
				ui.Text(c, l.LoadTestFailed).Color(theme.Danger)
			}
			ui.Column(c).Grow(1).FillWidth().Center().Gap(Space2).Children(func() {
				ui.Slot(c).Width(Space6*14).Height(Space6*5).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Draw(func(d *ui.DrawContext) {
					r := d.Rect.Inset(gfx.Insets{Top: 16, Right: 24, Bottom: 16, Left: 24})
					widths := []float32{0.35, 0.85, 0.62, 0.48}
					for i, w := range widths {
						y := r.Y + float32(i)*14
						d.Canvas.Rounded(gfx.Rect{X: r.X, Y: y, Width: r.Width * w, Height: 8}, 4, theme.Muted)
					}
				})
				ui.Text(c, l.LoadTestTrendEmpty).Muted()
				ui.Text(c, l.LoadTestTrendHint).FontSize(theme.Metrics.FontSizeS).Muted()
			})
			return
		}
		status := l.LoadTestCompleted
		if s.runJob != nil {
			status = l.LoadTestRunning
		} else if s.runFailed {
			status = l.LoadTestFailed
		} else if s.report.Stopped {
			status = l.LoadTestStopped
		}
		m := s.report.Metrics
		ui.Text(c, status).FillWidth().Muted()
		if s.resultTab == 1 && !s.reportLive && s.runJob != nil {
			ui.Text(c, l.LoadTestReportWait).Muted()
			return
		}
		ui.Text(c, fmt.Sprintf("%s %d    %s %d    %s %d    %s %.1f%%    %s %.1f KB/s    %s %.1f KB/s",
			l.LoadTestTotalReqs, m.TotalRequests,
			l.LoadTestSuccessCount, m.SuccessCount,
			l.LoadTestFailureCount, m.ErrorCount,
			l.LoadTestErrorRate, m.ErrorRate*100,
			l.LoadTestSentRate, m.SentKBps,
			l.LoadTestRecvRate, m.RecvKBps)).FillWidth().FontSize(theme.Metrics.FontSizeS)
		if s.resultTab == 0 && (!s.trendOn || len(s.report.Trend) == 0) {
			ui.Text(c, l.LoadTestTrendEmpty).Muted()
			return
		}
		a.loadtestReportView(c, *s.report, s.resultTab)
	})
}

func (a *App) applyLoadTestFields() {
	_ = a.commitLoadTestForm()
}

func (a *App) saveLoadTestPlans() {
	s := &a.loadtest
	if err := a.commitLoadTestForm(); err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		return
	}
	if err := loadtest.SaveConfig("", s.plans); err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		return
	}
	a.Toast(a.S.P3.LoadTestSaved, "", ui.ToastSuccess)
}

func (a *App) addLoadTestPlan() {
	s, l := &a.loadtest, a.S.P3
	if err := a.commitLoadTestForm(); err != nil {
		s.lastErr = err.Error()
		return
	}
	p := loadtest.DefaultPlan(fmt.Sprintf("%s %d", l.LoadTestTitle, len(s.plans)+1))
	ensureLoadTestGroups(&p, l.LoadTestThreadGroup)
	s.plans = append(s.plans, p)
	s.selected = len(s.plans) - 1
	s.groupFocus = 0
	s.syncedPlanID = ""
	s.stepSyncID = ""
	s.focus = "group"
	s.syncFieldsFromSelected()
}

func (a *App) duplicateLoadTestPlan() {
	s := &a.loadtest
	p := s.currentPlan()
	if p == nil {
		return
	}
	if err := a.commitLoadTestForm(); err != nil {
		s.lastErr = err.Error()
		return
	}
	cp := p.Clone()
	cp.ID = storage.NewID()
	cp.Name = p.Name + " 2"
	for _, existing := range s.plans {
		if existing.Name == cp.Name {
			cp.Name = fmt.Sprintf("%s %d", p.Name, len(s.plans)+1)
			break
		}
	}
	ensureLoadTestGroups(&cp, a.S.P3.LoadTestThreadGroup)
	s.plans = append(s.plans, cp)
	s.selected = len(s.plans) - 1
	s.groupFocus = 0
	s.syncedPlanID = ""
	s.stepSyncID = ""
	s.focus = "group"
	s.syncFieldsFromSelected()
}

func (a *App) deleteLoadTestPlan() {
	s := &a.loadtest
	if len(s.plans) < 2 {
		return
	}
	_ = a.commitLoadTestForm()
	s.plans = append(s.plans[:s.selected], s.plans[s.selected+1:]...)
	if s.selected >= len(s.plans) {
		s.selected = len(s.plans) - 1
	}
	s.groupFocus = 0
	s.syncedPlanID = ""
	s.stepSyncID = ""
	s.focus = "group"
	s.syncFieldsFromSelected()
}

func (a *App) addLoadTestGroup() {
	s, l := &a.loadtest, a.S.P3
	p := s.currentPlan()
	if p == nil {
		return
	}
	if err := a.commitLoadTestForm(); err != nil {
		s.lastErr = err.Error()
		return
	}
	g := loadtest.DefaultPlan(l.LoadTestThreadGroup).ThreadGroup
	g.ID = storage.NewID()
	g.Enabled = true
	g.Name = fmt.Sprintf("%s %d", l.LoadTestThreadGroup, len(p.ThreadGroups)+1)
	req := model.NewRequest(storage.NewID())
	req.Method = model.MethodGet
	g.Steps = []loadtest.Step{{
		ID:      storage.NewID(),
		Name:    l.LoadTestRequestName + " 1",
		Request: req,
	}}
	p.ThreadGroups = append(p.ThreadGroups, g)
	s.groupFocus = len(p.ThreadGroups) - 1
	s.focus = "group"
	s.syncedPlanID = ""
	s.stepSyncID = ""
	s.syncFieldsFromSelected()
	mirrorLoadTestLegacy(p)
}

func (a *App) deleteLoadTestGroup(index int) {
	s := &a.loadtest
	p := s.currentPlan()
	if p == nil || len(p.ThreadGroups) < 2 || index < 0 || index >= len(p.ThreadGroups) {
		return
	}
	p.ThreadGroups = append(p.ThreadGroups[:index], p.ThreadGroups[index+1:]...)
	if s.groupFocus >= len(p.ThreadGroups) {
		s.groupFocus = len(p.ThreadGroups) - 1
	}
	s.focus = "group"
	s.syncedPlanID = ""
	s.stepSyncID = ""
	mirrorLoadTestLegacy(p)
	s.syncFieldsFromSelected()
}

func (a *App) addLoadTestStep() {
	s, l := &a.loadtest, a.S.P3
	p := s.currentPlan()
	g := s.selectedGroup(p)
	if g == nil {
		return
	}
	req := model.NewRequest(storage.NewID())
	req.Method = model.MethodGet
	g.Steps = append(g.Steps, loadtest.Step{
		ID:      storage.NewID(),
		Name:    fmt.Sprintf("%s %d", l.LoadTestRequestName, len(g.Steps)+1),
		Request: req,
	})
	s.focus = "step"
	s.stepFocus = len(g.Steps) - 1
	s.stepSyncID = ""
	mirrorLoadTestLegacy(p)
}

func (a *App) importActiveRequestStep() {
	s, l := &a.loadtest, a.S.P3
	p := s.currentPlan()
	g := s.selectedGroup(p)
	active := a.Active()
	if g == nil || active == nil || active.Kind != requestTabKind {
		return
	}
	req := active.Request.Clone()
	name := req.Name
	if name == "" {
		name = fmt.Sprintf("%s %d", l.LoadTestRequestName, len(g.Steps)+1)
	}
	g.Steps = append(g.Steps, loadtest.Step{ID: storage.NewID(), Name: name, Request: req})
	s.focus = "step"
	s.stepFocus = len(g.Steps) - 1
	s.stepSyncID = ""
	mirrorLoadTestLegacy(p)
}

func (a *App) deleteLoadTestStep(index int) {
	s := &a.loadtest
	p := s.currentPlan()
	g := s.selectedGroup(p)
	if g == nil || index < 0 || index >= len(g.Steps) {
		return
	}
	g.Steps = append(g.Steps[:index], g.Steps[index+1:]...)
	s.focus = "group"
	s.stepSyncID = ""
	mirrorLoadTestLegacy(p)
}

func (a *App) loadtestReportView(c ui.C, rep loadtest.Report, tab int) {
	s := &a.loadtest
	theme, l := c.Theme(), a.S.P3
	switch tab {
	case 1:
		m := rep.Metrics
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			a.loadtestMetricCard(c.Key("total"), l.LoadTestTotalReqs, strconv.FormatInt(m.TotalRequests, 10), theme.Foreground)
			a.loadtestMetricCard(c.Key("ok"), l.LoadTestSuccessCount, strconv.FormatInt(m.SuccessCount, 10), theme.Foreground)
			errColor := theme.Foreground
			if m.ErrorCount > 0 {
				errColor = theme.Danger
			}
			a.loadtestMetricCard(c.Key("bad"), l.LoadTestFailureCount, strconv.FormatInt(m.ErrorCount, 10), errColor)
			a.loadtestMetricCard(c.Key("err"), l.LoadTestErrorRate, fmt.Sprintf("%.1f%%", m.ErrorRate*100), errColor)
			a.loadtestMetricCard(c.Key("tps"), l.LoadTestTPS, fmt.Sprintf("%.1f/s", m.TPS), theme.Primary)
		})
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			a.loadtestMetricCard(c.Key("avg"), l.LoadTestAvgMs, fmt.Sprintf("%.1f ms", m.AvgMs), theme.Foreground)
			a.loadtestMetricCard(c.Key("p50"), l.LoadTestP50, fmt.Sprintf("%.1f ms", m.P50Ms), theme.Foreground)
			a.loadtestMetricCard(c.Key("p90"), l.LoadTestP90, fmt.Sprintf("%.1f ms", m.P90Ms), theme.Foreground)
			a.loadtestMetricCard(c.Key("p95"), l.LoadTestP95, fmt.Sprintf("%.1f ms", m.P95Ms), theme.Foreground)
			a.loadtestMetricCard(c.Key("p99"), l.LoadTestP99, fmt.Sprintf("%.1f ms", m.P99Ms), theme.Foreground)
			a.loadtestMetricCard(c.Key("max"), l.LoadTestMaxMs, fmt.Sprintf("%.1f ms", m.MaxMs), theme.Foreground)
		})
		if len(rep.APIs) > 0 {
			ui.Text(c, l.LoadTestAPI).Bold()
			for i, api := range rep.APIs {
				rc := c.KeyInt(i)
				ui.Text(rc, fmt.Sprintf("%s %s    %s %d    %s %d    %s %d    %s %.1f    %s %.1f KB/s    %s %.1f KB/s    %s %.1f ms",
					api.Method, api.Name,
					l.LoadTestTotalReqs, api.Total,
					l.LoadTestSuccessCount, api.Success,
					l.LoadTestFailureCount, api.Fail,
					l.LoadTestTPS, api.TPS,
					l.LoadTestSentRate, api.SentKBps,
					l.LoadTestRecvRate, api.RecvKBps,
					l.LoadTestAvgMs, api.AvgMs)).FillWidth().FontSize(theme.Metrics.FontSizeS)
			}
		}
	case 2:
		shown := len(rep.ResultTree)
		caption := fmt.Sprintf("%s %d", l.LoadTestResultTree, shown)
		if int64(shown) != rep.Metrics.TotalRequests {
			caption = fmt.Sprintf("%s %d / %s %d", l.LoadTestResultTree, shown, l.LoadTestTotalReqs, rep.Metrics.TotalRequests)
		}
		ui.Text(c, caption).FontSize(theme.Metrics.FontSizeS).Muted()
		if s.efficient {
			ui.Text(c, l.LoadTestEfficientHint).FontSize(theme.Metrics.FontSizeS).Muted()
		}
		ui.TextField(c, &s.resultQuery, l.LoadTestSearch, l.LoadTestSearchHint).FillWidth()
		ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Scrollbars().Children(func() {
			ui.Row(c).FillWidth().Gap(Space2).PadY(Space1).Children(func() {
				for _, label := range []string{l.LoadTestColTime, l.LoadTestColUser, l.LoadTestColName, l.LoadTestColMethod, l.LoadTestColStatus, l.LoadTestColLatency, l.LoadTestColBytes, l.LoadTestColError} {
					ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Bold().Muted()
				}
			})
			rows := rep.ResultTree
			if q := strings.ToLower(strings.TrimSpace(s.resultQuery)); q != "" {
				rows = rows[:0:0]
				for _, sample := range rep.ResultTree {
					blob := strings.ToLower(sample.StepName + " " + sample.Method + " " + sample.URL + " " + sample.Error + " " + strconv.Itoa(sample.StatusCode))
					if strings.Contains(blob, q) {
						rows = append(rows, sample)
					}
				}
			}
			limit := len(rows)
			paintCap := 5000
			if s.runJob != nil {
				paintCap = 500
			}
			if limit > paintCap {
				limit = paintCap
			}
			start := len(rows) - limit
			for i := 0; i < limit; i++ {
				sample := rows[start+i]
				rc := c.KeyInt(i)
				statusColor := a.palette.StatusColor(theme, sample.StatusCode)
				if sample.Error != "" || sample.StatusCode >= 400 {
					statusColor = theme.Danger
				}
				ui.Row(rc).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
					ui.Text(rc, sample.Timestamp.Local().Format("15:04:05")).Width(Space6 * 3).FontSize(theme.Metrics.FontSizeS).Muted()
					ui.Text(rc, strconv.Itoa(sample.VUID)).Width(Space6 * 2).FontSize(theme.Metrics.FontSizeS)
					ui.Text(rc, sample.StepName).Width(Space6 * 4).Ellipsis().FontSize(theme.Metrics.FontSizeS)
					ui.Text(rc, sample.Method).Width(Space6 * 2).Bold().FontSize(theme.Metrics.FontSizeS).Color(a.palette.MethodColor(model.Method(sample.Method)))
					ui.Text(rc, strconv.Itoa(sample.StatusCode)).Width(Space6 * 2).Color(statusColor).Bold().FontSize(theme.Metrics.FontSizeS)
					ui.Text(rc, fmt.Sprintf("%.1f ms", sample.LatencyMs)).Width(Space6 * 3).FontSize(theme.Metrics.FontSizeS).Muted()
					ui.Text(rc, strconv.Itoa(sample.Bytes)).Width(Space6 * 2).FontSize(theme.Metrics.FontSizeS).Muted()
					if sample.Error != "" {
						ui.Text(rc, sample.Error).Grow(1).Ellipsis().Color(theme.Danger).FontSize(theme.Metrics.FontSizeS)
					} else {
						ui.Text(rc, sample.URL).Grow(1).Ellipsis().Muted().FontSize(theme.Metrics.FontSizeS)
					}
				})
			}
		})
	default:
		if len(rep.Trend) == 0 {
			ui.Text(c, l.LoadTestTrend).Muted()
			return
		}
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(Space2).Children(func() {
			ui.Text(c, l.LoadTestTrend).Bold()
			trend := rep.Trend
			barColor := theme.Primary
			errBarColor := theme.Danger
			gridColor := theme.Border
			ui.Slot(c).FillWidth().Grow(1).MinHeight(Space6 * 6).Draw(func(d *ui.DrawContext) {
				r := d.Rect
				if r.Width <= 0 || r.Height <= 0 || len(trend) == 0 {
					return
				}
				var maxReq int64 = 1
				for _, tp := range trend {
					if tp.Requests > maxReq {
						maxReq = tp.Requests
					}
				}
				d.Canvas.Fill(gfx.Rect{X: r.X, Y: r.Y + r.Height - 1, Width: r.Width, Height: 1}, gridColor)
				gap := float32(4)
				barW := (r.Width - gap*float32(len(trend)+1)) / float32(len(trend))
				if barW < 4 {
					barW = 4
				}
				if barW > 36 {
					barW = 36
				}
				for i, tp := range trend {
					h := float32(tp.Requests) / float32(maxReq) * (r.Height - 16)
					if h < 2 && tp.Requests > 0 {
						h = 2
					}
					x := r.X + gap + float32(i)*(barW+gap)
					if x+barW > r.X+r.Width {
						break
					}
					col := barColor
					if tp.ErrorCount > 0 {
						col = errBarColor
					}
					d.Canvas.Rounded(gfx.Rect{X: x, Y: r.Y + r.Height - h - 2, Width: barW, Height: h}, 3, col)
				}
			})
		})
	}
}

func (a *App) loadtestMetricCard(c ui.C, label, value string, color ui.Color) {
	theme := c.Theme()
	ui.Column(c).Grow(1).Pad(Space2).Gap(Space1).Background(theme.Card).
		Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Children(func() {
		ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
		ui.Text(c, value).FontSize(theme.Metrics.FontSizeL).Bold().Color(color).Ellipsis()
	})
}

func (a *App) saveLoadTestReport(format string, rep loadtest.Report) {
	ext := "json"
	filter := app.FileFilter{Name: "JSON", Pattern: "*.json"}
	if format == "csv" {
		ext = "csv"
		filter = app.FileFilter{Name: "CSV", Pattern: "*.csv"}
	}
	path, err := app.SaveFile(app.SaveFileOptions{
		Title:            a.S.P3.LoadTestTitle,
		SuggestedName:    "loadtest-report." + ext,
		DefaultExtension: ext,
		Filters:          []app.FileFilter{filter},
	})
	if err != nil || path == "" {
		return
	}
	a.loadtest.exportJob = &loadtestExportWork{path: path, format: format, report: rep}
}
