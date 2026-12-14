package gui

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/loadtest"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// loadStudioConfigFile is separate from the legacy performance_config.json so
// both load-test views keep their own plans.
const loadStudioConfigFile = "loadstudio_config.json"

// The curve explains the numbers beside it, so a wide workbench puts the preview
// in a right column; a narrow one stacks it below the load section instead.
const (
	studioSidebarWidth  = Space6 * 11
	studioPreviewWidth  = Space6 * 14
	studioEditorMinimum = Space6 * 23
	// the readiness line names a few problem scenes, then counts the rest.
	studioMaxChips = 3
	// a stair plan can change every few seconds; past this the marks read as noise.
	studioMaxPhaseMarks = 10
)

var studioViews = []string{"setup", "result"}

type studioAPI struct {
	Name    string       `json:"name"`
	Method  model.Method `json:"method"`
	URL     string       `json:"url"`
	WaitMs  int          `json:"waitMs,omitempty"`
	Params  []model.KV   `json:"params,omitempty"`
	Headers []model.KV   `json:"headers,omitempty"`
	Body    model.Body   `json:"body,omitempty"`
	Auth    model.Auth   `json:"auth,omitempty"`
}

type studioScene struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Mode       loadtest.LoadMode `json:"mode"`
	Users      int               `json:"users"`
	DurSec     int               `json:"durSec"`
	GraceSec   int               `json:"graceSec,omitempty"`
	RampStart  int               `json:"rampStart,omitempty"`
	RampSec    int               `json:"rampSec,omitempty"`
	StairStart int               `json:"stairStart,omitempty"`
	StairStep  int               `json:"stairStep,omitempty"`
	StairHold  int               `json:"stairHold,omitempty"`
	SpikeBase  int               `json:"spikeBase,omitempty"`
	SpikeAt    int               `json:"spikeAt,omitempty"`
	SpikeLast  int               `json:"spikeLast,omitempty"`
	APIs       []studioAPI       `json:"apis"`
}

type studioDocument struct {
	Version int           `json:"schemaVersion"`
	Scenes  []studioScene `json:"scenes"`
}

type studioPickNode struct {
	key, name, url string
	method         model.Method
	api            studioAPI
	depth, rowKey  int
	branch, hasAPI bool
}

type loadStudioState struct {
	loaded       bool
	doc          studioDocument
	selected     int
	view         string // "setup" or "result"
	resultTab    int
	openAPI      int
	pickOpen     bool
	pickTab      int
	pickSel      map[string]bool
	pickChecks   map[string]*bool
	pickTree     ui.TreeState
	pickNodes    []studioPickNode
	pickClosed   map[string]bool
	paramTable   kvTableState
	headerTable  kvTableState
	numBufs      map[*int]*studioNumField
	sceneMenus   map[int]*bool
	exportMenu   bool
	confirm      int
	confirmOpen  bool
	progress     *loadtestProgress
	progressWake *ui.EffectState[struct{}, int]
	progressSeq  int
	runJob       *loadstudioRunWork
	runEffect    *ui.EffectState[loadtest.Report, *loadstudioRunWork]
	report       *loadtest.Report
	logs         []string
	stopRun      context.CancelFunc
	lastErr      string
}

type loadstudioRunWork struct {
	plan     loadtest.Plan
	sender   service.RequestService
	stop     context.Context
	progress *loadtestProgress
}

func (a *App) loadStudioBox() *loadtestProgress {
	s := &a.loadStudio
	if s.progress == nil {
		s.progress = &loadtestProgress{ready: make(chan struct{}, 1)}
	}
	return s.progress
}

func (a *App) ensureLoadStudio() {
	s := &a.loadStudio
	if s.loaded {
		return
	}
	s.loaded = true
	// the zero value would expand the first API row on every fresh load.
	s.openAPI = -1
	s.confirm = -1
	if s.numBufs == nil {
		s.numBufs = map[*int]*studioNumField{}
	}
	if s.pickSel == nil {
		s.resetStudioPicker()
	}
	if s.pickChecks == nil {
		s.pickChecks = map[string]*bool{}
	}
	if doc, err := loadStudioConfig(); err == nil && len(doc.Scenes) > 0 {
		s.doc = doc
	}
	if len(s.doc.Scenes) == 0 {
		s.doc = studioDocument{Version: model.SchemaVersion, Scenes: []studioScene{studioDefaultScene(a.S.LoadTestPro.Title)}}
	}
	if s.selected < 0 || s.selected >= len(s.doc.Scenes) {
		s.selected = 0
	}
}

func studioDefaultScene(title string) studioScene {
	return studioScene{
		ID: storage.NewID(), Name: title + " 1", Mode: loadtest.ModeFixed,
		Users: 10, DurSec: 60, GraceSec: 5, RampStart: 1, RampSec: 20,
		StairStart: 1, StairStep: 2, StairHold: 5, SpikeBase: 2, SpikeAt: 30, SpikeLast: 5,
	}
}

func loadStudioConfig() (studioDocument, error) {
	dir, err := storage.Dir()
	if err != nil {
		return studioDocument{}, err
	}
	var doc studioDocument
	if err := storage.ReadJSON(filepath.Join(dir, loadStudioConfigFile), &doc); err != nil {
		if os.IsNotExist(err) {
			return studioDocument{}, nil
		}
		return studioDocument{}, err
	}
	return doc, nil
}

func saveLoadStudioConfig(doc studioDocument) error {
	dir, err := storage.Dir()
	if err != nil {
		return err
	}
	doc.Version = model.SchemaVersion
	return storage.WriteJSON(filepath.Join(dir, loadStudioConfigFile), doc)
}

func (a *App) declareLoadStudio(c ui.C) {
	s := &a.loadStudio
	box := a.loadStudioBox()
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
			s.runEffect = ui.NewEffectKeyed(runLoadStudioWork).Sequential()
		}
		ui.Effect(c.Key("loadstudio-run"), s.runEffect, s.runJob)
		if rep, err, ok := s.runEffect.Take(); ok {
			if s.stopRun != nil {
				s.stopRun()
				s.stopRun = nil
			}
			s.runJob = nil
			if err != nil {
				s.lastErr = err.Error()
			} else {
				s.lastErr = ""
				r := rep
				s.report = &r
				a.studioLog("done", nil)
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
	ui.Effect(c.Key("loadstudio-progress"), s.progressWake, s.progressSeq)
}

func runLoadStudioWork(ctx context.Context, work *loadstudioRunWork) (loadtest.Report, error) {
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
		Sender: work.sender, OnProgress: onProgress, ProgressEvery: 300 * time.Millisecond,
	})
}

// studioThreadGroup projects a scene onto the scheduler fields the engine reads.
// Iterations keeps DefaultPlan's fallback so a zero duration still runs one pass.
func studioThreadGroup(sc studioScene) loadtest.ThreadGroup {
	return loadtest.ThreadGroup{
		ID: sc.ID, Name: sc.Name, Enabled: true, Mode: sc.Mode,
		Concurrency: sc.Users, DurationMs: sc.DurSec * 1000, Iterations: 1, GraceMs: sc.GraceSec * 1000,
		RampStart: sc.RampStart, RampUpMs: sc.RampSec * 1000,
		StairStart: sc.StairStart, StairSteps: sc.StairStep, StairHoldMs: sc.StairHold * 1000,
		SpikeBase: sc.SpikeBase, SpikePeak: sc.Users, SpikeAtMs: sc.SpikeAt * 1000,
		SpikeDurationMs: sc.SpikeLast * 1000,
	}
}

// studioTargetVUs asks the engine itself, so the preview can never drift from a run.
func studioTargetVUs(sc studioScene, sec int) int {
	return loadtest.ComputeTargetVUs(studioThreadGroup(sc), time.Duration(sec)*time.Second)
}

// scenePlan converts one scene into the engine's plan representation.
func (a *App) scenePlan(sc studioScene) loadtest.Plan {
	p := loadtest.DefaultPlan(sc.Name)
	ensureLoadTestGroups(&p, sc.Name)
	g := p.ThreadGroups[0]
	g.ID = sc.ID
	g.Name = sc.Name
	g.Enabled = true
	g.Mode = sc.Mode
	g.Concurrency = sc.Users
	g.DurationMs = sc.DurSec * 1000
	g.GraceMs = sc.GraceSec * 1000
	g.RampStart = sc.RampStart
	g.RampUpMs = sc.RampSec * 1000
	g.StairStart = sc.StairStart
	g.StairSteps = sc.StairStep
	g.StairHoldMs = sc.StairHold * 1000
	g.SpikeBase = sc.SpikeBase
	g.SpikePeak = sc.Users
	g.SpikeAtMs = sc.SpikeAt * 1000
	g.SpikeDurationMs = sc.SpikeLast * 1000
	g.Steps = studioSteps(sc)
	p.ThreadGroups[0] = g
	mirrorLoadTestLegacy(&p)
	return p
}

func studioSteps(sc studioScene) []loadtest.Step {
	var steps []loadtest.Step
	for _, api := range studioSendableAPIs(sc) {
		req := model.NewRequest(storage.NewID())
		req.Name = api.Name
		req.Method = api.Method
		req.URL = api.URL
		req.Params = append([]model.KV(nil), api.Params...)
		req.Headers = append([]model.KV(nil), api.Headers...)
		req.Body = api.Body
		req.Auth = api.Auth
		steps = append(steps, loadtest.Step{ID: storage.NewID(), Name: api.Name, Request: req, ThinkTimeMs: api.WaitMs})
	}
	return steps
}

func studioSendableAPIs(sc studioScene) []studioAPI {
	// an enabled group without steps makes the whole plan invalid.
	apis := make([]studioAPI, 0, len(sc.APIs))
	for _, api := range sc.APIs {
		if strings.TrimSpace(api.URL) != "" {
			apis = append(apis, api)
		}
	}
	return apis
}

// studioParam is one numeric setting shared by the field, its inline error and the
// scene gate, so a label can never disagree with what blocks a run.
type studioParam struct {
	label   string
	unit    string
	min     int
	minText string
	value   *int
}

func (p studioParam) problem(l *i18n.LoadTestPro) string {
	if p.value == nil {
		return ""
	}
	if *p.value < 0 {
		return l.MinZero
	}
	if p.min > 0 && *p.value < p.min {
		return p.minText
	}
	return ""
}

func studioParams(l *i18n.LoadTestPro, sc *studioScene) (core, mode, secondary []studioParam) {
	core = []studioParam{
		{label: studioUsersLabel(l, sc.Mode), unit: l.UnitUsers, min: 1, minText: l.MinUsers, value: &sc.Users},
		{label: l.Duration, unit: l.UnitSeconds, min: 1, minText: l.MinSeconds, value: &sc.DurSec},
	}
	secondary = []studioParam{
		{label: l.Grace, unit: l.UnitSeconds, value: &sc.GraceSec},
	}
	switch sc.Mode {
	case loadtest.ModeRampUp:
		mode = []studioParam{
			{label: l.RampStart, unit: l.UnitUsers, min: 1, minText: l.MinUsers, value: &sc.RampStart},
			{label: l.RampUp, unit: l.UnitSeconds, min: 1, minText: l.MinSeconds, value: &sc.RampSec},
		}
	case loadtest.ModeStairs:
		mode = []studioParam{
			{label: l.StairStart, unit: l.UnitUsers, min: 1, minText: l.MinUsers, value: &sc.StairStart},
			{label: l.StairStep, unit: l.UnitUsers, min: 1, minText: l.MinUsers, value: &sc.StairStep},
			{label: l.StairHold, unit: l.UnitSeconds, min: 1, minText: l.MinSeconds, value: &sc.StairHold},
		}
	case loadtest.ModeSpike:
		mode = []studioParam{
			{label: l.SpikeBase, unit: l.UnitUsers, min: 1, minText: l.MinUsers, value: &sc.SpikeBase},
			{label: l.SpikeAt, unit: l.UnitSeconds, min: 1, minText: l.MinSeconds, value: &sc.SpikeAt},
			{label: l.SpikeLast, unit: l.UnitSeconds, min: 1, minText: l.MinSeconds, value: &sc.SpikeLast},
		}
	}
	return core, mode, secondary
}

func studioSceneIssues(l *i18n.LoadTestPro, sc *studioScene) []string {
	core, mode, secondary := studioParams(l, sc)
	var out []string
	for _, group := range [][]studioParam{core, mode, secondary} {
		for _, p := range group {
			if msg := p.problem(l); msg != "" {
				out = append(out, p.label+": "+msg)
			}
		}
	}
	if sc.Mode == loadtest.ModeSpike && sc.Users < max(1, sc.SpikeBase) {
		out = append(out, l.PlanConflict)
	}
	return out
}

// studioReadiness splits the scenes into what will run, what is skipped for having
// no request, and what would be rejected for bad parameters.
type studioReadiness struct {
	runnable []int
	skipped  []int
	invalid  []int
}

func (a *App) studioReadiness() studioReadiness {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	var r studioReadiness
	for i, sc := range s.doc.Scenes {
		switch {
		case len(studioSendableAPIs(sc)) == 0:
			r.skipped = append(r.skipped, i)
		case len(studioSceneIssues(l, &sc)) > 0:
			r.invalid = append(r.invalid, i)
		default:
			r.runnable = append(r.runnable, i)
		}
	}
	return r
}

func studioSceneSummary(l *i18n.LoadTestPro, sc studioScene) string {
	apis := len(studioSendableAPIs(sc))
	if apis == 0 {
		return l.SceneNoAPI
	}
	return fmt.Sprintf(studioSummaryFor(l, sc.Mode), sc.Users, sc.DurSec, apis)
}

func studioSummaryFor(l *i18n.LoadTestPro, mode loadtest.LoadMode) string {
	if mode == loadtest.ModeFixed {
		return l.SummaryFixed
	}
	return l.SummaryTarget
}

func studioPlanLine(l *i18n.LoadTestPro, sc studioScene) string {
	tg := studioThreadGroup(sc)
	peak := tg.MaxConcurrency()
	switch sc.Mode {
	case loadtest.ModeRampUp:
		return fmt.Sprintf(l.PlanRamp, max(1, sc.RampStart), peak, max(1, sc.RampSec), sc.DurSec)
	case loadtest.ModeStairs:
		return fmt.Sprintf(l.PlanStairs, max(1, sc.StairStart), max(1, sc.StairHold), max(1, sc.StairStep), peak, sc.DurSec)
	case loadtest.ModeSpike:
		return fmt.Sprintf(l.PlanSpike, max(1, sc.SpikeBase), max(1, sc.SpikeAt), peak, max(1, sc.SpikeLast), sc.DurSec)
	default:
		return fmt.Sprintf(l.PlanFixed, peak, sc.DurSec)
	}
}

func (a *App) startLoadStudio() {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	s.lastErr = ""
	ready := a.studioReadiness()
	if len(ready.invalid) > 0 {
		s.lastErr = fmt.Sprintf(l.InvalidCount, len(ready.invalid))
		return
	}
	if len(ready.runnable) == 0 {
		s.lastErr = l.NeedAPI
		return
	}
	scenes := make([]studioScene, 0, len(ready.runnable))
	for _, index := range ready.runnable {
		sc := s.doc.Scenes[index]
		sc.APIs = studioSendableAPIs(sc)
		scenes = append(scenes, sc)
	}
	plans := make([]loadtest.Plan, 0, len(scenes))
	for _, sc := range scenes {
		plans = append(plans, a.scenePlan(sc))
	}
	merged := plans[0]
	if len(plans) > 1 {
		merged.ThreadGroups = nil
		for _, p := range plans {
			merged.ThreadGroups = append(merged.ThreadGroups, p.ThreadGroups...)
		}
		mirrorLoadTestLegacy(&merged)
	}
	stopCtx, cancel := context.WithCancel(context.Background())
	s.stopRun = cancel
	s.view = "result"
	s.report = nil
	s.logs = nil
	a.studioLog("start", scenes)
	s.runJob = &loadstudioRunWork{plan: merged, sender: a.Svc.Requests, stop: stopCtx, progress: a.loadStudioBox()}
}

func (a *App) stopLoadStudio() {
	s := &a.loadStudio
	if s.stopRun != nil {
		s.stopRun()
		s.stopRun = nil
	}
	a.studioLog("stop", nil)
}

func (a *App) studioLog(kind string, scenes []studioScene) {
	l := &a.S.LoadTestPro
	stamp := time.Now().Format("15:04:05")
	switch kind {
	case "start":
		users := 0
		dur := 0
		for _, sc := range scenes {
			users += sc.Users
			if sc.DurSec > dur {
				dur = sc.DurSec
			}
		}
		a.loadStudio.logs = append(a.loadStudio.logs, stamp+" "+l.Start+": "+strconv.Itoa(users)+" "+l.Users+" / "+strconv.Itoa(dur)+" "+l.UnitSeconds)
	case "stop":
		a.loadStudio.logs = append(a.loadStudio.logs, stamp+" "+l.StatusStopped)
	case "done":
		a.loadStudio.logs = append(a.loadStudio.logs, stamp+" "+l.StatusDone)
	}
	if len(a.loadStudio.logs) > 100 {
		a.loadStudio.logs = a.loadStudio.logs[len(a.loadStudio.logs)-100:]
	}
}

func (a *App) saveLoadStudio() {
	if err := saveLoadStudioConfig(a.loadStudio.doc); err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		return
	}
	a.Toast(a.S.LoadTestPro.Saved, "", ui.ToastSuccess)
}

func studioAPIFromRequest(req model.Request) studioAPI {
	name := studioAPIDisplayName(req.Name, req.URL, string(req.Method))
	return studioAPI{Name: name, Method: req.Method, URL: req.URL, Params: append([]model.KV(nil), req.Params...), Headers: append([]model.KV(nil), req.Headers...), Body: req.Body, Auth: req.Auth}
}

func (a *App) currentStudioAPI() (studioAPI, bool) {
	active := a.Active()
	if active == nil || active.Kind != requestTabKind {
		return studioAPI{}, false
	}
	return studioAPIFromRequest(active.Request), true
}

func studioAPITooltip(name, url string, l *i18n.LoadTestPro) string {
	if u := strings.TrimSpace(url); u != "" {
		return name + "  " + u
	}
	return name + "  " + l.APIUnsendable
}

func studioAPIDisplayName(name, url, method string) string {
	if n := strings.TrimSpace(name); n != "" {
		return n
	}
	if u := strings.TrimSpace(url); u != "" {
		return u
	}
	return method
}

func studioExport(report loadtest.Report, format string) (string, error) {
	dir, err := storage.Dir()
	if err != nil {
		return "", err
	}
	name := "loadstudio-report." + format
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var buf bytes.Buffer
	if format == "csv" {
		err = loadtest.ExportCSV(&buf, report)
	} else {
		err = loadtest.ExportJSON(&buf, report)
	}
	if err != nil {
		return "", err
	}
	_, err = f.Write(buf.Bytes())
	return path, err
}

func (a *App) studioExportRun(rep loadtest.Report, format string) {
	l := &a.S.LoadTestPro
	path, err := studioExport(rep, format)
	if err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		return
	}
	a.Toast(l.Exported, path, ui.ToastSuccess)
}

func (a *App) loadStudioPage(c ui.C) {
	c = c.Key("loadstudio-page")
	a.ensureLoadStudio()
	s, theme := &a.loadStudio, c.Theme()
	previewRight := c.Bounds().Width-studioSidebarWidth >= studioEditorMinimum+studioPreviewWidth+Space4
	ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).FillWidth().Children(func() {
		a.loadStudioSceneList(c)
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Background(theme.Card).Children(func() {
			a.loadStudioToolbar(c)
			if s.view == "result" {
				a.loadStudioResults(c)
			} else {
				a.loadStudioSetup(c, previewRight)
			}
		})
	})
	a.loadStudioPicker(c)
	a.loadStudioDeleteDialog(c)
}

// studioSectionHeader groups with a caption and whitespace instead of a framed card.
func studioSectionHeader(c ui.C, title, hint string, trailing func()) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ui.Text(c, title).Weight(themes.WeightSemibold).FontSize(themes.FontTitle).Grow(1).MinWidth(0).Ellipsis()
			if trailing != nil {
				trailing()
			}
		})
		if hint != "" {
			ui.Wrap(c, hint).FillWidth().FontSize(theme.Metrics.FontSizeS).Muted()
		}
	})
}

func (a *App) studioTextTabs(c ui.C, labels []string, current int, choose func(int)) {
	theme := c.Theme()
	ui.Row(c).Shrink(0).Gap(Space1).Items(ui.Center).Children(func() {
		for i, label := range labels {
			tab := i
			color := theme.MutedForeground
			if tab == current {
				color = theme.Foreground
			}
			btn := ui.ButtonBase(c.KeyInt(i), label).Height(theme.Metrics.ControlHeight).PadX(Space2).Radius(theme.Metrics.RadiusControl).
				Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Muted)).
				Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
			btn.Children(func() {
				ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Weight(themes.WeightSemibold).Color(color)
				if tab == current {
					ui.Slot(c).Absolute().Bottom(0).Left(Space2).Right(Space2).Height(2).Background(theme.Primary)
				}
			})
			if btn.Clicked() {
				c.After(func() { choose(tab) })
			}
		}
	})
}

func (a *App) loadStudioToolbar(c ui.C) {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	busy := s.runJob != nil
	ready := a.studioReadiness()
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Pad(Space2).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			startLabel := l.StartHint
			switch {
			case busy:
				startLabel = l.StatusRunning
			case len(ready.invalid) > 0:
				startLabel = fmt.Sprintf(l.InvalidCount, len(ready.invalid))
			case len(ready.runnable) == 0:
				startLabel = l.NeedAPI
			}
			start := ui.Button(c, l.Start).Icon(icons.Play).Tooltip(startLabel).
				Disabled(busy || len(ready.runnable) == 0 || len(ready.invalid) > 0)
			if start.Clicked() {
				c.After(func() { a.startLoadStudio() })
			}
			stop := ui.Button(c, l.Stop).Icon(icons.Square).Tooltip(l.Stop)
			if busy {
				stop = stop.Destructive()
			} else {
				stop = stop.Outline().Disabled(true)
			}
			if stop.Clicked() {
				c.After(func() { a.stopLoadStudio() })
			}
			if busy {
				a.studioRunMeter(c)
			} else {
				ui.Spacer(c).Grow(1).MinWidth(0)
			}
			view := 0
			if s.view == "result" {
				view = 1
			}
			a.studioTextTabs(c, []string{l.Config, l.ReportTab}, view, func(i int) {
				s.view = studioViews[i]
			})
			a.studioExportMenu(c, busy)
			if ui.Button(c, l.Save).Icon(icons.Save).Outline().Tooltip(l.SaveHint).Clicked() {
				c.After(func() { a.saveLoadStudio() })
			}
			a.studioStatusChip(c)
		})
		a.studioReadinessLine(c, ready, busy)
		if s.lastErr != "" {
			theme := c.Theme()
			ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.TriangleAlert).Size(compactIconSize, compactIconSize).Color(theme.Danger).Shrink(0)
				ui.Wrap(c, l.RunFailed+": "+s.lastErr).Grow(1).MinWidth(0).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger)
			})
		}
	})
}

// studioStatusChip pairs the run state with a glyph so it is never colour-only.
func (a *App) studioStatusChip(c ui.C) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	status, glyph, color := l.StatusIdle, icons.Circle, theme.MutedForeground
	switch {
	case s.runJob != nil:
		status, glyph, color = l.StatusRunning, icons.Activity, theme.Primary
	case s.lastErr != "":
		status, glyph, color = l.RunFailed, icons.TriangleAlert, theme.Danger
	case s.report == nil:
	case s.report.Stopped:
		status, glyph, color = l.StatusStopped, icons.CircleX, a.palette.Warning
	default:
		status, glyph, color = l.StatusDone, icons.CircleCheck, theme.Success
	}
	ui.Row(c).Shrink(0).Gap(Space1).Items(ui.Center).Children(func() {
		ui.Icon(c, glyph).Size(compactIconSize, compactIconSize).Color(color).Shrink(0)
		ui.Text(c, status).Weight(themes.WeightSemibold).Color(color).Ellipsis()
	})
}

func (a *App) studioRunMeter(c ui.C) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	rep := s.report
	if rep == nil {
		return
	}
	total := 1
	for _, sc := range s.doc.Scenes {
		if sc.DurSec > total {
			total = sc.DurSec
		}
	}
	sec := int(rep.Metrics.DurationMs / 1000)
	if sec > total {
		sec = total
	}
	fraction := float32(sec) / float32(total)
	// Keep the meter short: online users, traffic and TPS already live in the KPI
	// strip, and this row must not push the toolbar actions out of a narrow window.
	ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(Space2).Items(ui.Center).Children(func() {
		ui.Slot(c).Grow(1).Shrink(1).MinWidth(Space6 * 3).Height(Space1).Background(theme.Border).Radius(2).Draw(func(d *ui.DrawContext) {
			d.Canvas.Rounded(gfx.Rect{X: d.Rect.X, Y: d.Rect.Y, Width: d.Rect.Width * fraction, Height: d.Rect.Height}, 2, theme.Primary)
		})
		ui.Text(c, l.Progress+" "+strconv.Itoa(int(fraction*100))+"%").FontSize(theme.Metrics.FontSizeS).Shrink(0)
		ui.Text(c, l.Elapsed+" "+strconv.Itoa(sec)+" "+l.UnitSeconds).FontSize(theme.Metrics.FontSizeS).Muted().Shrink(0)
	})
}

func (a *App) studioExportMenu(c ui.C, busy bool) {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	reason := ""
	switch {
	case s.report == nil:
		reason = l.NoReportHint
	case busy:
		reason = l.ExportBusy
	}
	export := ui.Button(c, l.Export).Icon(icons.Download).Outline().Tooltip(l.ExportHint)
	if export.Clicked() {
		s.exportMenu = !s.exportMenu
	}
	ui.Menu(c, export, &s.exportMenu, func(menu *ui.MenuItems) {
		available := reason == ""
		for _, format := range []string{"json", "csv"} {
			label := l.ExportJSON
			if format == "csv" {
				label = l.ExportCSV
			}
			item := menu.Item(label).Icon(icons.FileText)
			if !available {
				item = item.Disabled(true).Description(reason)
			}
			if item.Clicked() {
				rep := *s.report
				kind := format
				c.After(func() { a.studioExportRun(rep, kind) })
			}
		}
	})
}

// studioReadinessLine answers "can I start now, and what is missing" before a click.
func (a *App) studioReadinessLine(c ui.C, ready studioReadiness, busy bool) {
	if busy {
		return
	}
	theme, l, s := c.Theme(), &a.S.LoadTestPro, &a.loadStudio
	// invalid parameters first: they are the reason the primary button is dead.
	if len(ready.invalid) > 0 {
		sc := s.doc.Scenes[ready.invalid[0]]
		a.studioSceneChips(c, ready.invalid, fmt.Sprintf(l.InvalidCount, len(ready.invalid)),
			strings.Join(studioSceneIssues(l, &sc), " · "))
		return
	}
	if len(ready.runnable) == 0 {
		return
	}
	ui.Row(c).FillWidth().Shrink(0).Gap(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf(l.RunCount, len(ready.runnable))).FontSize(theme.Metrics.FontSizeS).Muted().Shrink(0)
		if len(ready.skipped) > 0 {
			a.studioSceneChips(c, ready.skipped, fmt.Sprintf(l.SkipCount, len(ready.skipped)), l.SceneNoAPI)
		}
	})
}

func (a *App) studioSceneChips(c ui.C, indexes []int, lead, reason string) {
	theme, s := c.Theme(), &a.loadStudio
	ui.Row(c).Grow(1).MinWidth(0).Gap(Space1).Items(ui.Center).Children(func() {
		ui.Text(c, lead).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger).Shrink(1).MinWidth(0).Ellipsis()
		shown := indexes
		if len(shown) > studioMaxChips {
			shown = shown[:studioMaxChips]
		}
		for i, index := range shown {
			kc := c.KeyInt(i)
			name := s.doc.Scenes[index].Name
			chip := ui.ButtonBase(kc, name).Shrink(1).MinWidth(Space6 * 3).Height(theme.Metrics.ControlHeight - 4).PadX(Space1).
				Radius(theme.Metrics.RadiusControl).Tooltip(reason).
				Hover(ui.Look{}.Background(theme.Hover)).Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
			chip.Children(func() {
				ui.Icon(kc, icons.TriangleAlert).Size(Space3, Space3).Color(theme.Danger).Shrink(0)
				ui.Text(kc, name).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger).Ellipsis()
			})
			if chip.Clicked() {
				c.After(func() { a.studioSelectScene(index) })
			}
		}
		if extra := len(indexes) - len(shown); extra > 0 {
			ui.Text(c, "+"+strconv.Itoa(extra)).FontSize(theme.Metrics.FontSizeS).Muted().Shrink(0)
		}
		ui.Spacer(c).Grow(1)
	})
}

func (a *App) loadStudioSceneList(c ui.C) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	ui.Column(c).Width(studioSidebarWidth).Shrink(0).FillHeight().Background(theme.Muted).
		Border(1, theme.Border.WithAlpha(0.65)).Children(func() {
		ui.Column(c).FillWidth().Pad(Space3).Gap(Space2).Children(func() {
			a.studioSidebarHeader(c, icons.Rocket, l.Title, func() {
				if ui.Button(c, l.NewScene).Icon(icons.Plus).IconOnly().Tooltip(l.NewSceneHint).Clicked() {
					c.After(func() { a.addStudioScene() })
				}
			})
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Children(func() {
				for i := range s.doc.Scenes {
					a.studioSceneRow(c, i)
				}
			})
		})
	})
}

func (a *App) studioSceneRow(c ui.C, index int) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	sc := &s.doc.Scenes[index]
	name := sc.Name
	selected := s.selected == index
	ui.Row(c.KeyInt(index)).FillWidth().Shrink(0).Gap(Space1).Items(ui.Center).Children(func() {
		row := ui.ButtonBase(c, name).Grow(1).MinWidth(0).Pad(Space2).Gap(Space2).Justify(ui.Start).
			Radius(theme.Metrics.RadiusControl).
			Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Muted)).
			Focus(ui.Look{}.Ring(2, theme.Ring)).Tooltip(name + " · " + studioSceneSummary(l, *sc)).Transition()
		if selected {
			row.Background(theme.Card).Border(1, theme.Primary.WithAlpha(0.30))
		}
		row.Children(func() {
			if selected {
				ui.Slot(c).Absolute().Left(0).Top(Space2).Bottom(Space2).Width(2).Background(theme.Primary)
			}
			ui.Text(c, name).Grow(1).MinWidth(0).Ellipsis().Weight(themes.WeightSemibold)
		})
		if row.Clicked() {
			c.After(func() { a.studioSelectScene(index) })
		}
		more := ui.Button(c, l.SceneActions).Icon(icons.Ellipsis).IconOnly().Ghost().Tooltip(l.SceneActions)
		open := s.sceneMenu(index)
		if more.Clicked() {
			*open = !*open
		}
		actions := func(menu *ui.MenuItems) { a.studioSceneMenu(c, menu, index) }
		ui.Menu(c, more, open, actions)
		ui.ContextMenu(c, row, actions)
	})
}

func (s *loadStudioState) sceneMenu(index int) *bool {
	if s.sceneMenus == nil {
		s.sceneMenus = map[int]*bool{}
	}
	open, ok := s.sceneMenus[index]
	if !ok {
		open = new(bool)
		s.sceneMenus[index] = open
	}
	return open
}

func (a *App) studioSceneMenu(c ui.C, menu *ui.MenuItems, index int) {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	if menu.Item(l.NewScene).Icon(icons.Plus).Clicked() {
		c.After(func() { a.addStudioScene() })
	}
	menu.Separator()
	item := menu.Item(l.DeleteScene).Icon(icons.Trash2).Destructive()
	if len(s.doc.Scenes) < 2 {
		item = item.Disabled(true).Description(l.KeepOneScene)
	}
	if item.Clicked() {
		c.After(func() {
			s.confirm = index
			s.confirmOpen = true
		})
	}
}

func (a *App) loadStudioDeleteDialog(c ui.C) {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	ui.Modal(c, &s.confirmOpen, l.DeleteScene, func() {
		ui.Wrap(c, l.ConfirmDelete)
		if s.confirm >= 0 && s.confirm < len(s.doc.Scenes) {
			ui.Text(c, s.doc.Scenes[s.confirm].Name).Bold().Ellipsis()
		}
	}, func() {
		if ui.Button(c, a.S.Common.Cancel).Outline().Clicked() {
			s.confirmOpen = false
		}
		if ui.Button(c, a.S.Common.Delete).Destructive().Clicked() {
			index := s.confirm
			c.After(func() {
				s.confirmOpen = false
				a.deleteStudioScene(index)
			})
		}
	})
}

func (a *App) studioSelectScene(index int) {
	s := &a.loadStudio
	s.selected = index
	s.view = "setup"
	s.openAPI = -1
}

func (a *App) addStudioScene() {
	s := &a.loadStudio
	base := studioDefaultScene(a.S.LoadTestPro.Title)
	base.Name = a.S.LoadTestPro.Title + " " + strconv.Itoa(len(s.doc.Scenes)+1)
	s.doc.Scenes = append(s.doc.Scenes, base)
	s.selected = len(s.doc.Scenes) - 1
	s.view = "setup"
	s.openAPI = -1
	s.sceneMenus = nil
}

func (a *App) deleteStudioScene(index int) {
	s := &a.loadStudio
	if len(s.doc.Scenes) < 2 || index < 0 || index >= len(s.doc.Scenes) {
		return
	}
	s.doc.Scenes = append(s.doc.Scenes[:index], s.doc.Scenes[index+1:]...)
	if s.selected >= len(s.doc.Scenes) {
		s.selected = len(s.doc.Scenes) - 1
	}
	s.openAPI = -1
	s.sceneMenus = nil
	// the buffers key on field addresses, and deleting shifts every later scene.
	s.numBufs = map[*int]*studioNumField{}
}

func (a *App) loadStudioSetup(c ui.C, previewRight bool) {
	s := &a.loadStudio
	if s.selected < 0 || s.selected >= len(s.doc.Scenes) {
		return
	}
	sc := &s.doc.Scenes[s.selected]
	editor := func() {
		a.studioNameSection(c, sc)
		a.studioAPISection(c, sc)
		a.studioLoadSection(c, sc)
	}
	if previewRight {
		ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).FillWidth().Children(func() {
			ui.Scroll(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Scrollbars().Children(func() {
				ui.Column(c).FillWidth().Pad(Space3).Gap(Space3).Children(editor)
			})
			ui.Divider(c).Vertical()
			ui.Scroll(c).Width(studioPreviewWidth).Shrink(0).MinHeight(0).FillHeight().Scrollbars().Children(func() {
				ui.Column(c).FillWidth().Pad(Space3).Gap(Space3).Children(func() {
					a.studioPreviewSections(c, sc)
				})
			})
		})
		return
	}
	ui.Scroll(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Pad(Space3).Gap(Space3).Children(func() {
			editor()
			a.studioPreviewSections(c, sc)
		})
	})
}

func (a *App) studioNameSection(c ui.C, sc *studioScene) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		ui.Text(c, l.SceneName).FontSize(theme.Metrics.FontSizeS).Muted()
		ui.TextField(c, &sc.Name, l.SceneName, l.SceneName).FillWidth().MaxWidth(Space6 * 16)
	})
	issues := studioSceneIssues(l, sc)
	if len(issues) > 0 && len(studioSendableAPIs(*sc)) > 0 {
		ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
			ui.Icon(c, icons.TriangleAlert).Size(Space3, Space3).Color(theme.Danger).Shrink(0)
			ui.Wrap(c, strings.Join(issues, " · ")).Grow(1).MinWidth(0).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger)
		})
	}
}

func (a *App) studioAPISection(c ui.C, sc *studioScene) {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	studioSectionHeader(c, l.APISection, l.APIsHint, func() {
		if ui.Button(c, l.AddAPI).Icon(icons.Plus).Outline().Tooltip(l.AddAPI).Clicked() {
			c.After(func() {
				s.pickOpen = true
				s.resetStudioPicker()
			})
		}
	})
	if len(sc.APIs) == 0 {
		return
	}
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		for i := range sc.APIs {
			a.studioAPIRow(c, sc, i)
		}
	})
}

func (a *App) studioAPIRow(c ui.C, sc *studioScene, index int) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	api := &sc.APIs[index]
	expanded := s.openAPI == index
	name := studioAPIDisplayName(api.Name, api.URL, string(api.Method))
	sendable := strings.TrimSpace(api.URL) != ""
	ui.Row(c.KeyInt(index)).FillWidth().Shrink(0).Gap(Space1).Items(ui.Center).Children(func() {
		row := ui.ButtonBase(c, string(api.Method)+" "+name).Grow(1).MinWidth(0).Pad(Space2).Gap(Space2).Justify(ui.Start).
			Radius(theme.Metrics.RadiusControl).
			Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Muted)).
			Focus(ui.Look{}.Ring(2, theme.Ring)).Tooltip(studioAPITooltip(name, api.URL, l)).Transition()
		if expanded {
			row.Background(a.palette.RailActive)
		}
		row.Children(func() {
			glyph := icons.ChevronRight
			if expanded {
				glyph = icons.ChevronDown
			}
			ui.Icon(c, glyph).Size(compactIconSize, compactIconSize).Color(theme.MutedForeground)
			a.MethodBadge(c, api.Method)
			ui.Text(c, name).Grow(1).MinWidth(0).Ellipsis()
			if sendable {
				ui.Text(c, api.URL).Grow(2).MinWidth(0).Ellipsis().
					FontSize(theme.Metrics.FontSizeS).Muted()
			} else {
				ui.Row(c).Shrink(0).Gap(Space1).Items(ui.Center).Children(func() {
					ui.Icon(c, icons.TriangleAlert).Size(Space3, Space3).Color(theme.Danger)
					ui.Text(c, l.APIUnsendable).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger)
				})
			}
		})
		if row.Clicked() {
			c.After(func() {
				if expanded {
					s.openAPI = -1
				} else {
					s.openAPI = index
				}
			})
		}
		up := ui.Button(c, l.MoveUp).Icon(icons.ChevronUp).IconOnly().Ghost().Tooltip(l.MoveUp)
		if index == 0 {
			up = up.Disabled(true)
		}
		if up.Clicked() {
			c.After(func() {
				if index > 0 {
					sc.APIs[index-1], sc.APIs[index] = sc.APIs[index], sc.APIs[index-1]
					s.openAPI = index - 1
				}
			})
		}
		down := ui.Button(c, l.MoveDown).Icon(icons.ChevronDown).IconOnly().Ghost().Tooltip(l.MoveDown)
		if index == len(sc.APIs)-1 {
			down = down.Disabled(true)
		}
		if down.Clicked() {
			c.After(func() {
				if index < len(sc.APIs)-1 {
					sc.APIs[index+1], sc.APIs[index] = sc.APIs[index], sc.APIs[index+1]
					s.openAPI = index + 1
				}
			})
		}
		if ui.Button(c, l.RemoveAPI).Icon(icons.Trash2).IconOnly().Ghost().Tooltip(l.RemoveAPI).Clicked() {
			c.After(func() {
				sc.APIs = append(sc.APIs[:index], sc.APIs[index+1:]...)
				s.openAPI = -1
			})
		}
	})
	if !expanded {
		return
	}
	ui.Row(c.Key("detail")).FillWidth().Shrink(0).Children(func() {
		ui.Slot(c).Width(2).FillHeight().Background(theme.Primary).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Pad(Space3).Gap(Space2).Background(theme.Muted).Children(func() {
			ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				a.MethodBadge(c, api.Method)
				ui.Text(c, l.Editing).FontSize(theme.Metrics.FontSizeS).Weight(themes.WeightSemibold).Grow(1).MinWidth(0).Ellipsis()
				if ui.Button(c, l.Collapse).Icon(icons.ChevronUp).IconOnly().Ghost().Tooltip(l.Collapse).Clicked() {
					c.After(func() { s.openAPI = -1 })
				}
			})
			ui.Row(c).FillWidth().Gap(Space2).Items(ui.End).Children(func() {
				ui.Column(c).Grow(2).MinWidth(0).Gap(Space1).Children(func() {
					ui.Text(c, l.ReqName).FontSize(theme.Metrics.FontSizeS).Muted()
					ui.TextField(c, &api.Name, l.ReqName, name).FillWidth()
				})
				ui.Column(c).Shrink(0).Gap(Space1).Children(func() {
					ui.Text(c, l.ReqMethod).FontSize(theme.Metrics.FontSizeS).Muted()
					ui.Select(c, &api.Method, model.Methods, requestMethodLabel).Width(Space6 * 4)
				})
			})
			ui.Column(c).FillWidth().Gap(Space1).Children(func() {
				ui.Text(c, l.ReqURL).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.TextField(c, &api.URL, l.ReqURL, "https://example.test/api").FillWidth()
			})
			ui.Text(c, l.ReqParams).Bold().FontSize(theme.Metrics.FontSizeS)
			// column headers must differ from the row checkbox label ("键"), and the
			// request editor's own wording is what users see for the same fields.
			s.paramTable.requestStyle = true
			a.kvTableWithLabels(c, &s.paramTable, &api.Params, "", a.S.Request.ParamName, a.S.Request.ParamValue, "", a.S.Request.AddParam)
			ui.Text(c, l.ReqHeaders).Bold().FontSize(theme.Metrics.FontSizeS)
			s.headerTable.requestStyle = true
			a.kvTableWithLabels(c, &s.headerTable, &api.Headers, "", a.S.Request.HeaderName, a.S.Request.HeaderValue, "", a.S.Request.AddHeader)
			ui.Text(c, l.ReqBody).Bold().FontSize(theme.Metrics.FontSizeS)
			ui.TextArea(c, &api.Body.Text, l.ReqBody, "{}").FillWidth().Height(Space6 * 4)
			ui.Row(c).FillWidth().Gap(Space4).Items(ui.End).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
					ui.Text(c, l.ReqAuth).FontSize(theme.Metrics.FontSizeS).Muted()
					authKinds := []model.AuthType{model.AuthNone, model.AuthBearer, model.AuthBasic, model.AuthAPIKey}
					ui.Select(c, &api.Auth.Type, authKinds, a.requestAuthTypeLabel).FillWidth()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
					ui.Text(c, l.ReqWait).FontSize(theme.Metrics.FontSizeS).Muted()
					wait := strconv.Itoa(api.WaitMs)
					ui.TextField(c, &wait, l.ReqWait, "0").FillWidth()
					if v, err := strconv.Atoi(wait); err == nil {
						api.WaitMs = v
					}
				})
			})
			ui.Wrap(c, l.APIExpandedHint).FillWidth().FontSize(theme.Metrics.FontSizeS).Muted()
		})
	})
}

func (a *App) studioLoadSection(c ui.C, sc *studioScene) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	studioSectionHeader(c, l.ThreadMode, studioModeDesc(l, sc.Mode), nil)
	modes := []loadtest.LoadMode{loadtest.ModeFixed, loadtest.ModeRampUp, loadtest.ModeStairs, loadtest.ModeSpike}
	names := []string{l.ModeFixed, l.ModeRamp, l.ModeStairs, l.ModeSpike}
	descs := []string{l.ModeDescFixed, l.ModeDescRamp, l.ModeDescStairs, l.ModeDescSpike}
	ui.Row(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		for i, mode := range modes {
			chosen, name := mode, names[i]
			btn := ui.Button(c.KeyInt(i), name).Tooltip(descs[i])
			// the tick icon marks the active profile so the choice is not colour-only.
			if sc.Mode == chosen {
				btn = btn.Icon(icons.Check).Background(theme.Primary).Color(theme.PrimaryForeground)
			} else {
				btn = btn.Icon(icons.Circle).Outline()
			}
			if btn.Clicked() {
				c.After(func() { sc.Mode = chosen })
			}
		}
	})
	core, modeParams, secondary := studioParams(l, sc)
	ui.Row(c).FillWidth().Shrink(0).Gap(Space3).Items(ui.Start).Children(func() {
		for _, p := range core {
			a.studioParamField(c, p)
		}
		for _, p := range secondary {
			a.studioParamField(c, p)
		}
	})
	if len(modeParams) > 0 {
		ui.Row(c).FillWidth().Shrink(0).Gap(Space3).Items(ui.Start).Children(func() {
			for _, p := range modeParams {
				a.studioParamField(c, p)
			}
		})
	}
	presets := []struct {
		name       string
		users, sec int
	}{
		{l.PresetDaily, 5, 30}, {l.PresetSmall, 20, 60}, {l.PresetPeak, 100, 300},
	}
	ui.Row(c).FillWidth().Shrink(0).Gap(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, l.Presets).FontSize(theme.Metrics.FontSizeS).Muted().Shrink(0)
		apis := len(studioSendableAPIs(*sc))
		for i, preset := range presets {
			name, users, sec := preset.name, preset.users, preset.sec
			tip := fmt.Sprintf(studioSummaryFor(l, sc.Mode), users, sec, apis)
			if ui.Button(c.KeyInt(i), name).Outline().Tooltip(tip).Clicked() {
				c.After(func() {
					sc.Users = users
					sc.DurSec = sec
				})
			}
		}
	})
	ui.Wrap(c, l.GraceHint).FillWidth().FontSize(theme.Metrics.FontSizeS).Muted()
}

func (a *App) studioParamField(c ui.C, p studioParam) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	ui.Column(c).Grow(1).MinWidth(0).MaxWidth(Space6 * 8).Gap(Space1).Children(func() {
		ui.Text(c, p.label).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
		ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
			a.studioNumber(c, p.label, p.value, "0")
			ui.Text(c, p.unit).FontSize(theme.Metrics.FontSizeS).Muted().Shrink(0)
		})
		if problem := p.problem(l); problem != "" {
			ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.TriangleAlert).Size(Space3, Space3).Color(theme.Danger).Shrink(0)
				ui.Text(c, problem).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger).Grow(1).MinWidth(0).Ellipsis()
			})
		}
	})
}

type studioNumField struct {
	text string
	last int
}

func (a *App) studioNumber(c ui.C, label string, value *int, placeholder string) {
	s := &a.loadStudio
	f, ok := s.numBufs[value]
	if !ok {
		f = &studioNumField{text: strconv.Itoa(*value), last: *value}
		s.numBufs[value] = f
	}
	if f.last != *value {
		f.text = strconv.Itoa(*value)
		f.last = *value
	}
	ui.TextField(c, &f.text, label, placeholder).Grow(1).MinWidth(0)
	if v, err := strconv.Atoi(f.text); err == nil {
		*value = v
		f.last = v
	}
}

func studioModeDesc(l *i18n.LoadTestPro, mode loadtest.LoadMode) string {
	switch mode {
	case loadtest.ModeRampUp:
		return l.ModeDescRamp
	case loadtest.ModeStairs:
		return l.ModeDescStairs
	case loadtest.ModeSpike:
		return l.ModeDescSpike
	default:
		return l.ModeDescFixed
	}
}

func studioUsersLabel(l *i18n.LoadTestPro, mode loadtest.LoadMode) string {
	if mode == loadtest.ModeFixed {
		return l.Users
	}
	return l.UsersTarget
}

func studioModeName(l *i18n.LoadTestPro, mode loadtest.LoadMode) string {
	switch mode {
	case loadtest.ModeRampUp:
		return l.ModeRamp
	case loadtest.ModeStairs:
		return l.ModeStairs
	case loadtest.ModeSpike:
		return l.ModeSpike
	default:
		return l.ModeFixed
	}
}

func (a *App) studioPreviewSections(c ui.C, sc *studioScene) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	studioSectionHeader(c, l.CurveTitle, l.CurveHint, func() {
		ui.Text(c, studioModeName(l, sc.Mode)).FontSize(theme.Metrics.FontSizeS).Muted()
	})
	a.studioCurve(c, *sc)
	ui.Wrap(c, studioPlanLine(l, *sc)).FillWidth().FontSize(theme.Metrics.FontSizeS)
	apis := len(studioSendableAPIs(*sc))
	studioDetail(c, l.PeakUsers, strconv.Itoa(studioThreadGroup(*sc).MaxConcurrency())+" "+l.UnitUsers)
	studioDetail(c, l.APISection, strconv.Itoa(apis)+" "+l.ColAPI)
}

// studioCurve plots the scene with the engine's own scheduler, so the preview and the
// run agree. Every second is a horizontal run that ends where its riser starts, which
// keeps stair corners connected at any width, and the axis keeps PreviewAxisMax's
// headroom so a fixed line never sits on the border.
func (a *App) studioCurve(c ui.C, sc studioScene) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	tg := studioThreadGroup(sc)
	span := sc.DurSec
	if span < 1 {
		span = 1
	}
	axis := loadtest.PreviewAxisMax(tg.MaxConcurrency())
	phases := loadtest.PreviewPhaseSeconds(tg)
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Height(Space6 * 6).Gap(Space1).Children(func() {
			ui.Column(c).Width(Space6 * 3).Shrink(0).FillHeight().Children(func() {
				ui.Text(c, strconv.Itoa(axis)+" "+l.UnitUsers).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Spacer(c)
				ui.Text(c, strconv.Itoa(axis/2)).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Spacer(c)
				ui.Text(c, "0").FontSize(theme.Metrics.FontSizeS).Muted()
			})
			ui.Slot(c).Grow(1).MinWidth(0).FillHeight().Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).
				Draw(func(d *ui.DrawContext) {
					r := d.Rect.Inset(gfx.Insets{Top: Space2, Right: Space2, Bottom: Space2, Left: Space2})
					if r.Width <= 4 || r.Height <= 4 {
						return
					}
					for _, frac := range []float32{0, 0.5, 1} {
						d.Canvas.Fill(gfx.Rect{X: r.X, Y: r.Y + r.Height*frac, Width: r.Width, Height: 1}, theme.Border.WithAlpha(0.7))
					}
					if len(phases) <= studioMaxPhaseMarks {
						for _, sec := range phases {
							x := r.X + r.Width*float32(sec)/float32(span)
							d.Canvas.Fill(gfx.Rect{X: x, Y: r.Y, Width: 1, Height: r.Height}, theme.Primary.WithAlpha(0.22))
						}
					}
					samples := int(r.Width)
					if samples > 400 {
						samples = 400
					}
					if samples < 8 {
						return
					}
					yOf := func(vu int) float32 {
						return r.Y + r.Height - r.Height*float32(vu)/float32(axis)
					}
					prevX := r.X
					prevY := yOf(loadtest.ComputeTargetVUs(tg, 0))
					for i := 1; i <= samples; i++ {
						x := r.X + r.Width*float32(i)/float32(samples)
						sec := span * i / samples
						y := yOf(loadtest.ComputeTargetVUs(tg, time.Duration(sec)*time.Second))
						d.Canvas.Fill(gfx.Rect{X: prevX, Y: prevY, Width: max(1, x-prevX), Height: 2}, theme.Primary)
						if y != prevY {
							lo, hi := prevY, y
							if hi < lo {
								lo, hi = hi, lo
							}
							d.Canvas.Fill(gfx.Rect{X: x - 1, Y: lo, Width: 2, Height: max(1, hi-lo)}, theme.Primary)
						}
						prevX, prevY = x, y
					}
				})
		})
		ui.Row(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
			ui.Spacer(c).Width(Space6 * 3)
			ui.Text(c, "0 "+l.UnitSeconds).FontSize(theme.Metrics.FontSizeS).Muted()
			ui.Spacer(c).Grow(1)
			if span >= 8 {
				ui.Text(c, strconv.Itoa(span/2)+" "+l.UnitSeconds).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Spacer(c).Grow(1)
			}
			ui.Text(c, strconv.Itoa(span)+" "+l.UnitSeconds).FontSize(theme.Metrics.FontSizeS).Muted()
		})
	})
}

func (a *App) loadStudioResults(c ui.C) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	if s.report == nil {
		ui.Column(c).Grow(1).MinHeight(0).Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, icons.Gauge).Size(Space6, Space6).Color(theme.MutedForeground)
			ui.Text(c, l.NoReportHint).Weight(themes.WeightSemibold)
			ui.Text(c, l.TrendHint).FontSize(theme.Metrics.FontSizeS).Muted()
		})
		return
	}
	rep := s.report
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Gap(Space3).Pad(Space3).PadX(Space4).Children(func() {
		a.studioKPIStrip(c, rep)
		a.studioTextTabs(c, []string{l.TabTrend, l.TabReport, l.TabResults, l.TabSummary}, s.resultTab, func(i int) {
			s.resultTab = i
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Gap(Space4).PadBottom(Space4).Children(func() {
				switch s.resultTab {
				case 1:
					a.studioReport(c, rep)
				case 2:
					a.studioResults(c, rep)
				case 3:
					a.studioSummary(c, rep)
				default:
					a.studioTrend(c, rep)
					a.studioRunStatus(c, rep)
				}
			})
		})
	})
}

func (a *App) studioKPIStrip(c ui.C, rep *loadtest.Report) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	m := rep.Metrics
	cells := []struct{ label, value, sub string }{
		{l.TotalRequests, strconv.FormatInt(m.TotalRequests, 10), l.Success + " " + strconv.FormatInt(m.SuccessCount, 10)},
		{l.OnlineNow, strconv.Itoa(rep.ActiveVUs), l.PeakUsers + " " + strconv.Itoa(m.PeakVUs)},
		{l.TPS, fmtInt(m.TPS), l.Traffic + " " + formatStatsBytes(m.TotalBytes)},
		{l.AvgMs, fmtInt(m.AvgMs) + " ms", l.P95Ms + " " + fmtInt(m.P95Ms) + " ms"},
		{l.Failed, strconv.FormatInt(m.ErrorCount, 10), l.ErrorRate + " " + strconv.FormatFloat(m.ErrorRate*100, 'f', 2, 64) + "%"},
	}
	ui.Row(c).FillWidth().Shrink(0).Children(func() {
		for i, cell := range cells {
			kc := c.KeyInt(i)
			if i > 0 {
				ui.Divider(kc).Vertical()
			}
			ui.Column(kc).Grow(1).MinWidth(0).Gap(Space1).PadX(Space2).Children(func() {
				ui.Text(kc, cell.label).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
				ui.Text(kc, cell.value).Weight(themes.WeightSemibold).FontSize(theme.Metrics.FontSizeL).Ellipsis()
				if cell.sub != "" {
					ui.Text(kc, cell.sub).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
				}
			})
		}
	})
}

func studioLegend(c ui.C, color ui.Color, label string) {
	theme := c.Theme()
	ui.Row(c).Shrink(1).MinWidth(0).Gap(Space1).Items(ui.Center).Children(func() {
		ui.Slot(c).Width(Space3).Shrink(0).Height(Space1).Background(color).Radius(1)
		ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
	})
}

func (a *App) studioTrend(c ui.C, rep *loadtest.Report) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	maxLat, maxTPS := 1.0, 1.0
	for _, p := range rep.Trend {
		if p.AvgLatencyMs > maxLat {
			maxLat = p.AvgLatencyMs
		}
		if p.TPS > maxTPS {
			maxTPS = p.TPS
		}
	}
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ui.Text(c, l.TabTrend).Weight(themes.WeightSemibold).Grow(1).MinWidth(0).Ellipsis()
			studioLegend(c, theme.Primary, l.LegendLatency)
			studioLegend(c, theme.Success, l.LegendTPS)
		})
		sampled := len(rep.Trend) >= 2
		ui.Row(c).FillWidth().Height(Space6 * 8).Gap(Space1).Children(func() {
			ui.Column(c).Width(Space6 * 4).Shrink(0).FillHeight().Children(func() {
				top := "—"
				if sampled {
					top = fmtInt(maxLat) + " ms"
				}
				ui.Text(c, top).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Spacer(c)
				ui.Text(c, "0").FontSize(theme.Metrics.FontSizeS).Muted()
			})
			chart := ui.Row(c).Grow(1).MinWidth(0).FillHeight().Items(ui.Center).Justify(ui.Center).
				Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).
				Draw(func(d *ui.DrawContext) {
					r := d.Rect.Inset(gfx.Insets{Top: Space2, Right: Space2, Bottom: Space2, Left: Space2})
					if !sampled || r.Width <= 4 || r.Height <= 4 {
						return
					}
					for _, frac := range []float32{0, 0.5, 1} {
						d.Canvas.Fill(gfx.Rect{X: r.X, Y: r.Y + r.Height*frac, Width: r.Width, Height: 1}, theme.Border.WithAlpha(0.7))
					}
					drawStudioLine(d, r, rep.Trend, func(p loadtest.TrendPoint) float32 { return float32(p.AvgLatencyMs / maxLat) }, theme.Primary)
					drawStudioLine(d, r, rep.Trend, func(p loadtest.TrendPoint) float32 { return float32(p.TPS / maxTPS) }, theme.Success)
				})
			if !sampled {
				chart.Children(func() {
					ui.Wrap(c, l.TrendEmpty).Muted().FontSize(theme.Metrics.FontSizeS)
				})
			}
		})
		ui.Row(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
			ui.Spacer(c).Width(Space6 * 4)
			ui.Text(c, "0 "+l.UnitSeconds).FontSize(theme.Metrics.FontSizeS).Muted()
			ui.Spacer(c).Grow(1)
			if sampled {
				ui.Text(c, strconv.Itoa(len(rep.Trend))+" "+l.UnitSeconds).FontSize(theme.Metrics.FontSizeS).Muted()
			}
		})
	})
}

// drawStudioLine connects samples with short fills because the canvas has no stroke.
func drawStudioLine(d *ui.DrawContext, r gfx.Rect, pts []loadtest.TrendPoint, value func(loadtest.TrendPoint) float32, color ui.Color) {
	last := len(pts) - 1
	if last < 1 {
		return
	}
	step := 1
	if columns := int(r.Width); columns > 0 && last > columns {
		step = last / columns
	}
	if step < 1 {
		step = 1
	}
	point := func(i int) (float32, float32) {
		v := value(pts[i])
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		return r.X + r.Width*float32(i)/float32(last), r.Y + r.Height - r.Height*v
	}
	prevX, prevY := point(0)
	for i := step; i < last; i += step {
		x, y := point(i)
		studioStroke(d, prevX, prevY, x, y, color)
		prevX, prevY = x, y
	}
	endX, endY := point(last)
	studioStroke(d, prevX, prevY, endX, endY, color)
}

func studioStroke(d *ui.DrawContext, x0, y0, x1, y1 float32, color ui.Color) {
	dx, dy := x1-x0, y1-y0
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	steps := int(max(dx, dy))
	if steps < 1 {
		steps = 1
	}
	for i := 0; i <= steps; i++ {
		t := float32(i) / float32(steps)
		d.Canvas.Fill(gfx.Rect{X: x0 + (x1-x0)*t - 1, Y: y0 + (y1-y0)*t - 1, Width: 2, Height: 2}, color)
	}
}

func (a *App) studioRunStatus(c ui.C, rep *loadtest.Report) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	status, glyph := l.StatusDone, icons.CircleCheck
	if s.runJob != nil {
		status, glyph = l.StatusRunning, icons.Activity
	} else if rep.Stopped {
		status, glyph = l.StatusStopped, icons.CircleX
	}
	sec := int(rep.Metrics.DurationMs / 1000)
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ui.Icon(c, glyph).Size(compactIconSize, compactIconSize).Color(theme.Primary).Shrink(0)
			ui.Text(c, l.RunStatus).Weight(themes.WeightSemibold).Grow(1).MinWidth(0).Ellipsis()
			ui.Text(c, status).FontSize(theme.Metrics.FontSizeS).Shrink(0)
		})
		if mode := studioModeLine(s.doc.Scenes, l); mode != "" {
			studioDetail(c, l.ModeLine, mode)
		}
		studioDetail(c, l.StartAt, rep.StartedAt.Format("15:04:05"))
		studioDetail(c, l.Elapsed, strconv.Itoa(sec)+" "+l.UnitSeconds)
		studioDetail(c, l.OnlineUsers, strconv.Itoa(rep.ActiveVUs)+" / "+strconv.Itoa(rep.Metrics.PeakVUs))
		studioDetail(c, l.Traffic, formatStatsBytes(rep.Metrics.TotalBytes))
	})
}

func studioModeLine(scenes []studioScene, l *i18n.LoadTestPro) string {
	parts := make([]string, 0, len(scenes))
	for _, sc := range scenes {
		if len(studioSendableAPIs(sc)) == 0 {
			continue
		}
		parts = append(parts, sc.Name+" "+studioModeName(l, sc.Mode)+" · "+strconv.Itoa(sc.Users)+" "+l.UnitUsers)
	}
	return strings.Join(parts, "  |  ")
}

func (a *App) studioReport(c ui.C, rep *loadtest.Report) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			ui.Text(c, l.ColAPI).FontSize(theme.Metrics.FontSizeS).Weight(themes.WeightSemibold).Muted().Grow(2).MinWidth(0).Ellipsis()
			ui.Text(c, l.ColCount).FontSize(theme.Metrics.FontSizeS).Weight(themes.WeightSemibold).Muted().Width(Space6 * 3).Shrink(0)
			ui.Text(c, l.ColFail).FontSize(theme.Metrics.FontSizeS).Weight(themes.WeightSemibold).Muted().Width(Space6 * 3).Shrink(0)
			ui.Text(c, l.ColAvg).FontSize(theme.Metrics.FontSizeS).Weight(themes.WeightSemibold).Muted().Width(Space6 * 3).Shrink(0)
			ui.Text(c, l.ColMax).FontSize(theme.Metrics.FontSizeS).Weight(themes.WeightSemibold).Muted().Width(Space6 * 3).Shrink(0)
		})
		ui.Divider(c)
		if len(rep.APIs) == 0 {
			ui.Text(c, l.ResultsEmpty).Muted()
			return
		}
		for i, api := range rep.APIs {
			kc := c.KeyInt(i)
			title := api.Method + " " + api.Name
			ui.Row(kc).FillWidth().Gap(Space2).Items(ui.Center).Hit(ui.ID(kc), title).Tooltip(title).Children(func() {
				ui.Text(kc, title).Grow(2).MinWidth(0).Ellipsis()
				ui.Text(kc, strconv.FormatInt(api.Total, 10)).Width(Space6 * 3).Shrink(0)
				fail := ui.Text(kc, strconv.FormatInt(api.Fail, 10)).Width(Space6 * 3).Shrink(0)
				if api.Fail > 0 {
					fail.Color(theme.Danger)
				}
				ui.Text(kc, fmtInt(api.AvgMs)+"ms").Width(Space6 * 3).Shrink(0)
				ui.Text(kc, fmtInt(api.MaxMs)+"ms").Width(Space6 * 3).Shrink(0)
			})
		}
	})
}

func (a *App) studioResults(c ui.C, rep *loadtest.Report) {
	l, theme := &a.S.LoadTestPro, c.Theme()
	caption := theme.Metrics.FontSizeS
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			ui.Text(c, l.ColTime).FontSize(caption).Weight(themes.WeightSemibold).Muted().Width(Space6 * 4).Shrink(0)
			ui.Text(c, l.ColVU).FontSize(caption).Weight(themes.WeightSemibold).Muted().Width(Space6 * 3).Shrink(0)
			ui.Text(c, l.ColAPI).FontSize(caption).Weight(themes.WeightSemibold).Muted().Grow(2).MinWidth(0).Ellipsis()
			ui.Text(c, l.ColCode).FontSize(caption).Weight(themes.WeightSemibold).Muted().Width(Space6 * 2).Shrink(0)
			ui.Text(c, l.ColAvg).FontSize(caption).Weight(themes.WeightSemibold).Muted().Width(Space6 * 3).Shrink(0)
			ui.Text(c, l.ColNote).FontSize(caption).Weight(themes.WeightSemibold).Muted().Grow(1).MinWidth(0).Ellipsis()
		})
		ui.Divider(c)
		if len(rep.ResultTree) == 0 {
			ui.Text(c, l.ResultsEmpty).Muted()
			return
		}
		// every sample becomes a widget row, so only the newest ones are painted.
		start := 0
		if over := len(rep.ResultTree) - studioResultsPaintCap; over > 0 {
			start = over
			ui.Text(c, l.ResultsShown+" "+strconv.Itoa(len(rep.ResultTree)-over)+"/"+strconv.Itoa(len(rep.ResultTree))).
				FontSize(caption).Muted()
		}
		for i := start; i < len(rep.ResultTree); i++ {
			smp := rep.ResultTree[i]
			ui.Row(c.KeyInt(i)).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(c, smp.Timestamp.Format("15:04:05")).Width(Space6 * 4).Shrink(0).FontSize(caption).Muted()
				ui.Text(c, l.ColVU+" "+strconv.Itoa(smp.VUID)).Width(Space6 * 3).Shrink(0).FontSize(caption)
				ui.Text(c, smp.StepName).Grow(2).MinWidth(0).Ellipsis()
				ui.Text(c, strconv.Itoa(smp.StatusCode)).Width(Space6 * 2).Shrink(0).Color(a.palette.StatusColor(theme, smp.StatusCode))
				ui.Text(c, fmtInt(smp.LatencyMs)+"ms").Width(Space6 * 3).Shrink(0)
				if smp.Error != "" {
					ui.Wrap(c, smp.Error).Grow(1).MinWidth(0).FontSize(caption).Color(theme.Danger)
					return
				}
				ui.Text(c, formatStatsBytes(int64(smp.Bytes))).Grow(1).MinWidth(0).Ellipsis().
					FontSize(caption).Muted()
			})
		}
	})
}

const studioResultsPaintCap = 400

func (a *App) studioSummary(c ui.C, rep *loadtest.Report) {
	l, theme := &a.S.LoadTestPro, c.Theme()
	m := rep.Metrics
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		ui.Text(c, l.TabSummary).Weight(themes.WeightSemibold).FontSize(themes.FontTitle)
		studioDetail(c, l.SummaryTotal, strconv.FormatInt(m.TotalRequests, 10))
		studioDetail(c, l.SummarySuccessFail, strconv.FormatInt(m.SuccessCount, 10)+" / "+strconv.FormatInt(m.ErrorCount, 10))
		studioDetail(c, l.SummaryDuration, strconv.Itoa(int(m.DurationMs/1000))+" "+l.UnitSeconds)
		studioDetail(c, l.SummaryPeak, strconv.Itoa(m.PeakVUs)+" "+l.UnitUsers)
		studioDetail(c, l.SummaryLatency, "min "+fmtInt(m.MinMs)+" / avg "+fmtInt(m.AvgMs)+" / P95 "+fmtInt(m.P95Ms)+" / max "+fmtInt(m.MaxMs)+" ms")
		studioDetail(c, l.SummaryThroughput, fmtInt(m.TPS)+" TPS")
		ui.Divider(c)
		ui.Text(c, l.SummaryLog).Weight(themes.WeightSemibold).FontSize(theme.Metrics.FontSizeS)
		if len(a.loadStudio.logs) == 0 {
			ui.Text(c, l.LogEmpty).FontSize(theme.Metrics.FontSizeS).Muted()
		}
		for i, line := range a.loadStudio.logs {
			ui.Wrap(c.KeyInt(i), line).FillWidth().FontSize(theme.Metrics.FontSizeS).Muted()
		}
	})
}

func fmtInt(v float64) string { return strconv.Itoa(int(v)) }

const studioCurrentPickKey = "current-tab"

func (a *App) loadStudioPicker(c ui.C) {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	ui.Modal(c, &s.pickOpen, l.PickTitle, func() {
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			tabs := []string{l.PickCollection, l.PickCurrent}
			for i, label := range tabs {
				tab := i
				btn := ui.Button(c.KeyInt(i), label).Small()
				if s.pickTab == tab {
					btn.Background(c.Theme().Primary).Color(c.Theme().PrimaryForeground)
				} else {
					btn.Outline()
				}
				if btn.Clicked() {
					c.After(func() { s.pickTab = tab; s.resetStudioPicker() })
				}
			}
		})
		if s.pickTab == 0 {
			a.studioCollectionPicker(c)
		} else {
			ui.Scroll(c).FillWidth().Height(Space6 * 10).Scrollbars().Children(func() {
				api, ok := a.currentStudioAPI()
				if !ok {
					ui.Text(c, l.PickEmpty).Muted()
					return
				}
				a.studioPickRow(c, studioCurrentPickKey, api)
			})
		}
	}, func() {
		s.syncStudioChecks()
		count := len(s.pickSel)
		ui.Text(c, l.PickSelected+": "+strconv.Itoa(count)).Muted()
		if ui.Button(c, l.PickCancel).Outline().Clicked() {
			c.After(func() { s.pickOpen = false })
		}
		if ui.Button(c, l.PickAdd+" "+strconv.Itoa(count)).Disabled(count == 0).Clicked() {
			c.After(func() { a.addStudioPickedAPIs() })
		}
	})
}

func (a *App) studioCollectionPickNodes() []studioPickNode {
	var nodes []studioPickNode
	nextKey := 0
	var appendItems func(string, []model.Item, int)
	appendItems = func(collectionID string, items []model.Item, depth int) {
		for item := range foldersFirst(items) {
			nextKey++
			n := studioPickNode{
				key: "collection/" + collectionID + "/" + item.ID, name: item.Name,
				depth: depth, rowKey: nextKey, branch: item.Type == model.ItemFolder,
			}
			if item.Request != nil {
				n.api = studioAPIFromRequest(*item.Request)
				n.name, n.url, n.method, n.hasAPI = n.api.Name, n.api.URL, n.api.Method, true
			}
			nodes = append(nodes, n)
			appendItems(collectionID, item.Items, depth+1)
		}
	}
	for _, col := range a.Svc.Collections.List() {
		nextKey++
		nodes = append(nodes, studioPickNode{
			key: "collection/" + col.ID + "/", name: col.Name, rowKey: nextKey, branch: true,
		})
		appendItems(col.ID, col.Items, 1)
	}
	return nodes
}

func (s *loadStudioState) flattenStudioPickNodes(all []studioPickNode) {
	s.pickNodes = s.pickNodes[:0]
	hiddenBelow := -1
	for _, n := range all {
		if hiddenBelow >= 0 && n.depth > hiddenBelow {
			continue
		}
		hiddenBelow = -1
		s.pickNodes = append(s.pickNodes, n)
		if n.branch && s.pickClosed[n.key] {
			hiddenBelow = n.depth
		}
	}
}

func (s *loadStudioState) studioPickTreeNode(i int) ui.TreeNode {
	n := s.pickNodes[i]
	return ui.TreeNode{Depth: n.depth, Branch: n.branch, Expanded: n.branch && !s.pickClosed[n.key]}
}

func (s *loadStudioState) studioPickTreeKey(i int) int      { return s.pickNodes[i].rowKey }
func (s *loadStudioState) studioPickTreeLabel(i int) string { return s.pickNodes[i].name }

func (s *loadStudioState) studioPickCheck(key string) *bool {
	checked, ok := s.pickChecks[key]
	if !ok {
		v := s.pickSel[key]
		checked = &v
		s.pickChecks[key] = checked
	}
	return checked
}

func (a *App) studioCollectionPicker(c ui.C) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	s.flattenStudioPickNodes(a.studioCollectionPickNodes())
	tree := &s.pickTree
	tree.Node, tree.Key = s.studioPickTreeNode, s.studioPickTreeKey
	tree.RowHeight, tree.Indent = theme.Metrics.ControlHeight, Space4
	ui.Column(c).FillWidth().Height(Space6 * 10).Children(func() {
		if len(s.pickNodes) == 0 {
			ui.Text(c, l.PickEmpty).Muted()
			return
		}
		ui.Tree(c, tree, len(s.pickNodes), s.studioPickTreeLabel, func(i int) {
			n := s.pickNodes[i]
			rc := c.KeyInt(n.rowKey)
			if n.branch {
				icon := icons.Folder
				if !s.pickClosed[n.key] {
					icon = icons.FolderOpen
				}
				ui.Row(rc).Grow(1).FillHeight().Gap(Space2).Items(ui.Center).
					HitWith(tree.RowID(i), n.name, gfx.HitOptions{Role: gfx.RoleButton}).Children(func() {
					ui.Icon(rc, icon).Size(compactIconSize, compactIconSize).Color(theme.MutedForeground)
					ui.Text(rc, n.name).Grow(1).MinWidth(0).Ellipsis()
				})
				return
			}
			checked := s.studioPickCheck(n.key)
			ui.Row(rc).Grow(1).FillHeight().Gap(Space2).Items(ui.Center).
				HitWith(tree.RowID(i), n.name, gfx.HitOptions{Role: gfx.RoleCheckbox, Selected: *checked}).Children(func() {
				ui.Checkbox(rc, checked, "")
				ui.Text(rc, string(n.method)).Bold().Color(a.palette.MethodColor(n.method)).FontSize(theme.Metrics.FontSizeS).Shrink(0)
				ui.Text(rc, n.name).Grow(1).MinWidth(0).Ellipsis()
				ui.Text(rc, n.url).Grow(1).MinWidth(0).Muted().FontSize(theme.Metrics.FontSizeS).Ellipsis()
			})
		}).FillWidth().Grow(1).Scrollbars()
	})
	if len(s.pickNodes) == 0 {
		return
	}
	if i, ok := tree.Toggled(); ok {
		n := s.pickNodes[i]
		c.After(func() { s.pickClosed[n.key] = !s.pickClosed[n.key] })
	}
	if i, ok := tree.Chosen(); ok {
		n := s.pickNodes[i]
		c.After(func() {
			if n.branch {
				s.pickClosed[n.key] = !s.pickClosed[n.key]
				return
			}
			checked := s.studioPickCheck(n.key)
			*checked = !*checked
		})
	}
}

func (a *App) studioPickRow(c ui.C, key string, api studioAPI) {
	s := &a.loadStudio
	checked := s.studioPickCheck(key)
	row := ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).PadY(Space1).
		HitWith(ui.ID(c), api.Name, gfx.HitOptions{Role: gfx.RoleCheckbox, Selected: *checked}).Children(func() {
		ui.Checkbox(c, checked, "")
		ui.Text(c, string(api.Method)).Bold().Color(a.palette.MethodColor(api.Method)).FontSize(c.Theme().Metrics.FontSizeS)
		ui.Text(c, api.Name).Grow(1).MinWidth(0).Ellipsis()
		ui.Text(c, api.URL).Grow(1).MinWidth(0).Muted().FontSize(c.Theme().Metrics.FontSizeS).Ellipsis()
	})
	if row.Clicked() {
		c.After(func() { *checked = !*checked })
	}
}

func (s *loadStudioState) resetStudioPicker() {
	s.pickSel = map[string]bool{}
	s.pickChecks = map[string]*bool{}
	s.pickClosed = map[string]bool{}
	s.pickNodes = nil
	s.pickTree = ui.TreeState{}
}

func (s *loadStudioState) syncStudioChecks() {
	for key, ptr := range s.pickChecks {
		if *ptr {
			s.pickSel[key] = true
		} else {
			delete(s.pickSel, key)
		}
	}
}

func (a *App) addStudioPickedAPIs() {
	s := &a.loadStudio
	if s.selected < 0 || s.selected >= len(s.doc.Scenes) {
		s.pickOpen = false
		return
	}
	sc := &s.doc.Scenes[s.selected]
	if s.pickTab == 0 {
		for _, n := range a.studioCollectionPickNodes() {
			if n.hasAPI && s.pickSel[n.key] {
				sc.APIs = append(sc.APIs, n.api)
			}
		}
	} else if api, ok := a.currentStudioAPI(); ok && s.pickSel[studioCurrentPickKey] {
		sc.APIs = append(sc.APIs, api)
	}
	s.pickOpen = false
	s.resetStudioPicker()
	s.openAPI = len(sc.APIs) - 1
}
