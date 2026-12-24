package gui

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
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
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// loadStudioConfigFile is separate from the legacy performance_config.json so
// both load-test views keep their own plans.
const loadStudioConfigFile = "loadstudio_config.json"

const (
	studioSidebarWidth = Space6 * 11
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
	// CollectionID and RequestID link the row back to the saved request it was
	// picked from. The jump button opens that request in the workbench editor,
	// and a run always sends its latest saved content. One-off picks (a draft
	// tab) have no link and keep the snapshot stored here.
	CollectionID string `json:"collectionId,omitempty"`
	RequestID    string `json:"requestId,omitempty"`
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
	loaded           bool
	doc              studioDocument
	saved            studioDocument
	saveErr          string
	selected         int
	view             string // "setup" or "result"
	resultTab        int
	pickOpen         bool
	pickTab          int
	pickSel          map[string]bool
	pickChecks       map[string]*bool
	pickTree         ui.TreeState
	pickNodes        []studioPickNode
	pickClosed       map[string]bool
	numBufs          map[*int]*studioNumField
	sceneMenus       map[int]*bool
	exportMenu       bool
	confirm          int
	confirmOpen      bool
	rename           int
	renameOpen       bool
	renameName       string
	progress         *loadtestProgress
	progressWake     *ui.EffectState[struct{}, int]
	progressSeq      int
	runJob           *loadstudioRunWork
	runEffect        *ui.EffectState[loadtest.Report, *loadstudioRunWork]
	report           *loadtest.Report
	logs             []string
	stopRun          context.CancelFunc
	lastErr          string
	trendInit        bool
	trendShown       [5]bool
	trendPtr         [5]studioChartPtr
	previewPtr       studioChartPtr
	resultQuery      string
	resultFailedOnly bool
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
	s.confirm = -1
	s.rename = -1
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
	// autosave compares against this snapshot, so opening the page writes nothing.
	s.saved = cloneStudioDocument(s.doc)
	s.saveErr = ""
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

// cloneStudioDocument deep-copies the scenes so the autosave snapshot never
// aliases the live slices it is compared with.
func cloneStudioDocument(doc studioDocument) studioDocument {
	out := studioDocument{Version: doc.Version, Scenes: make([]studioScene, len(doc.Scenes))}
	for i, sc := range doc.Scenes {
		cloned := sc
		if sc.APIs != nil {
			cloned.APIs = make([]studioAPI, len(sc.APIs))
			for j, api := range sc.APIs {
				row := api
				row.Params = append([]model.KV(nil), api.Params...)
				row.Headers = append([]model.KV(nil), api.Headers...)
				cloned.APIs[j] = row
			}
		}
		out.Scenes[i] = cloned
	}
	return out
}

// autosaveLoadStudio writes the plan the frame after any edit, so the toolbar
// needs no save button. A failing write is toasted once per distinct error
// instead of every frame.
func (a *App) autosaveLoadStudio() {
	s := &a.loadStudio
	if !s.loaded || reflect.DeepEqual(s.doc, s.saved) {
		return
	}
	if err := saveLoadStudioConfig(s.doc); err != nil {
		if s.saveErr != err.Error() {
			s.saveErr = err.Error()
			a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		}
		return
	}
	s.saveErr = ""
	s.saved = cloneStudioDocument(s.doc)
}

func (a *App) declareLoadStudio(c ui.C) {
	s := &a.loadStudio
	if s.loaded {
		a.autosaveLoadStudio()
	}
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
	g.Steps = a.studioSteps(sc)
	p.ThreadGroups[0] = g
	mirrorLoadTestLegacy(&p)
	return p
}

func (a *App) studioSteps(sc studioScene) []loadtest.Step {
	var steps []loadtest.Step
	for _, api := range studioSendableAPIs(sc) {
		api = a.resolveStudioAPI(api)
		if strings.TrimSpace(api.URL) == "" {
			continue
		}
		req := model.NewRequest(storage.NewID())
		req.Name = api.Name
		req.Method = api.Method
		req.URL = api.URL
		req.Params = append([]model.KV(nil), api.Params...)
		req.Headers = append([]model.KV(nil), api.Headers...)
		req.Body = api.Body
		req.Auth = api.Auth
		wait := api.WaitMs
		if wait < 0 {
			wait = 0
		}
		steps = append(steps, loadtest.Step{ID: storage.NewID(), Name: api.Name, Request: req, ThinkTimeMs: wait})
	}
	return steps
}

// resolveStudioAPI returns the linked collection request's current content, so
// rows and runs always use what the workbench editor last saved. Unlinked or
// deleted requests fall back to the snapshot stored in the scene; the scene's
// own think time always wins.
func (a *App) resolveStudioAPI(api studioAPI) studioAPI {
	if api.CollectionID == "" || api.RequestID == "" {
		return api
	}
	col, ok := a.Svc.Collections.Get(api.CollectionID)
	if !ok {
		return api
	}
	item := model.FindItem(col.Items, api.RequestID)
	if item == nil || item.Request == nil {
		return api
	}
	latest := studioAPIFromRequest(*item.Request)
	latest.CollectionID, latest.RequestID = api.CollectionID, api.RequestID
	latest.WaitMs = api.WaitMs
	return latest
}

// studioJumpToAPI opens the row's request in the workbench editor. A row that
// is not in a collection yet is saved into the workspace collection first, so
// later edits there are what the next run sends.
func (a *App) studioJumpToAPI(sc *studioScene, index int) {
	if sc == nil || index < 0 || index >= len(sc.APIs) {
		return
	}
	api := &sc.APIs[index]
	if api.CollectionID != "" && api.RequestID != "" {
		if col, ok := a.Svc.Collections.Get(api.CollectionID); ok {
			if item := model.FindItem(col.Items, api.RequestID); item != nil && item.Request != nil {
				a.OpenRequest(*item.Request, api.CollectionID)
				return
			}
		}
	}
	shown := a.resolveStudioAPI(*api)
	req := model.NewRequest("")
	req.Name = shown.Name
	req.Method = shown.Method
	req.URL = shown.URL
	req.Params = append([]model.KV(nil), shown.Params...)
	req.Headers = append([]model.KV(nil), shown.Headers...)
	req.Body = shown.Body
	req.Auth = shown.Auth
	colID, err := a.studioWorkspaceCollection()
	if err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		a.OpenRequest(req, "")
		return
	}
	saved, err := a.Svc.Collections.SaveRequest(colID, "", req)
	if err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		a.OpenRequest(req, "")
		return
	}
	api.CollectionID, api.RequestID = colID, saved.ID
	a.OpenRequest(saved, colID)
}

func (a *App) studioWorkspaceCollection() (string, error) {
	if id := a.workspaceCollectionID(); id != "" {
		return id, nil
	}
	col, err := a.Svc.Collections.Create(a.S.Collections.WorkspaceDefaultName)
	if err != nil {
		return "", err
	}
	return col.ID, nil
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

// startLoadStudio runs only the selected scene: the studio follows whatever
// scene is highlighted in the list, so starting never surprises by firing
// sibling scenes too.
func (a *App) startLoadStudio() {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	s.lastErr = ""
	sc, ok := a.selectedStudioScene()
	if !ok {
		s.lastErr = l.NeedAPI
		return
	}
	if issues := studioSceneIssues(l, sc); len(issues) > 0 {
		s.lastErr = strings.Join(issues, " · ")
		return
	}
	apis := studioSendableAPIs(*sc)
	if len(apis) == 0 {
		s.lastErr = l.NeedAPI
		return
	}
	scene := *sc
	scene.APIs = apis
	stopCtx, cancel := context.WithCancel(context.Background())
	s.stopRun = cancel
	s.view = "result"
	s.report = nil
	s.logs = nil
	a.studioLog("start", []studioScene{scene})
	s.runJob = &loadstudioRunWork{plan: a.scenePlan(scene), sender: a.Svc.Requests, stop: stopCtx, progress: a.loadStudioBox()}
}

func (a *App) selectedStudioScene() (*studioScene, bool) {
	s := &a.loadStudio
	if s.selected < 0 || s.selected >= len(s.doc.Scenes) {
		return nil, false
	}
	return &s.doc.Scenes[s.selected], true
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

func studioAPIFromRequest(req model.Request) studioAPI {
	name := studioAPIDisplayName(req.Name, req.URL, string(req.Method))
	return studioAPI{Name: name, Method: req.Method, URL: req.URL, Params: append([]model.KV(nil), req.Params...), Headers: append([]model.KV(nil), req.Headers...), Body: req.Body, Auth: req.Auth}
}

func (a *App) currentStudioAPI() (studioAPI, bool) {
	active := a.Active()
	if active == nil || active.Kind != requestTabKind {
		return studioAPI{}, false
	}
	api := studioAPIFromRequest(active.Request)
	if active.CollectionID != "" {
		api.CollectionID, api.RequestID = active.CollectionID, active.Request.ID
	}
	return api, true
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
	ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).FillWidth().Children(func() {
		a.loadStudioSceneList(c)
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Background(theme.Card).Children(func() {
			a.loadStudioToolbar(c)
			if s.view == "result" {
				a.loadStudioResults(c)
			} else {
				a.loadStudioSetup(c)
			}
		})
	})
	a.loadStudioPicker(c)
	a.loadStudioDeleteDialog(c)
	a.loadStudioRenameDialog(c)
}

// studioSectionHeader groups with a caption and whitespace instead of a framed card.
func studioSectionHeader(c ui.C, title, hint string, trailing func()) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).MinWidth(0).Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ui.Text(c, title).Weight(themes.WeightSemibold).FontSize(themes.FontSection(theme.Metrics)).Grow(1).MinWidth(0).Ellipsis()
			if trailing != nil {
				trailing()
			}
		})
		if hint != "" {
			ui.Wrap(c, hint).FillWidth().MinWidth(0).FontSize(theme.Metrics.FontSizeS).Muted()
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
	issues, sendable := []string(nil), false
	if sc, ok := a.selectedStudioScene(); ok {
		issues = studioSceneIssues(l, sc)
		sendable = len(studioSendableAPIs(*sc)) > 0
	}
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Pad(Space2).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			startLabel := l.StartHint
			switch {
			case busy:
				startLabel = l.StatusRunning
			case len(issues) > 0:
				startLabel = strings.Join(issues, " · ")
			case !sendable:
				startLabel = l.NeedAPI
			}
			start := ui.Button(c, l.Start).Icon(icons.Play).Tooltip(startLabel).
				Disabled(busy || !sendable || len(issues) > 0)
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
		})
		if s.lastErr != "" {
			theme := c.Theme()
			ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.TriangleAlert).Size(compactIconSize, compactIconSize).Color(theme.Danger).Shrink(0)
				ui.Wrap(c, l.RunFailed+": "+s.lastErr).Grow(1).MinWidth(0).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger)
			})
		}
	})
}

func (a *App) studioRunMeter(c ui.C) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	rep := s.report
	if rep == nil {
		return
	}
	total := 1
	if sc, ok := a.selectedStudioScene(); ok && sc.DurSec > total {
		total = sc.DurSec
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

func (a *App) loadStudioSceneList(c ui.C) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	ui.Column(c).Width(studioSidebarWidth).Shrink(0).FillHeight().Background(theme.Card).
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

// studioSceneRow is one line, the same height as a request in the collection
// tree. The actions button is painted over the row's right edge, so a hidden
// ellipsis does not leave an empty column beside the card.
func (a *App) studioSceneRow(c ui.C, index int) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	sc := &s.doc.Scenes[index]
	name := sc.Name
	selected := s.selected == index
	summary := fmt.Sprintf(studioSummaryFor(l, sc.Mode), sc.Users, sc.DurSec, len(studioSendableAPIs(*sc)))
	ui.Row(c.KeyInt(index)).FillWidth().Shrink(0).Children(func() {
		rowID := ui.ID(c)
		row := ui.Row(c).Grow(1).MinWidth(0).Height(theme.Metrics.ControlHeight).PadX(Space2).Gap(Space2).Items(ui.Center).
			Radius(theme.Metrics.RadiusControl).Background(theme.Muted).
			HitWith(rowID, name, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).
			Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).
			Focus(ui.Look{}.Ring(2, theme.Ring)).Tooltip(name + " · " + summary).Transition()
		if selected {
			row.Background(a.palette.TreeSelected).Border(1, theme.Primary.WithAlpha(0.35))
		}
		row.Children(func() {
			if selected {
				ui.Slot(c).Absolute().Left(0).Top(Space1).Bottom(Space1).Width(2).Background(theme.Primary)
			}
			ui.Text(c, studioModeName(l, sc.Mode)).Shrink(0).Color(theme.Primary)
			ui.Text(c, name).Grow(1).MinWidth(0).Ellipsis().Weight(themes.WeightSemibold)
		})
		if row.Clicked() {
			c.After(func() { a.studioSelectScene(index) })
		}
		open := s.sceneMenu(index)
		more := controlFeedback(ui.ButtonBase(c, l.SceneActions).Absolute().Right(Space1).Size(Space6, Space6).
			Radius(theme.Metrics.RadiusControl), theme).Tooltip(l.SceneActions).
			Draw(func(d *ui.DrawContext) {
				if *open || d.State.Hovered || d.State.FocusVisible || d.Canvas.Hovered() == rowID {
					d.Canvas.DrawIcon(icons.Ellipsis, d.Rect.Inset(gfx.All(Space1)), d.Theme.MutedForeground)
				}
			})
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
	if menu.Item(l.RenameScene).Icon(icons.Pencil).Clicked() {
		c.After(func() {
			s.rename = index
			s.renameName = s.doc.Scenes[index].Name
			s.renameOpen = true
		})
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

// loadStudioRenameDialog is the only place a scene name is edited; the setup
// pane shows the name read-only so a stray click never rewrites it.
func (a *App) loadStudioRenameDialog(c ui.C) {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	ui.Modal(c, &s.renameOpen, l.RenameScene, func() {
		ui.Text(c, l.SceneName).FontSize(c.Theme().Metrics.FontSizeS).Muted()
		ui.TextField(c, &s.renameName, l.SceneName, l.SceneName).FillWidth()
	}, func() {
		if ui.Button(c, a.S.Common.Cancel).Outline().Clicked() {
			s.renameOpen = false
		}
		ok := ui.Button(c, l.RenameScene).Disabled(strings.TrimSpace(s.renameName) == "")
		if ok.Clicked() {
			c.After(func() {
				if s.rename >= 0 && s.rename < len(s.doc.Scenes) {
					s.doc.Scenes[s.rename].Name = strings.TrimSpace(s.renameName)
				}
				s.renameOpen = false
			})
		}
	})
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
}

func (a *App) addStudioScene() {
	s := &a.loadStudio
	base := studioDefaultScene(a.S.LoadTestPro.Title)
	base.Name = a.S.LoadTestPro.Title + " " + strconv.Itoa(len(s.doc.Scenes)+1)
	s.doc.Scenes = append(s.doc.Scenes, base)
	s.selected = len(s.doc.Scenes) - 1
	s.view = "setup"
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
	s.sceneMenus = nil
	// the buffers key on field addresses, and deleting shifts every later scene.
	s.numBufs = map[*int]*studioNumField{}
}

// studioLoadColumnMin is the narrowest the load form stays readable. Wider
// editors put it beside the request list; narrower ones stack it underneath.
const studioLoadColumnMin = Space6 * 16

// studioFieldRows is how many setting rows the tallest load mode uses. Shorter
// modes keep empty rows so the two cards stay the same height and the curve
// underneath does not jump. The cards hug that form, and the curve takes the
// rest of the page, so the setup screen itself does not scroll.
const studioFieldRows = 3

// loadStudioSetup fills the page: scene name, the two cards, then the curve
// in whatever height is left.
func (a *App) loadStudioSetup(c ui.C) {
	s := &a.loadStudio
	if s.selected < 0 || s.selected >= len(s.doc.Scenes) {
		return
	}
	sc := &s.doc.Scenes[s.selected]
	split := c.Bounds().Width >= studioLoadColumnMin*2+Space4
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().FillHeight().Pad(Space3).Gap(Space3).Children(func() {
		a.studioNameSection(c, sc)
		if split {
			ui.Row(c).FillWidth().Shrink(0).Gap(Space3).Items(ui.Stretch).Children(func() {
				a.studioSetupCard(c, true, func() { a.studioAPISection(c, sc) })
				a.studioSetupCard(c, true, func() { a.studioLoadSection(c, sc) })
			})
		} else {
			a.studioSetupCard(c, false, func() { a.studioAPISection(c, sc) })
			a.studioSetupCard(c, false, func() { a.studioLoadSection(c, sc) })
		}
		a.studioPreviewSections(c, sc)
	})
}

func (a *App) studioNameSection(c ui.C, sc *studioScene) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	tg := studioThreadGroup(*sc)
	apis := len(studioSendableAPIs(*sc))
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		// the scene name stays the page title; the plan reads as text beside it,
		// in the space above the cards, rather than as fields under the curve.
		ui.Row(c).FillWidth().Gap(Space4).Items(ui.Center).Children(func() {
			ui.Wrap(c, sc.Name).Grow(1).MinWidth(Space6 * 6).Weight(themes.WeightSemibold).FontSize(theme.Metrics.FontSizeL)
			ui.Row(c).Shrink(0).Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(c, studioPlanLine(l, *sc)).Muted().Shrink(1).MinWidth(0).Ellipsis()
				ui.Text(c, "·").Muted().Shrink(0)
				ui.Text(c, l.PeakUsers+" "+strconv.Itoa(tg.MaxConcurrency())+" "+l.UnitUsers).Muted().Shrink(0)
				ui.Text(c, "·").Muted().Shrink(0)
				ui.Text(c, l.APISection+" "+strconv.Itoa(apis)+" "+l.ColAPI).Muted().Shrink(0)
			})
		})
	})
	issues := studioSceneIssues(l, sc)
	if len(issues) > 0 && len(studioSendableAPIs(*sc)) > 0 {
		ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
			ui.Icon(c, icons.TriangleAlert).Size(Space3, Space3).Color(theme.Danger).Shrink(0)
			ui.Wrap(c, strings.Join(issues, " · ")).Grow(1).MinWidth(0).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger)
		})
	}
}

// studioSetupCard is one setup panel. Paired cards start from nothing and split
// the row evenly, so a long URL or an extra field cannot move the divider.
func (a *App) studioSetupCard(c ui.C, paired bool, body func()) {
	theme := c.Theme()
	box := ui.Column(c).Pad(Space3).Gap(Space2).MinWidth(0).
		Border(1, theme.Border.WithAlpha(0.7)).Radius(theme.Metrics.RadiusControl)
	if paired {
		// basis 0 splits the row in half. FillHeight paints the border across
		// the row, which is as tall as the load form and no taller.
		box = box.Basis(0).Grow(1).Shrink(1).FillHeight()
	} else {
		box = box.FillWidth()
	}
	box.Children(body)
}

func (a *App) studioAPISection(c ui.C, sc *studioScene) {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	studioSectionHeader(c, l.APISection, "", func() {
		if ui.Button(c, l.AddAPI).Icon(icons.Plus).Outline().Tooltip(l.AddAPI).Clicked() {
			c.After(func() {
				s.pickOpen = true
				s.resetStudioPicker()
			})
		}
	})
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Scrollbars().Children(func() {
		if len(sc.APIs) == 0 {
			ui.Text(c, l.APIEmpty).Muted()
			return
		}
		ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
			for i := range sc.APIs {
				a.studioAPIRow(c, sc, i)
			}
		})
	})
}

// studioAPIRow is display-only: the studio configures load, and the request
// itself is edited in the workbench editor, reached with the jump button.
func (a *App) studioAPIRow(c ui.C, sc *studioScene, index int) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	api := &sc.APIs[index]
	shown := a.resolveStudioAPI(*api)
	name := studioAPIDisplayName(shown.Name, shown.URL, string(shown.Method))
	sendable := strings.TrimSpace(shown.URL) != ""
	ui.Row(c.KeyInt(index)).FillWidth().Shrink(1).MinWidth(0).Gap(Space1).Items(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Pad(Space2).Gap(Space2).Items(ui.Center).
			Radius(theme.Metrics.RadiusControl).Background(theme.Muted).
			Hit(ui.ID(c), name).Tooltip(studioAPITooltip(name, shown.URL, l)).Children(func() {
			a.MethodBadge(c, shown.Method)
			ui.Text(c, name).Grow(1).MinWidth(0).Ellipsis()
			if sendable {
				ui.Text(c, shown.URL).Grow(2).MinWidth(Space6 * 4).Ellipsis().
					FontSize(theme.Metrics.FontSizeS).Muted()
			} else {
				ui.Row(c).Shrink(0).Gap(Space1).Items(ui.Center).Children(func() {
					ui.Icon(c, icons.TriangleAlert).Size(Space3, Space3).Color(theme.Danger)
					ui.Text(c, l.APIUnsendable).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger)
				})
			}
		})
		ui.Row(c).Shrink(0).Gap(Space1).Items(ui.Center).Hit(ui.ID(c), l.WaitHint).Tooltip(l.WaitHint).Children(func() {
			ui.Text(c, l.Wait).Muted().Shrink(0)
			ui.Row(c).Width(Space6 * 2).Shrink(0).Children(func() {
				a.studioNumber(c, l.Wait, &api.WaitMs, "0")
			})
			ui.Text(c, "ms").Muted().Shrink(0)
		})
		scene, at := sc, index
		ui.Row(c).Shrink(0).Items(ui.Center).Children(func() {
			if ui.Button(c, l.OpenInEditor).Icon(icons.ExternalLink).IconOnly().Ghost().Size(Space6, Space6).Tooltip(l.OpenInEditorHint).Clicked() {
				c.After(func() { a.studioJumpToAPI(scene, at) })
			}
			up := ui.Button(c, l.MoveUp).Icon(icons.ChevronUp).IconOnly().Ghost().Size(Space6, Space6).Tooltip(l.MoveUp)
			if index == 0 {
				up = up.Disabled(true)
			}
			if up.Clicked() {
				c.After(func() {
					if index > 0 {
						sc.APIs[index-1], sc.APIs[index] = sc.APIs[index], sc.APIs[index-1]
					}
				})
			}
			down := ui.Button(c, l.MoveDown).Icon(icons.ChevronDown).IconOnly().Ghost().Size(Space6, Space6).Tooltip(l.MoveDown)
			if index == len(sc.APIs)-1 {
				down = down.Disabled(true)
			}
			if down.Clicked() {
				c.After(func() {
					if index < len(sc.APIs)-1 {
						sc.APIs[index+1], sc.APIs[index] = sc.APIs[index], sc.APIs[index+1]
					}
				})
			}
			if ui.Button(c, l.RemoveAPI).Icon(icons.Trash2).IconOnly().Ghost().Size(Space6, Space6).Tooltip(l.RemoveAPI).Clicked() {
				c.After(func() {
					sc.APIs = append(sc.APIs[:index], sc.APIs[index+1:]...)
				})
			}
		})
	})
}

func (a *App) studioLoadSection(c ui.C, sc *studioScene) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	studioSectionHeader(c, l.ThreadMode, studioModeDesc(l, sc.Mode), nil)
	modes := []loadtest.LoadMode{loadtest.ModeFixed, loadtest.ModeRampUp, loadtest.ModeStairs, loadtest.ModeSpike}
	names := []string{l.ModeFixed, l.ModeRamp, l.ModeStairs, l.ModeSpike}
	descs := []string{l.ModeDescFixed, l.ModeDescRamp, l.ModeDescStairs, l.ModeDescSpike}
	ui.Row(c).FillWidth().Shrink(0).MinWidth(0).Gap(Space1).Children(func() {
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
	fields := append(append(append([]studioParam{}, core...), secondary...), modeParams...)
	// three settings fit one row in fixed mode; more than that go two per row
	// so the unit never gets pushed past the card edge.
	perRow := 2
	if len(fields) <= 3 {
		perRow = len(fields)
	}
	for start := 0; start < len(fields); start += perRow {
		end := min(start+perRow, len(fields))
		ui.Row(c.KeyInt(start)).FillWidth().Shrink(0).MinWidth(0).Gap(Space3).Items(ui.Start).Children(func() {
			for _, p := range fields[start:end] {
				a.studioParamField(c, p)
			}
			for n := end - start; n < perRow; n++ {
				ui.Spacer(c).Grow(1).MinWidth(0)
			}
		})
	}
	// fixed mode has one row of fields; stairs and spike have three. The spare
	// rows keep the card the same height so the curve stays put.
	rows := (len(fields) + perRow - 1) / perRow
	for extra := rows; extra < studioFieldRows; extra++ {
		ui.Row(c.KeyInt(100 + extra)).FillWidth().Shrink(0).Children(func() {
			studioParamSpacer(c, theme)
		})
	}
	presets := []struct {
		name       string
		users, sec int
	}{
		{l.PresetDaily, 5, 30}, {l.PresetSmall, 20, 60}, {l.PresetPeak, 100, 300},
	}
	ui.Row(c).FillWidth().Shrink(0).MinWidth(0).Gap(Space2).Items(ui.Center).Children(func() {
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
	ui.Wrap(c, l.GraceHint).FillWidth().MinWidth(0).Shrink(0).FontSize(theme.Metrics.FontSizeS).Muted()
}

// studioParamSpacer is one empty setting row, the same height as a field that
// has no error, so a shorter mode still holds the card open.
func studioParamSpacer(c ui.C, theme *ui.Theme) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
		// a label's line box is the body size plus the same leading the
		// text engine adds, so this empty row matches a real field.
		ui.Spacer(c).Height(theme.Metrics.FontSizeM + 7)
		ui.Spacer(c).Height(theme.Metrics.ControlHeight)
	})
}

func (a *App) studioParamField(c ui.C, p studioParam) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	ui.Column(c).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
		ui.Text(c, p.label).Muted().Ellipsis()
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
	l := &a.S.LoadTestPro
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Gap(Space2).Children(func() {
		studioSectionHeader(c, l.CurveTitle, l.CurveHint, func() {
			ui.Text(c, studioModeName(l, sc.Mode)).Muted()
		})
		a.studioCurve(c, *sc)
	})
}

// studioCurve plots the scene with the engine's own scheduler, so the preview and the
// run agree. Every second is a horizontal run that ends where its riser starts, which
// keeps stair corners connected at any width, and the axis keeps PreviewAxisMax's
// headroom so a fixed line never sits on the border. The plot grows into the space
// under the cards, down to the page padding.
func (a *App) studioCurve(c ui.C, sc studioScene) {
	l := &a.S.LoadTestPro
	tg := studioThreadGroup(sc)
	span := sc.DurSec
	if span < 1 {
		span = 1
	}
	axis := loadtest.PreviewAxisMax(tg.MaxConcurrency())
	phases := loadtest.PreviewPhaseSeconds(tg)
	a.studioCurvePlot(c, l, tg, span, axis, phases)
}

func (a *App) studioCurvePlot(c ui.C, l *i18n.LoadTestPro, tg loadtest.ThreadGroup, span, axis int, phases []int) {
	s := &a.loadStudio
	ui.Control(c, l.CurveTitle, a.studioChartHandlers(&s.previewPtr)).Grow(1).MinHeight(Space6 * 6).FillWidth().
		Draw(func(d *ui.DrawContext) {
			a.paintPreviewChart(d, &s.previewPtr, l, tg, span, axis, phases)
		})
}

func (a *App) paintPreviewChart(d *ui.DrawContext, ptr *studioChartPtr, l *i18n.LoadTestPro, tg loadtest.ThreadGroup, span, axis int, phases []int) {
	theme := d.Theme
	ax := paintStudioAxes(d, float64(axis), span, strconv.Itoa)
	ptr.plot, ptr.xEnd = ax.plot, ax.xEnd
	if ptr.active && !d.State.Hovered && !d.State.Pressed {
		ptr.active = false
	}
	plot := ax.plot
	if len(phases) <= studioMaxPhaseMarks {
		for _, sec := range phases {
			if sec < 0 || sec > span {
				continue
			}
			x := ax.xOf(sec)
			d.Canvas.Fill(gfx.Rect{X: x, Y: plot.Y, Width: 1, Height: plot.Height}, theme.Primary.WithAlpha(0.22))
		}
	}
	samples := int(plot.Width)
	if samples > 400 {
		samples = 400
	}
	if samples >= 8 && span > 0 {
		yOf := func(vu int) float32 { return ax.yOf(float64(vu)) }
		prevX := ax.xOf(0)
		prevY := yOf(loadtest.ComputeTargetVUs(tg, 0))
		for i := 1; i <= samples; i++ {
			sec := span * i / samples
			if sec > span {
				sec = span
			}
			x := ax.xOf(sec)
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
	}
	unit := l.UnitUsers + " / " + l.UnitSeconds
	font := theme.Metrics.FontSizeS
	uw := d.Canvas.TextWidth(unit, font)
	d.Canvas.Label(unit, gfx.Rect{X: plot.X + plot.Width - uw - Space2, Y: plot.Y + Space1, Width: uw, Height: font + 7},
		gfx.TextStyle{Size: font, Color: theme.MutedForeground})
	if !ptr.active {
		return
	}
	sec := ptr.sec
	if sec > span {
		sec = span
	}
	vu := loadtest.ComputeTargetVUs(tg, time.Duration(sec)*time.Second)
	paintStudioReadout(d, plot, ax.xOf(sec), ax.yOf(float64(vu)), theme.Primary,
		strconv.Itoa(sec)+" "+l.UnitSeconds+" · "+strconv.Itoa(vu)+" "+l.UnitUsers)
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
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Gap(Space3).Pad(Space3).PadX(Space4).
		PadRight(Space4 + scrollbarSize).Children(func() {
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
					// run facts first: with five metric charts the page is long,
					// and the status line should never need a scroll.
					a.studioRunStatus(c, rep)
					a.studioTrend(c, rep)
				}
			})
		})
	})
}

type studioKPICell struct{ label, value, sub string }

func (a *App) studioKPIStrip(c ui.C, rep *loadtest.Report) {
	l := &a.S.LoadTestPro
	m := rep.Metrics
	studioKPICells(c, false,
		studioKPICell{l.TotalRequests, strconv.FormatInt(m.TotalRequests, 10), l.Success + " " + strconv.FormatInt(m.SuccessCount, 10)},
		studioKPICell{l.OnlineNow, strconv.Itoa(rep.ActiveVUs), l.PeakUsers + " " + strconv.Itoa(m.PeakVUs)},
		studioKPICell{l.TPS, fmtInt(m.TPS), l.Traffic + " " + formatStatsBytes(m.TotalBytes)},
		studioKPICell{l.AvgMs, fmtInt(m.AvgMs) + " ms", l.P95Ms + " " + fmtInt(m.P95Ms) + " ms"},
		studioKPICell{l.Failed, strconv.FormatInt(m.ErrorCount, 10), l.ErrorRate + " " + strconv.FormatFloat(m.ErrorRate*100, 'f', 2, 64) + "%"},
	)
	// the second strip is the latency distribution and wire throughput, the
	// numbers a report is usually judged by after the headline row.
	studioKPICells(c, true,
		studioKPICell{l.MinMs, fmtInt(m.MinMs) + " ms", ""},
		studioKPICell{l.P50Ms, fmtInt(m.P50Ms) + " ms", ""},
		studioKPICell{l.P90Ms, fmtInt(m.P90Ms) + " ms", ""},
		studioKPICell{l.P95Ms, fmtInt(m.P95Ms) + " ms", ""},
		studioKPICell{l.P99Ms, fmtInt(m.P99Ms) + " ms", ""},
		studioKPICell{l.MaxMs, fmtInt(m.MaxMs) + " ms", ""},
		studioKPICell{l.RecvKBps, studioKBps(m.RecvKBps), ""},
		studioKPICell{l.SentKBps, studioKBps(m.SentKBps), ""},
	)
}

// studioKPICells paints one metric per card: a soft fill and hairline edge make
// the strip read as a dashboard instead of bare text.
func studioKPICells(c ui.C, compact bool, cells ...studioKPICell) {
	theme := c.Theme()
	ui.Row(c).FillWidth().Shrink(0).Gap(Space2).Children(func() {
		for i, cell := range cells {
			kc := c.KeyInt(i)
			ui.Column(kc).Grow(1).MinWidth(0).Gap(Space1).PadX(Space2).PadY(Space1+2).
				Background(theme.Muted.WithAlpha(0.55)).Radius(theme.Metrics.RadiusControl).
				Border(1, theme.Border.WithAlpha(0.45)).Children(func() {
				ui.Text(kc, cell.label).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
				value := ui.Text(kc, cell.value).Weight(themes.WeightSemibold).Ellipsis()
				if compact {
					value.FontSize(theme.Metrics.FontSizeM)
				} else {
					value.FontSize(theme.Metrics.FontSizeL)
				}
				if cell.sub != "" {
					ui.Text(kc, cell.sub).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
				}
			})
		}
	})
}

func studioKBps(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

// studioReportNameWidth is fixed so a short API name cannot open a hole before
// the numbers. Numeric columns are fixed too, each wide enough for its header
// and its widest value, so header, data and total stay on the same x.
const studioReportNameWidth = Space6*6 + Space2

type studioReportCol struct {
	title string
	width float32
}

func studioReportCols(l *i18n.LoadTestPro) []studioReportCol {
	return []studioReportCol{
		{l.ColCount, 64},
		{l.ColSuccess, 64},
		{l.ColFail, 56},
		{l.ColRate, 88},
		{l.ColQPS, 48},
		{l.ColSentKB, 56},
		{l.ColRecvKB, 56},
		{l.ColAvg, 56},
		{l.ColMin, 56},
		{l.ColMax, 64},
		{l.ColP90, 48},
		{l.ColP95, 48},
		{l.ColP99, 48},
	}
}

// studioMetric is one live graph: its checkbox label, line colour, axis
// formatting and the per-second value it plots.
type studioMetric struct {
	name   string
	color  ui.Color
	format func(float64) string
	value  func(loadtest.TrendPoint) float64
}

func (a *App) studioTrendMetrics(theme *ui.Theme) []studioMetric {
	l := &a.S.LoadTestPro
	return []studioMetric{
		{l.MetricVUs, theme.Primary, fmtInt, func(p loadtest.TrendPoint) float64 { return float64(p.ActiveVUs) }},
		{l.MetricQPS, theme.Success, fmtInt, func(p loadtest.TrendPoint) float64 { return p.TPS }},
		{l.MetricAvgMs, a.palette.Warning, fmtInt, func(p loadtest.TrendPoint) float64 { return p.AvgLatencyMs }},
		{l.MetricMaxMs, a.palette.Patch, fmtInt, func(p loadtest.TrendPoint) float64 { return p.MaxLatencyMs }},
		{l.MetricErrorRate, theme.Danger, func(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) },
			func(p loadtest.TrendPoint) float64 {
				if p.Requests == 0 {
					return 0
				}
				return float64(p.ErrorCount) / float64(p.Requests) * 100
			}},
	}
}

// studioTrend lays out one chart per metric behind a checkbox filter, the way
// classic load tools arrange their live graphs.
func (a *App) studioTrend(c ui.C, rep *loadtest.Report) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	if !s.trendInit {
		s.trendInit = true
		for i := range s.trendShown {
			s.trendShown[i] = true
		}
	}
	metrics := a.studioTrendMetrics(theme)
	ui.Column(c).FillWidth().Shrink(0).Gap(Space3).Children(func() {
		ui.Row(c).FillWidth().Gap(Space3).Items(ui.Center).Children(func() {
			ui.Text(c, l.Metrics).FontSize(theme.Metrics.FontSizeS).Muted().Shrink(0)
			for i, m := range metrics {
				ui.Checkbox(c.KeyInt(i), &s.trendShown[i], m.name).Shrink(0)
			}
		})
		var visible []int
		for i := range metrics {
			if s.trendShown[i] {
				visible = append(visible, i)
			}
		}
		if c.Bounds().Width-studioSidebarWidth < Space6*40 {
			for _, i := range visible {
				a.studioMetricChart(c.KeyInt(i), rep, metrics[i], i)
			}
			return
		}
		// wide window: two charts per row. A leftover chart takes the whole row
		// instead of sitting beside an empty column.
		for pair := 0; pair < len(visible); pair += 2 {
			first := visible[pair]
			ui.Row(c.KeyInt(pair)).FillWidth().Shrink(0).Gap(Space4).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Children(func() { a.studioMetricChart(c, rep, metrics[first], first) })
				if pair+1 < len(visible) {
					second := visible[pair+1]
					ui.Column(c).Grow(1).MinWidth(0).Children(func() { a.studioMetricChart(c, rep, metrics[second], second) })
				}
			})
		}
	})
}

// studioMetricChart draws one metric's per-second line. The axis ticks and the
// hover readout live in the chart itself.
func (a *App) studioMetricChart(c ui.C, rep *loadtest.Report, m studioMetric, index int) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	s := &a.loadStudio
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			ui.Text(c, m.name).FontSize(theme.Metrics.FontSizeS).Weight(themes.WeightSemibold).Ellipsis()
		})
		if len(rep.Trend) < 2 {
			ui.Row(c).FillWidth().Height(Space6*6).Items(ui.Center).Justify(ui.Center).
				Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Children(func() {
				ui.Wrap(c, l.TrendEmpty).Muted().FontSize(theme.Metrics.FontSizeS)
			})
			return
		}
		ui.Control(c, m.name, a.studioChartHandlers(&s.trendPtr[index])).FillWidth().Height(Space6 * 8).Draw(func(d *ui.DrawContext) {
			a.paintTrendChart(d, &s.trendPtr[index], rep, m)
		})
	})
}

// studioChartPtr remembers one chart's plot between paints so a pointer move
// can name the second under the cursor. The handlers stay on the state: a
// function built during paint would allocate every frame.
type studioChartPtr struct {
	handlers ui.Handlers
	bound    bool
	plot     gfx.Rect
	xEnd     int
	active   bool
	sec      int
}

func (a *App) studioChartHandlers(p *studioChartPtr) *ui.Handlers {
	if !p.bound {
		p.bound = true
		p.handlers.Pointer = func(e gfx.PointerEvent) gfx.EventResult { return studioChartPointer(p, e) }
	}
	return &p.handlers
}

func studioChartPointer(p *studioChartPtr, e gfx.PointerEvent) gfx.EventResult {
	switch e.Kind {
	case gfx.PointerExit:
		if !p.active {
			return gfx.EventResult{}
		}
		p.active = false
		return gfx.EventResult{Repaint: true}
	case gfx.PointerMove, gfx.PointerDown:
		sec, ok := p.secAt(e.X, e.Y)
		if !ok {
			if !p.active {
				return gfx.EventResult{}
			}
			p.active = false
			return gfx.EventResult{Repaint: true}
		}
		if p.active && p.sec == sec {
			return gfx.EventResult{}
		}
		p.active, p.sec = true, sec
		return gfx.EventResult{Repaint: true}
	default:
		return gfx.EventResult{}
	}
}

// secAt is the second under a canvas point, using the plot from the last paint.
// The axes and the margin around the plot do not count: leaving the grid hides
// the readout.
func (p *studioChartPtr) secAt(x, y float32) (int, bool) {
	if p.xEnd <= 0 || p.plot.Width <= 1 || p.plot.Height <= 1 ||
		x < p.plot.X || x > p.plot.X+p.plot.Width || y < p.plot.Y || y > p.plot.Y+p.plot.Height {
		return 0, false
	}
	sec := int(math.Round(float64((x-p.plot.X)/p.plot.Width) * float64(p.xEnd)))
	if sec < 0 {
		sec = 0
	}
	if sec > p.xEnd {
		sec = p.xEnd
	}
	return sec, true
}

// studioAxes is the plot rectangle after the tick labels have taken their gutters.
type studioAxes struct {
	plot gfx.Rect
	yTop float64
	xEnd int
}

func (ax studioAxes) xOf(sec int) float32 {
	if ax.xEnd <= 0 {
		return ax.plot.X
	}
	return ax.plot.X + ax.plot.Width*float32(sec)/float32(ax.xEnd)
}

func (ax studioAxes) yOf(v float64) float32 {
	if ax.yTop <= 0 {
		return ax.plot.Y + ax.plot.Height
	}
	f := v / ax.yTop
	if f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	return ax.plot.Y + ax.plot.Height - ax.plot.Height*float32(f)
}

// paintStudioAxes lays out a nice 1-2-5 step on both axes and paints the ticks.
// formatX labels a second offset; yMax of zero stays a single zero tick.
func paintStudioAxes(d *ui.DrawContext, yMax float64, spanSec int, formatX func(int) string) studioAxes {
	theme := d.Theme
	font := theme.Metrics.FontSizeS
	rowH := font + 7
	canvas := d.Canvas
	topInset := rowH / 2
	bottomInset := rowH + Space2
	height := d.Rect.Height - topInset - bottomInset
	if height < Space6*2 {
		height = d.Rect.Height * 0.6
		topInset = Space2
		bottomInset = d.Rect.Height - topInset - height
	}
	ySlots := int(height / (rowH + Space2))
	if ySlots < 2 {
		ySlots = 2
	}
	if ySlots > 5 {
		ySlots = 5
	}
	yTop, yStep := studioAxisScale(yMax, ySlots)
	var yTicks [8]float64
	yn := studioFillTicks(yTop, yStep, yTicks[:])
	yWidth := float32(0)
	var yText [8]string
	for i := 0; i < yn; i++ {
		yText[i] = studioTickLabel(yTicks[i], yStep)
		yWidth = max(yWidth, canvas.TextWidth(yText[i], font))
	}
	left := yWidth + Space2
	right := float32(Space2)
	plot := gfx.Rect{X: d.Rect.X + left, Y: d.Rect.Y + topInset, Width: d.Rect.Width - left - right, Height: height}
	if plot.Width < 1 {
		plot.Width = 1
	}
	xLabelW := canvas.TextWidth(formatX(spanSec), font)
	xSlots := int(plot.Width / (xLabelW + Space4))
	if xSlots < 2 {
		xSlots = 2
	}
	if xSlots > 6 {
		xSlots = 6
	}
	var xTicks [8]int
	xEnd, xn := studioTimeAxis(spanSec, xSlots, xTicks[:])
	grid := theme.Border.WithAlpha(0.7)
	for i := 0; i < yn; i++ {
		y := plot.Y + plot.Height
		if yTop > 0 {
			y = plot.Y + plot.Height - plot.Height*float32(yTicks[i]/yTop)
		}
		canvas.Fill(gfx.Rect{X: plot.X, Y: y, Width: plot.Width, Height: 1}, grid)
		canvas.LabelAligned(yText[i], gfx.Rect{X: d.Rect.X, Y: y - rowH/2, Width: yWidth, Height: rowH},
			gfx.TextStyle{Size: font, Color: theme.MutedForeground}, gfx.AlignRight)
	}
	for i := 0; i < xn; i++ {
		x := plot.X + plot.Width*float32(xTicks[i])/float32(max(xEnd, 1))
		canvas.Fill(gfx.Rect{X: x, Y: plot.Y, Width: 1, Height: plot.Height}, grid.WithAlpha(0.45))
		text := formatX(xTicks[i])
		w := min(canvas.TextWidth(text, font)+2, plot.Width)
		// keep the label inside the plot so the origin does not cover the y-axis zero.
		lx := min(max(x-w/2, plot.X), plot.X+plot.Width-w)
		canvas.LabelCenter(text, gfx.Rect{X: lx, Y: plot.Y + plot.Height + Space1, Width: w, Height: rowH},
			gfx.TextStyle{Size: font, Color: theme.MutedForeground})
	}
	canvas.RoundedOutline(plot, theme.Metrics.RadiusControl, 1, theme.Border)
	return studioAxes{plot: plot, yTop: yTop, xEnd: xEnd}
}

func (a *App) paintTrendChart(d *ui.DrawContext, ptr *studioChartPtr, rep *loadtest.Report, m studioMetric) {
	maxV := 0.0
	span := 0
	for _, p := range rep.Trend {
		if v := m.value(p); v > maxV {
			maxV = v
		}
		if p.Second > span {
			span = p.Second
		}
	}
	formatX := func(sec int) string {
		if rep.StartedAt.IsZero() {
			return strconv.Itoa(sec)
		}
		return rep.StartedAt.Local().Add(time.Duration(sec) * time.Second).Format("15:04:05")
	}
	ax := paintStudioAxes(d, maxV, span, formatX)
	ptr.plot, ptr.xEnd = ax.plot, ax.xEnd
	if ptr.active && !d.State.Hovered && !d.State.Pressed {
		ptr.active = false
	}
	last := len(rep.Trend) - 1
	prevX, prevY := ax.xOf(rep.Trend[0].Second), ax.yOf(m.value(rep.Trend[0]))
	for i := 1; i <= last; i++ {
		x, y := ax.xOf(rep.Trend[i].Second), ax.yOf(m.value(rep.Trend[i]))
		studioStroke(d, prevX, prevY, x, y, m.color)
		prevX, prevY = x, y
	}
	if !ptr.active {
		return
	}
	point, ok := studioTrendAt(rep.Trend, ptr.sec)
	if !ok {
		return
	}
	x, y := ax.xOf(point.Second), ax.yOf(m.value(point))
	paintStudioReadout(d, ax.plot, x, y, m.color, formatX(point.Second)+" · "+m.format(m.value(point)))
}

func studioTrendAt(pts []loadtest.TrendPoint, sec int) (loadtest.TrendPoint, bool) {
	if len(pts) == 0 {
		return loadtest.TrendPoint{}, false
	}
	best := 0
	bestD := pts[0].Second - sec
	if bestD < 0 {
		bestD = -bestD
	}
	for i := 1; i < len(pts); i++ {
		d := pts[i].Second - sec
		if d < 0 {
			d = -d
		}
		if d < bestD {
			best, bestD = i, d
		}
	}
	return pts[best], true
}

// studioNiceStep is the 1, 2 or 5 × 10^n step that splits span into about
// intervals pieces.
func studioNiceStep(span float64, intervals int) float64 {
	if !(span > 0) || intervals < 1 || math.IsInf(span, 0) {
		return 1
	}
	raw := span / float64(intervals)
	exponent := math.Floor(math.Log10(raw))
	scale := math.Pow(10, exponent)
	fraction := raw / scale
	switch {
	case fraction <= 1.5:
		fraction = 1
	case fraction <= 3:
		fraction = 2
	case fraction <= 7:
		fraction = 5
	default:
		fraction = 10
	}
	return fraction * scale
}

// studioCeilNice rounds v up to an integer 1-2-5 step, and never below 1.
func studioCeilNice(v float64) int {
	if v <= 1 {
		return 1
	}
	n := int(math.Ceil(studioNiceStep(v, 1) - 1e-6))
	if n < 1 {
		return 1
	}
	return n
}

// studioAxisScale rounds a positive max up onto a whole step. Zero stays a
// flat axis so an all-clear series is not drawn against a fake 0-to-1 scale.
func studioAxisScale(max float64, slots int) (top, step float64) {
	if !(max > 0) || slots < 1 {
		return 0, 0
	}
	step = studioNiceStep(max, slots)
	if !(step > 0) {
		step = 1
	}
	top = math.Ceil(max/step-1e-9) * step
	if top < step {
		top = step
	}
	return top, step
}

func studioFillTicks(top, step float64, dst []float64) int {
	if len(dst) == 0 {
		return 0
	}
	if !(step > 0) || !(top > 0) {
		dst[0] = 0
		return 1
	}
	n := 0
	for i := 0; n < len(dst); i++ {
		v := float64(i) * step
		if v > top+step*1e-4 {
			break
		}
		dst[n] = v
		n++
	}
	if n == 0 {
		dst[0] = 0
		return 1
	}
	return n
}

// studioTimeAxis picks a whole-second step and rounds the span up so the last
// tick lands on it. Ticks are written into dst.
func studioTimeAxis(span, slots int, dst []int) (end, n int) {
	if len(dst) == 0 {
		return 0, 0
	}
	if span < 1 {
		span = 1
	}
	if slots < 1 {
		slots = 1
	}
	step := studioCeilNice(studioNiceStep(float64(span), slots))
	for {
		end = ((span + step - 1) / step) * step
		n = end/step + 1
		if n <= len(dst) || step >= end {
			break
		}
		next := studioCeilNice(float64(step) * 2)
		if next <= step {
			next = step * 2
		}
		step = next
	}
	if n > len(dst) {
		n = len(dst)
	}
	for i := 0; i < n; i++ {
		dst[i] = i * step
	}
	return end, n
}

func studioTickLabel(v, step float64) string {
	if !(step > 0) || step >= 1 {
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	decimals := 1
	for s := step; decimals < 4 && s < 0.1; decimals++ {
		s *= 10
	}
	return strconv.FormatFloat(v, 'f', decimals, 64)
}

func paintStudioReadout(d *ui.DrawContext, plot gfx.Rect, x, y float32, color ui.Color, text string) {
	theme := d.Theme
	font := theme.Metrics.FontSizeS
	d.Canvas.Fill(gfx.Rect{X: x, Y: plot.Y, Width: 1, Height: plot.Height}, theme.MutedForeground.WithAlpha(0.45))
	d.Canvas.Rounded(gfx.Rect{X: x - 3, Y: y - 3, Width: 6, Height: 6}, 3, color)
	pad := float32(Space2)
	tw := d.Canvas.TextWidth(text, font)
	th := font + 7
	box := gfx.Rect{Width: tw + pad*2, Height: th + pad}
	box.X = x + Space2
	if box.X+box.Width > plot.X+plot.Width {
		box.X = x - Space2 - box.Width
	}
	if box.X < plot.X {
		box.X = plot.X
	}
	box.Y = y - box.Height - Space1
	if box.Y < plot.Y {
		box.Y = y + Space1
	}
	if box.Y+box.Height > plot.Y+plot.Height {
		box.Y = plot.Y + plot.Height - box.Height
	}
	d.Canvas.RoundedBorder(box, theme.Metrics.RadiusControl, 1, theme.Border, theme.Popover)
	d.Canvas.Label(text, gfx.Rect{X: box.X + pad, Y: box.Y + pad/2, Width: tw, Height: th},
		gfx.TextStyle{Size: font, Color: theme.PopoverForeground})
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

// studioRunStatus is one compact card: state on the first line, the run facts
// as small label:value pairs on the second, so it never eats the charts' room.
func (a *App) studioRunStatus(c ui.C, rep *loadtest.Report) {
	s, theme, l := &a.loadStudio, c.Theme(), &a.S.LoadTestPro
	status, glyph, color := l.StatusDone, icons.CircleCheck, theme.Success
	if s.runJob != nil {
		status, glyph, color = l.StatusRunning, icons.Activity, theme.Primary
	} else if rep.Stopped {
		status, glyph, color = l.StatusStopped, icons.CircleX, a.palette.Warning
	}
	sec := int(rep.Metrics.DurationMs / 1000)
	pair := func(label, value string) {
		ui.Row(c).Shrink(0).Gap(Space1).Items(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Muted().Shrink(0)
			ui.Text(c, value).FontSize(theme.Metrics.FontSizeS).Shrink(0).Ellipsis()
		})
	}
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).PadX(Space2).PadY(Space1+2).
		Background(theme.Muted.WithAlpha(0.55)).Radius(theme.Metrics.RadiusControl).
		Border(1, theme.Border.WithAlpha(0.45)).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ui.Icon(c, glyph).Size(compactIconSize, compactIconSize).Color(color).Shrink(0)
			ui.Text(c, l.RunStatus).FontSize(theme.Metrics.FontSizeS).Weight(themes.WeightSemibold).Grow(1).MinWidth(0).Ellipsis()
			ui.Text(c, status).FontSize(theme.Metrics.FontSizeS).Color(color).Shrink(0)
		})
		ui.Row(c).FillWidth().Gap(Space4).Items(ui.Center).Children(func() {
			if sc, ok := a.selectedStudioScene(); ok {
				pair(l.ModeLine, sc.Name+" "+studioModeName(l, sc.Mode)+" · "+strconv.Itoa(sc.Users)+" "+l.UnitUsers)
			}
			pair(l.StartAt, rep.StartedAt.Format("15:04:05"))
			pair(l.Elapsed, strconv.Itoa(sec)+" "+l.UnitSeconds)
			pair(l.OnlineUsers, strconv.Itoa(rep.ActiveVUs)+" / "+strconv.Itoa(rep.Metrics.PeakVUs))
			pair(l.Traffic, formatStatsBytes(rep.Metrics.TotalBytes))
		})
	})
}

// studioReport is the per-API summary table: counts, success rate, throughput
// and the latency distribution, closed by a highlighted total row. It paints as
// a bordered grid with a header band, the way classic load tools print theirs.
func (a *App) studioReport(c ui.C, rep *loadtest.Report) {
	theme, l := c.Theme(), &a.S.LoadTestPro
	caption := theme.Metrics.FontSizeS
	cols := studioReportCols(l)
	ui.Column(c).FillWidth().Shrink(0).Gap(Space2).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Spacer(c).Grow(1)
			if ui.Button(c, l.CopyData).Icon(icons.Copy).Outline().Tooltip(l.CopyData).Clicked() {
				c.After(func() { a.studioCopyReport(rep) })
			}
		})
		if len(rep.APIs) == 0 {
			ui.Text(c, l.ResultsEmpty).Muted()
			return
		}
		sep := func(kc ui.C) {
			ui.Slot(kc).Width(1).FillHeight().Background(theme.Border.WithAlpha(0.45)).Shrink(0)
		}
		// the grid is as wide as its columns. Leftover page width stays outside
		// the border instead of inflating the API name into an empty cell.
		ui.Column(c).Shrink(0).Border(1, theme.Border.WithAlpha(0.65)).Children(func() {
			ui.Row(c).Shrink(0).Items(ui.Center).Background(a.palette.TableHeader).Children(func() {
				ui.Text(c, l.ColAPI).FontSize(caption).Weight(themes.WeightSemibold).
					Width(studioReportNameWidth).Ellipsis().PadX(Space2).PadY(Space1 + 2)
				for i, col := range cols {
					sep(c)
					ui.Text(c.KeyInt(i), col.title).FontSize(caption).Weight(themes.WeightSemibold).
						Width(col.width).Ellipsis().PadX(Space1).PadY(Space1 + 2)
				}
			})
			paint := func(kc ui.C, name string, vals []string, fail int64, zebra, totalRow bool) {
				row := ui.Row(kc).Shrink(0).Items(ui.Center).Hit(ui.ID(kc), name).Tooltip(name)
				if totalRow {
					row.Background(a.palette.TreeSelected)
				} else if zebra {
					row.Background(theme.Muted.WithAlpha(0.45))
				}
				row.Children(func() {
					title := ui.Text(kc, name).Width(studioReportNameWidth).Ellipsis().FontSize(caption).PadX(Space2).PadY(Space1 + 2)
					if totalRow {
						title.Weight(themes.WeightSemibold)
					}
					for i, v := range vals {
						sep(kc)
						cell := ui.Text(kc.KeyInt(i), v).Width(cols[i].width).Ellipsis().FontSize(caption).PadX(Space1).PadY(Space1 + 2)
						switch {
						case totalRow:
							cell.Weight(themes.WeightSemibold)
						case i == 2 && fail > 0:
							cell.Color(theme.Danger)
						case i == 3 && fail == 0:
							cell.Color(theme.Success)
						}
					}
				})
			}
			for i, api := range rep.APIs {
				ui.Divider(c)
				kc := c.KeyInt(i)
				paint(kc, api.Method+" "+api.Name, studioAPIRowVals(api), api.Fail, i%2 == 1, false)
			}
			ui.Divider(c)
			m := rep.Metrics
			total := loadtest.APIReport{
				Total: m.TotalRequests, Success: m.SuccessCount, Fail: m.ErrorCount, ErrorRate: m.ErrorRate,
				TPS: m.TPS, SentKBps: m.SentKBps, RecvKBps: m.RecvKBps,
				AvgMs: m.AvgMs, MinMs: m.MinMs, MaxMs: m.MaxMs, P90Ms: m.P90Ms, P95Ms: m.P95Ms, P99Ms: m.P99Ms,
			}
			paint(c.Key("total"), l.RowTotal, studioAPIRowVals(total), m.ErrorCount, false, true)
		})
	})
}

// studioCopyReport puts the report table on the clipboard as tab-separated
// text, so it pastes straight into a spreadsheet.
func (a *App) studioCopyReport(rep *loadtest.Report) {
	l := &a.S.LoadTestPro
	var b strings.Builder
	b.WriteString(strings.Join([]string{l.ColAPI, l.ColCount, l.ColSuccess, l.ColFail, l.ColRate, l.ColQPS,
		l.ColSentKB, l.ColRecvKB, l.ColAvg, l.ColMin, l.ColMax, l.ColP90, l.ColP95, l.ColP99}, "\t") + "\n")
	write := func(name string, vals []string) {
		b.WriteString(name + "\t" + strings.Join(vals, "\t") + "\n")
	}
	for _, api := range rep.APIs {
		write(api.Method+" "+api.Name, studioAPIRowVals(api))
	}
	m := rep.Metrics
	write(l.RowTotal, studioAPIRowVals(loadtest.APIReport{
		Total: m.TotalRequests, Success: m.SuccessCount, Fail: m.ErrorCount, ErrorRate: m.ErrorRate,
		TPS: m.TPS, SentKBps: m.SentKBps, RecvKBps: m.RecvKBps,
		AvgMs: m.AvgMs, MinMs: m.MinMs, MaxMs: m.MaxMs, P90Ms: m.P90Ms, P95Ms: m.P95Ms, P99Ms: m.P99Ms,
	}))
	if err := app.SetClipboardText(strings.TrimSuffix(b.String(), "\n")); err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		return
	}
	a.Toast(l.Copied, "", ui.ToastSuccess)
}

func studioAPIRowVals(api loadtest.APIReport) []string {
	rate := "—"
	if api.Total > 0 {
		rate = strconv.FormatFloat((1-api.ErrorRate)*100, 'f', 2, 64) + "%"
	}
	return []string{
		strconv.FormatInt(api.Total, 10),
		strconv.FormatInt(api.Success, 10),
		strconv.FormatInt(api.Fail, 10),
		rate,
		strconv.FormatFloat(api.TPS, 'f', 2, 64),
		studioKBps(api.SentKBps),
		studioKBps(api.RecvKBps),
		fmtInt(api.AvgMs), fmtInt(api.MinMs), fmtInt(api.MaxMs),
		fmtInt(api.P90Ms), fmtInt(api.P95Ms), fmtInt(api.P99Ms),
	}
}

func (a *App) studioResults(c ui.C, rep *loadtest.Report) {
	s, l, theme := &a.loadStudio, &a.S.LoadTestPro, c.Theme()
	caption := theme.Metrics.FontSizeS
	shown := studioVisibleResults(rep, s.resultQuery, s.resultFailedOnly)
	ui.Row(c).FillWidth().Shrink(0).Gap(Space3).Items(ui.Center).Children(func() {
		studioSearchField(c, &s.resultQuery, l.ResultSearch, l.ResultSearch).Width(Space6 * 8)
		ui.Checkbox(c, &s.resultFailedOnly, l.ResultFailedOnly).Shrink(0)
		ui.Spacer(c).Grow(1)
		if ui.Button(c, l.CopyData).Icon(icons.Copy).Outline().Tooltip(l.CopyData).Clicked() {
			c.After(func() { a.studioCopyResults(rep) })
		}
	})
	header := func(text string, width float32) {
		ui.Text(c, text).FontSize(caption).Weight(themes.WeightSemibold).Width(width).Shrink(0).PadX(Space1).PadY(Space1 + 2)
	}
	ui.Column(c).Shrink(0).Border(1, theme.Border.WithAlpha(0.65)).Children(func() {
		ui.Row(c).Shrink(0).Gap(Space2).Items(ui.Center).Background(a.palette.TableHeader).Children(func() {
			header(l.ColTime, Space6*4)
			header(l.ColVU, Space6*2)
			header(l.ReqMethod, Space6*2)
			ui.Text(c, l.ColAPI).FontSize(caption).Weight(themes.WeightSemibold).Width(Space6 * 9).Ellipsis().PadX(Space1).PadY(Space1 + 2)
			header(l.ColCode, Space6*2)
			header(l.ColAvg, Space6*3)
			header(l.ColFirstByte, Space6*3)
			header(l.ColConnect, Space6*3)
			ui.Text(c, l.ColNote).FontSize(caption).Weight(themes.WeightSemibold).Width(Space6 * 8).Ellipsis().PadX(Space1).PadY(Space1 + 2)
		})
		if len(rep.ResultTree) == 0 {
			ui.Divider(c)
			ui.Row(c).Pad(Space2).Children(func() {
				ui.Text(c, l.ResultsEmpty).Muted()
			})
			return
		}
		if len(shown) == 0 {
			ui.Divider(c)
			ui.Row(c).Pad(Space2).Children(func() {
				ui.Text(c, l.ResultNoMatch).Muted()
			})
			return
		}
		// every sample becomes a widget row, so only the newest ones are painted.
		start := 0
		if over := len(shown) - studioResultsPaintCap; over > 0 {
			start = over
			ui.Divider(c)
			ui.Row(c).PadX(Space2).PadY(Space1).Children(func() {
				ui.Text(c, l.ResultsShown+" "+strconv.Itoa(len(shown)-over)+"/"+strconv.Itoa(len(shown))).
					FontSize(caption).Muted()
			})
		}
		for n := start; n < len(shown); n++ {
			i := shown[n]
			smp := rep.ResultTree[i]
			ui.Divider(c)
			row := ui.Row(c.KeyInt(i)).Shrink(0).Gap(Space2).Items(ui.Center)
			if i%2 == 1 {
				row.Background(theme.Muted.WithAlpha(0.45))
			}
			row.Children(func() {
				ui.Text(c, smp.Timestamp.Format("15:04:05")).Width(Space6 * 4).Shrink(0).FontSize(caption).Muted().PadX(Space1)
				ui.Text(c, strconv.Itoa(smp.VUID)).Width(Space6 * 2).Shrink(0).FontSize(caption).PadX(Space1)
				ui.Text(c, smp.Method).Width(Space6 * 2).Shrink(0).FontSize(caption).PadX(Space1).
					Color(a.palette.MethodColor(model.Method(smp.Method)))
				ui.Text(c, smp.StepName).Width(Space6 * 9).Ellipsis().PadX(Space1)
				ui.Text(c, strconv.Itoa(smp.StatusCode)).Width(Space6 * 2).Shrink(0).PadX(Space1).Color(a.palette.StatusColor(theme, smp.StatusCode))
				ui.Text(c, fmtInt(smp.LatencyMs)+"ms").Width(Space6 * 3).Shrink(0).PadX(Space1)
				studioPhaseCell(c, smp.FirstByteMs, caption)
				studioPhaseCell(c, smp.ConnectMs, caption)
				if smp.Error != "" {
					ui.Wrap(c, smp.Error).Width(Space6 * 8).FontSize(caption).PadX(Space1).Color(theme.Danger)
					return
				}
				ui.Text(c, formatStatsBytes(int64(smp.Bytes))).Width(Space6 * 8).Ellipsis().
					FontSize(caption).PadX(Space1).Muted()
			})
		}
	})
}

// studioVisibleResults is the sample indexes that pass the search box and the
// failed-only switch, in original order.
func studioVisibleResults(rep *loadtest.Report, query string, failedOnly bool) []int {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]int, 0, len(rep.ResultTree))
	for i, smp := range rep.ResultTree {
		failed := smp.Error != "" || smp.StatusCode >= 400 || smp.StatusCode == 0
		if failedOnly && !failed {
			continue
		}
		if q != "" {
			blob := strings.ToLower(smp.StepName + " " + smp.Method + " " + strconv.Itoa(smp.StatusCode) + " " + smp.Error)
			if !strings.Contains(blob, q) {
				continue
			}
		}
		out = append(out, i)
	}
	return out
}

func (a *App) studioCopyResults(rep *loadtest.Report) {
	s, l := &a.loadStudio, &a.S.LoadTestPro
	var b strings.Builder
	b.WriteString(strings.Join([]string{l.ColTime, l.ColVU, l.ReqMethod, l.ColAPI, l.ColCode, l.ColAvg, l.ColFirstByte, l.ColConnect, l.ColNote}, "\t"))
	b.WriteByte('\n')
	for _, i := range studioVisibleResults(rep, s.resultQuery, s.resultFailedOnly) {
		smp := rep.ResultTree[i]
		note := formatStatsBytes(int64(smp.Bytes))
		if smp.Error != "" {
			note = smp.Error
		}
		b.WriteString(strings.Join([]string{
			smp.Timestamp.Format("15:04:05"),
			strconv.Itoa(smp.VUID),
			smp.Method,
			smp.StepName,
			strconv.Itoa(smp.StatusCode),
			fmtInt(smp.LatencyMs),
			strconv.FormatFloat(smp.FirstByteMs, 'f', 1, 64),
			strconv.FormatFloat(smp.ConnectMs, 'f', 1, 64),
			note,
		}, "\t"))
		b.WriteByte('\n')
	}
	if err := app.SetClipboardText(strings.TrimSuffix(b.String(), "\n")); err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		return
	}
	a.Toast(l.Copied, "", ui.ToastSuccess)
}

// studioPhaseCell prints a timing phase or a dash when the run could not
// measure it (a reused connection has no connect phase). Sub-10ms phases keep
// one decimal so a fast local response does not read as zero.
func studioPhaseCell(c ui.C, ms float64, caption float32) {
	if ms > 0 {
		text := fmtInt(ms)
		if ms < 10 {
			text = strconv.FormatFloat(ms, 'f', 1, 64)
		}
		ui.Text(c, text+"ms").Width(Space6 * 3).Shrink(0).FontSize(caption).PadX(Space1)
		return
	}
	ui.Text(c, "—").Width(Space6 * 3).Shrink(0).FontSize(caption).PadX(Space1).Muted()
}

const studioResultsPaintCap = 400

func (a *App) studioSummary(c ui.C, rep *loadtest.Report) {
	l, theme := &a.S.LoadTestPro, c.Theme()
	m := rep.Metrics
	ui.Column(c).FillWidth().Shrink(0).Gap(Space1).Children(func() {
		ui.Text(c, l.TabSummary).Weight(themes.WeightSemibold).FontSize(themes.FontSection(theme.Metrics))
		studioDetail(c, l.SummaryTotal, strconv.FormatInt(m.TotalRequests, 10))
		studioDetail(c, l.SummarySuccessFail, strconv.FormatInt(m.SuccessCount, 10)+" / "+strconv.FormatInt(m.ErrorCount, 10))
		studioDetail(c, l.SummaryErrors, strconv.FormatFloat(m.ErrorRate*100, 'f', 2, 64)+"%")
		studioDetail(c, l.SummaryDuration, strconv.Itoa(int(m.DurationMs/1000))+" "+l.UnitSeconds)
		studioDetail(c, l.SummaryPeak, strconv.Itoa(m.PeakVUs)+" "+l.UnitUsers)
		studioDetail(c, l.SummaryLatency, "min "+fmtInt(m.MinMs)+" / avg "+fmtInt(m.AvgMs)+" / max "+fmtInt(m.MaxMs)+" ms")
		studioDetail(c, l.SummaryPercentiles, "P50 "+fmtInt(m.P50Ms)+" / P90 "+fmtInt(m.P90Ms)+" / P95 "+fmtInt(m.P95Ms)+" / P99 "+fmtInt(m.P99Ms)+" ms")
		studioDetail(c, l.SummaryThroughput, fmtInt(m.TPS)+" TPS")
		studioDetail(c, l.SummaryNetwork, l.RecvKBps+" "+studioKBps(m.RecvKBps)+" · "+l.SentKBps+" "+studioKBps(m.SentKBps))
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
				n.api.CollectionID, n.api.RequestID = collectionID, item.ID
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
}
