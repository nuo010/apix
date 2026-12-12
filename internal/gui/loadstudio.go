package gui

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/apix/apix/internal/gui/icons"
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
	pickName     string
	pickURL      string
	paramTable   kvTableState
	headerTable  kvTableState
	numBufs      map[*int]*studioNumField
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

// studioTargetVUs mirrors loadtest.ComputeTargetVUs for a scene's fields.
func studioTargetVUs(sc studioScene, sec int) int {
	end := sc.Users
	if end < 1 {
		end = 1
	}
	switch sc.Mode {
	case loadtest.ModeRampUp:
		start := sc.RampStart
		if start < 1 {
			start = 1
		}
		up := sc.RampSec
		if up < 1 {
			up = 1
		}
		if sec >= up {
			return end
		}
		return start + (end-start)*sec/up
	case loadtest.ModeStairs:
		start := sc.StairStart
		if start < 1 {
			start = 1
		}
		step := sc.StairStep
		if step < 1 {
			step = 1
		}
		hold := sc.StairHold
		if hold < 1 {
			hold = 1
		}
		total := (end - start + step - 1) / step
		if total < 1 {
			total = 1
		}
		stair := sec / hold
		if stair > total {
			stair = total
		}
		v := start + stair*step
		if v > end {
			return end
		}
		return v
	case loadtest.ModeSpike:
		base := sc.SpikeBase
		if base < 1 {
			base = 1
		}
		at := sc.SpikeAt
		last := sc.SpikeLast
		if last < 1 {
			last = 1
		}
		ramp := at / 2
		if ramp < 1 {
			ramp = 1
		}
		if sec < at-ramp {
			return base
		}
		if sec < at {
			return base + (end-base)*((sec-(at-ramp))/ramp)
		}
		if sec < at+last {
			return end
		}
		if sec < at+last+ramp {
			return end - (end-base)*((sec-at-last)/ramp)
		}
		return base
	default:
		return end
	}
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
	g.Steps = nil
	for _, api := range sc.APIs {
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
		g.Steps = append(g.Steps, loadtest.Step{ID: storage.NewID(), Name: api.Name, Request: req, ThinkTimeMs: api.WaitMs})
	}
	p.ThreadGroups[0] = g
	mirrorLoadTestLegacy(&p)
	return p
}

func (a *App) startLoadStudio() {
	s := &a.loadStudio
	s.lastErr = ""
	scenes := make([]studioScene, 0, len(s.doc.Scenes))
	for _, sc := range s.doc.Scenes {
		kept := sc
		apis := make([]studioAPI, 0, len(sc.APIs))
		for _, api := range sc.APIs {
			if strings.TrimSpace(api.URL) != "" {
				apis = append(apis, api)
			}
		}
		// an enabled group without steps makes the whole plan invalid.
		if len(apis) == 0 {
			continue
		}
		kept.APIs = apis
		scenes = append(scenes, kept)
	}
	if len(scenes) == 0 {
		s.lastErr = a.S.LoadTestPro.NeedAPI
		return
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
	l := a.S.LoadTestPro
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
		a.loadStudio.logs = append(a.loadStudio.logs, stamp+" "+l.Start+": "+strconv.Itoa(users)+" "+l.Users+" / "+strconv.Itoa(dur)+"s")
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

// loadStudioSources returns collection/history/current-tab requests grouped by label.
type studioSource struct {
	Label string
	APIs  []studioAPI
}

func (a *App) loadStudioSources() []studioSource {
	out := []studioSource{}
	cols := a.Svc.Collections.List()
	for _, col := range cols {
		src := studioSource{Label: col.Name}
		model.WalkRequests(col.Items, func(req *model.Request) {
			name := studioAPIDisplayName(req.Name, req.URL, string(req.Method))
			src.APIs = append(src.APIs, studioAPI{Name: name, Method: req.Method, URL: req.URL, Params: append([]model.KV(nil), req.Params...), Headers: append([]model.KV(nil), req.Headers...), Body: req.Body, Auth: req.Auth})
		})
		if len(src.APIs) > 0 {
			out = append(out, src)
		}
	}
	hist := studioSource{Label: a.S.LoadTestPro.PickHistory}
	for _, h := range a.Svc.History.List() {
		name := studioAPIDisplayName(h.Request.Name, h.Request.URL, string(h.Request.Method))
		hist.APIs = append(hist.APIs, studioAPI{Name: name, Method: h.Request.Method, URL: h.Request.URL, Params: append([]model.KV(nil), h.Request.Params...), Headers: append([]model.KV(nil), h.Request.Headers...), Body: h.Request.Body, Auth: h.Request.Auth})
		if len(hist.APIs) >= 20 {
			break
		}
	}
	if len(hist.APIs) > 0 {
		out = append(out, hist)
	}
	if active := a.Active(); active != nil {
		cur := studioSource{Label: a.S.LoadTestPro.PickCurrent}
		if active.Kind == requestTabKind {
			req := active.Request
			name := studioAPIDisplayName(req.Name, req.URL, string(req.Method))
			cur.APIs = append(cur.APIs, studioAPI{Name: name, Method: req.Method, URL: req.URL, Params: append([]model.KV(nil), req.Params...), Headers: append([]model.KV(nil), req.Headers...), Body: req.Body, Auth: req.Auth})
		}
		if len(cur.APIs) > 0 {
			out = append(out, cur)
		}
	}
	return out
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

func (a *App) loadStudioPage(c ui.C) {
	c = c.Key("loadstudio-page")
	a.ensureLoadStudio()
	s := &a.loadStudio
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
		a.loadStudioToolbar(c)
		ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).FillWidth().Children(func() {
			a.loadStudioSidebar(c)
			ui.Divider(c).Vertical()
			ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Children(func() {
				if s.view == "result" {
					a.loadStudioResults(c)
				} else {
					ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().FillHeight().Scrollbars().Children(func() {
						a.loadStudioSetup(c)
					})
				}
			})
		})
	})
	a.loadStudioPicker(c)
}

func (a *App) loadStudioToolbar(c ui.C) {
	s, theme, l := &a.loadStudio, c.Theme(), a.S.LoadTestPro
	busy := s.runJob != nil
	ui.Column(c).FillWidth().Shrink(0).Background(theme.Card).Children(func() {
		ui.Row(c).FillWidth().Pad(Space2).Gap(Space2).Items(ui.Center).Children(func() {
			start := ui.Button(c, l.Start).Icon(icons.Play).Disabled(busy)
			if start.Clicked() {
				c.After(func() { a.startLoadStudio() })
			}
			if ui.Button(c, l.Stop).Icon(icons.Square).Outline().Disabled(!busy).Clicked() {
				c.After(func() { a.stopLoadStudio() })
			}
			if ui.Button(c, l.Config).Outline().Clicked() {
				c.After(func() { s.view = "setup" })
			}
			if ui.Button(c, l.Save).Icon(icons.Save).Outline().Clicked() {
				c.After(func() { a.saveLoadStudio() })
			}
			if ui.Button(c, l.ExportJSON).Icon(icons.Download).Outline().Disabled(s.report == nil || busy).Clicked() {
				rep := *s.report
				c.After(func() {
					if path, err := studioExport(rep, "json"); err != nil {
						a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
					} else {
						a.Toast(l.Exported, path, ui.ToastSuccess)
					}
				})
			}
			if ui.Button(c, l.ExportCSV).Icon(icons.Download).Outline().Disabled(s.report == nil || busy).Clicked() {
				rep := *s.report
				c.After(func() {
					if path, err := studioExport(rep, "csv"); err != nil {
						a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
					} else {
						a.Toast(l.Exported, path, ui.ToastSuccess)
					}
				})
			}
			status := l.StatusIdle
			cls := ""
			if busy {
				status = l.StatusRunning
				cls = "run"
			} else if s.report != nil {
				status = l.StatusStopped
				if !s.report.Stopped {
					status = l.StatusDone
				}
			}
			ui.Text(c, status).Bold().Color(theme.Primary)
			_ = cls
		})
		if s.view == "result" && s.report != nil {
			total := s.doc.Scenes[0].DurSec
			for _, sc := range s.doc.Scenes {
				if sc.DurSec > total {
					total = sc.DurSec
				}
			}
			sec := int(s.report.Metrics.DurationMs / 1000)
			if sec > total {
				sec = total
			}
			pct := 0
			if total > 0 {
				pct = sec * 100 / total
			}
			ui.Row(c).FillWidth().PadX(Space2).PadBottom(Space1).Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(c, l.Progress+" "+strconv.Itoa(pct)+"%").FontSize(theme.Metrics.FontSizeS)
				ui.Slot(c).Grow(1).Height(Space1).Background(theme.Border).Radius(2).Draw(func(d *ui.DrawContext) {
					d.Canvas.Rounded(gfx.Rect{X: d.Rect.X, Y: d.Rect.Y, Width: d.Rect.Width * float32(pct) / 100, Height: d.Rect.Height}, 2, theme.Primary)
				})
				ui.Text(c, l.Elapsed+" "+strconv.Itoa(sec)+"s / "+strconv.Itoa(total)+"s").FontSize(theme.Metrics.FontSizeS).Muted()
			})
		}
		if s.lastErr != "" {
			ui.Wrap(c, s.lastErr).FillWidth().PadX(Space3).PadBottom(Space1).Color(theme.Danger)
		}
	})
}

func (a *App) loadStudioSidebar(c ui.C) {
	s, l := &a.loadStudio, a.S.LoadTestPro
	ui.Column(c).Width(Space6 * 13).Shrink(0).FillHeight().Background(a.palette.Sidebar).Children(func() {
		ui.Row(c).FillWidth().Pad(Space2).Items(ui.Center).Children(func() {
			ui.Text(c, l.Title).Bold().Grow(1)
			if ui.Button(c, l.NewScene).Icon(icons.Plus).Small().IconOnly().Outline().Tooltip(l.NewScene).Clicked() {
				c.After(func() { a.addStudioScene() })
			}
		})
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().FillHeight().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Children(func() {
				for i := range s.doc.Scenes {
					sc := &s.doc.Scenes[i]
					selected := s.selected == i
					card := ui.Column(c.KeyInt(i)).FillWidth().Pad(Space2).Gap(Space1).Radius(themeRadius(c)).
						Background(func() ui.Color {
							if selected {
								return a.palette.RailActive
							}
							return c.Theme().Card
						}()).HitWith(ui.ID(c), sc.Name, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).Children(func() {
						ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
							ui.Text(c, sc.Name).Bold().Grow(1).Ellipsis().Color(func() ui.Color {
								if selected {
									return c.Theme().Primary
								}
								return c.Theme().Foreground
							}())
							if selected && ui.Button(c.Key("del"), l.DeleteScene).Small().Ghost().Tooltip(l.DeleteScene).Disabled(len(s.doc.Scenes) < 2).Clicked() {
								c.After(func() { a.deleteStudioScene(i) })
							}
						})
						ui.Text(c, strconv.Itoa(sc.Users)+" "+l.Users+" · "+strconv.Itoa(sc.DurSec)+"s · "+strconv.Itoa(len(sc.APIs))+" API").FontSize(c.Theme().Metrics.FontSizeS).Muted()
					})
					if card.Clicked() {
						n := i
						c.After(func() { s.selected = n; s.view = "setup"; s.openAPI = -1 })
					}
				}
			})
		})
	})
}

func themeRadius(c ui.C) float32 { return c.Theme().Metrics.RadiusControl }

func (a *App) addStudioScene() {
	s := &a.loadStudio
	base := studioDefaultScene(a.S.LoadTestPro.Title)
	base.Name = a.S.LoadTestPro.Title + " " + strconv.Itoa(len(s.doc.Scenes)+1)
	s.doc.Scenes = append(s.doc.Scenes, base)
	s.selected = len(s.doc.Scenes) - 1
	s.view = "setup"
	s.openAPI = -1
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
}

func (a *App) loadStudioSetup(c ui.C) {
	s, l := &a.loadStudio, a.S.LoadTestPro
	if s.selected < 0 || s.selected >= len(s.doc.Scenes) {
		return
	}
	sc := &s.doc.Scenes[s.selected]
	ui.Column(c).FillWidth().Pad(Space3).Gap(Space2).Children(func() {
		ui.TextField(c, &sc.Name, l.SceneName, l.SceneName).FillWidth()
		ui.Text(c, l.APIsHint).FontSize(c.Theme().Metrics.FontSizeS).Muted()

		for i := range sc.APIs {
			a.studioAPIRow(c, sc, i)
		}
		if len(sc.APIs) == 0 {
			ui.Text(c, l.APIEmpty).Muted()
		}
		if ui.Button(c, l.AddAPI).Icon(icons.Plus).Outline().Clicked() {
			idx := s.selected
			c.After(func() {
				s.selected = idx
				s.pickOpen = true
				s.resetStudioPicker()
			})
		}

		ui.Divider(c)
		ui.Text(c, l.ThreadMode).Bold()
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			modes := []loadtest.LoadMode{loadtest.ModeFixed, loadtest.ModeRampUp, loadtest.ModeStairs, loadtest.ModeSpike}
			labels := []string{l.ModeFixed, l.ModeRamp, l.ModeStairs, l.ModeSpike}
			for i, mode := range modes {
				m, name := mode, labels[i]
				btn := ui.Button(c.KeyInt(i), name).Small()
				if sc.Mode == m {
					btn.Background(c.Theme().Primary).Color(c.Theme().PrimaryForeground)
				} else {
					btn.Outline()
				}
				if btn.Clicked() {
					c.After(func() { sc.Mode = m })
				}
			}
		})
		ui.Text(c, studioModeDesc(&l, sc.Mode)).FontSize(c.Theme().Metrics.FontSizeS).Muted()
		ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
			ui.Text(c, l.CurveTitle).Bold().FontSize(c.Theme().Metrics.FontSizeS)
			ui.Text(c, l.CurveHint).FontSize(c.Theme().Metrics.FontSizeS).Muted().Ellipsis()
		})
		a.studioCurve(c, *sc)

		ui.Divider(c)
		a.studioModeFields(c, sc)

		ui.Divider(c)
		ui.Text(c, l.PresetCustom).Bold()
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			presets := []struct {
				name       string
				users, sec int
			}{
				{l.PresetDaily, 5, 30}, {l.PresetSmall, 20, 60}, {l.PresetPeak, 100, 300},
			}
			for i, p := range presets {
				preset := p
				if ui.Button(c.KeyInt(i), preset.name).Small().Outline().Clicked() {
					u, d := preset.users, preset.sec
					c.After(func() { sc.Users = u; sc.DurSec = d })
				}
			}
		})
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.studioNumber(c, studioUsersLabel(&l, sc.Mode), &sc.Users, "10")
			a.studioNumber(c, l.Duration, &sc.DurSec, "60")
		})
	})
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
	ui.Column(c).Grow(1).MinWidth(Space6 * 5).Gap(Space1).Children(func() {
		ui.Text(c, label).FontSize(c.Theme().Metrics.FontSizeS).Muted()
		ui.TextField(c, &f.text, label, placeholder).FillWidth()
	})
	if v, err := strconv.Atoi(f.text); err == nil {
		*value = v
		f.last = v
	}
}

func (a *App) studioModeFields(c ui.C, sc *studioScene) {
	l := a.S.LoadTestPro
	switch sc.Mode {
	case loadtest.ModeRampUp:
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.studioNumber(c, l.RampStart, &sc.RampStart, "1")
			a.studioNumber(c, l.RampUp, &sc.RampSec, "20")
		})
	case loadtest.ModeStairs:
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.studioNumber(c, l.StairStart, &sc.StairStart, "1")
			a.studioNumber(c, l.StairStep, &sc.StairStep, "2")
			a.studioNumber(c, l.StairHold, &sc.StairHold, "5")
		})
	case loadtest.ModeSpike:
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			a.studioNumber(c, l.SpikeBase, &sc.SpikeBase, "2")
			a.studioNumber(c, l.SpikeAt, &sc.SpikeAt, "30")
			a.studioNumber(c, l.SpikeLast, &sc.SpikeLast, "5")
		})
	}
	a.studioNumber(c, l.Grace, &sc.GraceSec, "5")
}

func (a *App) studioCurve(c ui.C, sc studioScene) {
	theme := c.Theme()
	span := sc.DurSec
	if span < 1 {
		span = 60
	}
	maxVU := 1
	for sec := 0; sec <= span; sec++ {
		if v := studioTargetVUs(sc, sec); v > maxVU {
			maxVU = v
		}
	}
	ui.Slot(c).FillWidth().Height(Space6*5).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Draw(func(d *ui.DrawContext) {
		r := d.Rect.Inset(gfx.Insets{Top: 10, Right: 10, Bottom: 10, Left: 10})
		if r.Width <= 0 || r.Height <= 0 {
			return
		}
		prevX, prevY := r.X, r.Y+r.Height
		for i := 0; i <= 60; i++ {
			sec := span * i / 60
			vu := studioTargetVUs(sc, sec)
			x := r.X + r.Width*float32(i)/60
			y := r.Y + r.Height - r.Height*float32(vu)/float32(maxVU)
			if i > 0 {
				d.Canvas.Fill(gfx.Rect{X: prevX, Y: min(prevY, y), Width: max(1, x-prevX), Height: 2}, theme.Primary)
				if y != prevY {
					hi, lo := prevY, y
					if hi < lo {
						hi, lo = lo, hi
					}
					d.Canvas.Fill(gfx.Rect{X: x, Y: lo, Width: 2, Height: max(1, hi-lo)}, theme.Primary)
				}
			}
			prevX, prevY = x, y
		}
	})
}

func (a *App) studioAPIRow(c ui.C, sc *studioScene, index int) {
	s, l, theme := &a.loadStudio, a.S.LoadTestPro, c.Theme()
	api := &sc.APIs[index]
	label := string(api.Method) + " " + api.Name
	selected := s.openAPI == index
	row := ui.Row(c.KeyInt(index)).FillWidth().Pad(Space2).Gap(Space2).Items(ui.Center).Radius(theme.Metrics.RadiusControl).
		Background(func() ui.Color {
			if selected {
				return a.palette.RailActive
			}
			return theme.Card
		}()).
		HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).Children(func() {
		ui.Text(c, string(api.Method)).Bold().Color(a.palette.MethodColor(api.Method)).FontSize(theme.Metrics.FontSizeS)
		ui.Text(c, api.Name).Grow(1).Ellipsis()
		if api.URL == "" {
			ui.Text(c, l.APIEmptyAddr).Color(theme.Danger).FontSize(theme.Metrics.FontSizeS)
		} else {
			ui.Text(c, api.URL).Muted().FontSize(theme.Metrics.FontSizeS).Ellipsis()
		}
		if ui.Button(c.Key("up"), "↑").Small().Ghost().Clicked() {
			n := index
			c.After(func() {
				if n > 0 {
					sc.APIs[n-1], sc.APIs[n] = sc.APIs[n], sc.APIs[n-1]
					s.openAPI = n - 1
				}
			})
		}
		if ui.Button(c.Key("del"), "✕").Small().Ghost().Clicked() {
			n := index
			c.After(func() {
				sc.APIs = append(sc.APIs[:n], sc.APIs[n+1:]...)
				s.openAPI = -1
			})
		}
	})
	if row.Clicked() {
		n := index
		c.After(func() {
			if s.openAPI == n {
				s.openAPI = -1
			} else {
				s.openAPI = n
			}
		})
	}
	if !selected {
		return
	}
	ui.Column(c.Key("detail")).FillWidth().Pad(Space2).Gap(Space2).Background(c.Theme().Secondary).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			ui.Column(c).Grow(2).Gap(Space1).Children(func() {
				ui.Text(c, l.ReqName).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.TextField(c, &api.Name, l.ReqName, "").FillWidth()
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
		ui.Row(c).FillWidth().Gap(Space4).Children(func() {
			ui.Column(c).Grow(1).Gap(Space1).Children(func() {
				ui.Text(c, l.ReqAuth).FontSize(theme.Metrics.FontSizeS).Muted()
				authKinds := []model.AuthType{model.AuthNone, model.AuthBearer, model.AuthBasic, model.AuthAPIKey}
				ui.Select(c, &api.Auth.Type, authKinds, a.requestAuthTypeLabel).FillWidth()
			})
			ui.Column(c).Grow(1).Gap(Space1).Children(func() {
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
}

func (a *App) loadStudioResults(c ui.C) {
	s, l := &a.loadStudio, a.S.LoadTestPro
	ui.Column(c).FillWidth().FillHeight().Gap(Space2).Children(func() {
		if s.report == nil {
			ui.Column(c).Grow(1).Items(ui.Center).Children(func() {
				ui.Text(c, l.TrendEmpty).Muted()
				ui.Text(c, l.TrendHint).FontSize(c.Theme().Metrics.FontSizeS).Muted()
			})
			return
		}
		if mode := studioModeLine(s.doc.Scenes, &l); mode != "" {
			ui.Text(c, l.ModeLine+"  "+mode).FontSize(c.Theme().Metrics.FontSizeS).Muted()
		}
		rep := s.report
		m := rep.Metrics
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			a.studioKPI(c, l.TotalRequests, strconv.FormatInt(m.TotalRequests, 10), l.Success+" "+strconv.FormatInt(m.SuccessCount, 10))
			a.studioKPI(c, l.OnlineNow, strconv.Itoa(rep.ActiveVUs), l.PeakUsers+" "+strconv.Itoa(rep.Metrics.PeakVUs))
			a.studioKPI(c, l.TPS, strconv.Itoa(int(m.TPS)), "")
			a.studioKPI(c, l.AvgMs, strconv.Itoa(int(m.AvgMs))+" ms", l.P95Ms+" "+strconv.Itoa(int(m.P95Ms))+" ms")
			a.studioKPI(c, l.Failed, strconv.FormatInt(m.ErrorCount, 10), l.ErrorRate+" "+strconv.FormatFloat(m.ErrorRate*100, 'f', 2, 64)+"%")
		})
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			for i, label := range []string{l.TabTrend, l.TabReport, l.TabResults, l.TabSummary} {
				tab := i
				btn := ui.Button(c.KeyInt(i), label).Small()
				if s.resultTab == tab {
					btn.Background(c.Theme().Primary).Color(c.Theme().PrimaryForeground)
				} else {
					btn.Outline()
				}
				if btn.Clicked() {
					c.After(func() { s.resultTab = tab })
				}
			}
		})
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().FillHeight().Scrollbars().Children(func() {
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
}

func studioModeLine(scenes []studioScene, l *i18n.LoadTestPro) string {
	parts := make([]string, 0, len(scenes))
	for _, sc := range scenes {
		name := map[loadtest.LoadMode]string{
			loadtest.ModeFixed: l.ModeFixed, loadtest.ModeRampUp: l.ModeRamp,
			loadtest.ModeStairs: l.ModeStairs, loadtest.ModeSpike: l.ModeSpike,
		}[sc.Mode]
		parts = append(parts, sc.Name+" "+name+" · "+strconv.Itoa(sc.Users))
	}
	return strings.Join(parts, "  |  ")
}

func (a *App) studioKPI(c ui.C, label, value, sub string) {
	ui.Column(c).Grow(1).MinWidth(Space6 * 4).Pad(Space2).Gap(Space1).Background(c.Theme().Card).Radius(c.Theme().Metrics.RadiusControl).Children(func() {
		ui.Text(c, label).FontSize(c.Theme().Metrics.FontSizeS).Muted()
		ui.Text(c, value).Bold().FontSize(c.Theme().Metrics.FontSizeL)
		if sub != "" {
			ui.Text(c, sub).FontSize(c.Theme().Metrics.FontSizeS).Muted()
		}
	})
}

func (a *App) studioTrend(c ui.C, rep *loadtest.Report) {
	theme, l := c.Theme(), a.S.LoadTestPro
	ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Background(theme.Card).Radius(theme.Metrics.RadiusControl).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, l.TabTrend).Bold().Grow(1)
			ui.Text(c, strconv.Itoa(len(rep.Trend))+" pts").FontSize(theme.Metrics.FontSizeS).Muted()
		})
		ui.Slot(c).FillWidth().Height(Space6 * 8).Draw(func(d *ui.DrawContext) {
			if len(rep.Trend) < 2 {
				return
			}
			maxLat, maxTPS := 1.0, 1.0
			for _, p := range rep.Trend {
				if p.AvgLatencyMs > maxLat {
					maxLat = p.AvgLatencyMs
				}
				if p.TPS > maxTPS {
					maxTPS = p.TPS
				}
			}
			r := d.Rect.Inset(gfx.Insets{Top: 8, Right: 8, Bottom: 8, Left: 8})
			drawStudioLine(d, r, rep.Trend, func(p loadtest.TrendPoint) float32 { return float32(p.AvgLatencyMs / maxLat) }, theme.Primary)
			drawStudioLine(d, r, rep.Trend, func(p loadtest.TrendPoint) float32 { return float32(p.TPS / maxTPS) }, theme.Secondary)
		})
	})
}

func drawStudioLine(d *ui.DrawContext, r gfx.Rect, pts []loadtest.TrendPoint, value func(loadtest.TrendPoint) float32, color ui.Color) {
	prevX, prevY := r.X, r.Y+r.Height
	for i, p := range pts {
		x := r.X + r.Width*float32(i)/float32(len(pts)-1)
		y := r.Y + r.Height - r.Height*value(p)
		if i > 0 {
			d.Canvas.Fill(gfx.Rect{X: prevX, Y: min(prevY, y), Width: max(1, x-prevX), Height: 2}, color)
		}
		prevX, prevY = x, y
	}
}

func (a *App) studioRunStatus(c ui.C, rep *loadtest.Report) {
	theme, l := c.Theme(), a.S.LoadTestPro
	status := l.StatusDone
	if a.loadStudio.runJob != nil {
		status = l.StatusRunning
	} else if rep.Stopped {
		status = l.StatusStopped
	}
	sec := int(rep.Metrics.DurationMs / 1000)
	ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Background(theme.Card).Radius(theme.Metrics.RadiusControl).Children(func() {
		ui.Text(c, l.RunStatus).Bold()
		ui.Text(c, l.RunStatus+": "+status).FontSize(theme.Metrics.FontSizeS)
		ui.Text(c, l.StartAt+": "+rep.StartedAt.Format("15:04:05")).FontSize(theme.Metrics.FontSizeS).Muted()
		ui.Text(c, l.Elapsed+": "+strconv.Itoa(sec)+"s").FontSize(theme.Metrics.FontSizeS).Muted()
		ui.Text(c, l.OnlineUsers+": "+strconv.Itoa(rep.ActiveVUs)+"/"+strconv.Itoa(rep.Metrics.PeakVUs)).FontSize(theme.Metrics.FontSizeS).Muted()
		ui.Text(c, l.Traffic+": "+formatStatsBytes(rep.Metrics.TotalBytes)).FontSize(theme.Metrics.FontSizeS).Muted()
	})
}

func (a *App) studioReport(c ui.C, rep *loadtest.Report) {
	l := a.S.LoadTestPro
	ui.Column(c).FillWidth().Pad(Space2).Background(c.Theme().Card).Radius(c.Theme().Metrics.RadiusControl).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			ui.Text(c, l.ColAPI).Bold().Grow(2)
			ui.Text(c, l.ColCount).Bold().Width(Space6 * 3)
			ui.Text(c, l.ColFail).Bold().Width(Space6 * 3)
			ui.Text(c, l.ColAvg).Bold().Width(Space6 * 3)
			ui.Text(c, l.ColMax).Bold().Width(Space6 * 3)
		})
		for _, api := range rep.APIs {
			ui.Row(c.Key(api.Name)).FillWidth().Gap(Space2).Children(func() {
				ui.Text(c, api.Method+" "+api.Name).Grow(2).Ellipsis()
				ui.Text(c, strconv.FormatInt(api.Total, 10)).Width(Space6 * 3)
				fail := ui.Text(c, strconv.FormatInt(api.Fail, 10)).Width(Space6 * 3)
				if api.Fail > 0 {
					fail.Color(c.Theme().Danger)
				}
				ui.Text(c, strconv.Itoa(int(api.AvgMs))+"ms").Width(Space6 * 3)
				ui.Text(c, strconv.Itoa(int(api.MaxMs))+"ms").Width(Space6 * 3)
			})
		}
	})
}

func (a *App) studioResults(c ui.C, rep *loadtest.Report) {
	l, theme := a.S.LoadTestPro, c.Theme()
	ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Background(theme.Card).Radius(theme.Metrics.RadiusControl).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			for _, label := range []string{l.ColTime, l.ColVU, l.ColAPI, l.ColCode, l.ColAvg, l.ColNote} {
				ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Bold().Muted()
			}
		})
		if len(rep.ResultTree) == 0 {
			ui.Text(c, l.TrendEmpty).Muted()
			return
		}
		// every sample becomes a widget row, so only the newest ones are painted.
		start := 0
		if over := len(rep.ResultTree) - studioResultsPaintCap; over > 0 {
			start = over
			ui.Text(c, l.ResultsShown+" "+strconv.Itoa(len(rep.ResultTree)-over)+"/"+strconv.Itoa(len(rep.ResultTree))).
				FontSize(theme.Metrics.FontSizeS).Muted()
		}
		for i := start; i < len(rep.ResultTree); i++ {
			smp := rep.ResultTree[i]
			ui.Row(c.KeyInt(i)).FillWidth().Gap(Space2).Children(func() {
				ui.Text(c, smp.Timestamp.Format("15:04:05")).Width(Space6 * 4).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Text(c, "VU "+strconv.Itoa(smp.VUID)).Width(Space6 * 3).FontSize(theme.Metrics.FontSizeS)
				ui.Text(c, smp.StepName).Grow(1).Ellipsis()
				ui.Text(c, strconv.Itoa(smp.StatusCode)).Width(Space6 * 2).Color(a.palette.StatusColor(theme, smp.StatusCode))
				ui.Text(c, strconv.Itoa(int(smp.LatencyMs))+"ms").Width(Space6 * 3)
				if smp.Error != "" {
					ui.Text(c, smp.Error).Color(theme.Danger).FontSize(theme.Metrics.FontSizeS).Ellipsis()
				}
			})
		}
	})
}

const studioResultsPaintCap = 400

func (a *App) studioSummary(c ui.C, rep *loadtest.Report) {
	l, theme := a.S.LoadTestPro, c.Theme()
	m := rep.Metrics
	ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Background(theme.Card).Radius(theme.Metrics.RadiusControl).Children(func() {
		ui.Text(c, l.TabSummary).Bold()
		ui.Text(c, l.SummaryTotal+": "+strconv.FormatInt(m.TotalRequests, 10)).FontSize(theme.Metrics.FontSizeS)
		ui.Text(c, l.SummarySuccessFail+": "+strconv.FormatInt(m.SuccessCount, 10)+" / "+strconv.FormatInt(m.ErrorCount, 10)).FontSize(theme.Metrics.FontSizeS)
		ui.Text(c, l.SummaryDuration+": "+strconv.Itoa(int(m.DurationMs/1000))+"s").FontSize(theme.Metrics.FontSizeS)
		ui.Text(c, l.SummaryLatency+": min "+fmtInt(m.MinMs)+" / avg "+fmtInt(m.AvgMs)+" / P95 "+fmtInt(m.P95Ms)+" / max "+fmtInt(m.MaxMs)+" ms").FontSize(theme.Metrics.FontSizeS)
		ui.Text(c, l.SummaryThroughput+": "+strconv.Itoa(int(m.TPS))+" TPS").FontSize(theme.Metrics.FontSizeS)
		ui.Text(c, l.SummaryLog+":").Bold()
		for _, line := range a.loadStudio.logs {
			ui.Text(c, line).FontSize(theme.Metrics.FontSizeS).Muted()
		}
	})
}

func fmtInt(v float64) string { return strconv.Itoa(int(v)) }

func (a *App) loadStudioPicker(c ui.C) {
	s, l := &a.loadStudio, a.S.LoadTestPro
	ui.Modal(c, &s.pickOpen, l.PickTitle, func() {
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			tabs := []string{l.PickCollection, l.PickHistory, l.PickCurrent, l.PickManual}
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
		ui.Scroll(c).FillWidth().Height(Space6 * 10).Scrollbars().Children(func() {
			if s.pickTab == 3 {
				ui.TextField(c, &s.pickName, l.ReqName, "").FillWidth()
				ui.TextField(c, &s.pickURL, l.ReqURL, "https://example.test/api").FillWidth()
				return
			}
			sources := a.loadStudioSources()
			shown := false
			for gi, src := range sources {
				if s.pickTab == 1 && src.Label != l.PickHistory {
					continue
				}
				if s.pickTab == 2 && src.Label != l.PickCurrent {
					continue
				}
				if s.pickTab == 0 && src.Label == l.PickHistory {
					continue
				}
				if s.pickTab == 0 && src.Label == l.PickCurrent {
					continue
				}
				shown = true
				ui.Text(c, src.Label).Bold().FontSize(c.Theme().Metrics.FontSizeS)
				for ai, api := range src.APIs {
					a.studioPickRow(c, gi, ai, src.Label, api)
				}
			}
			if !shown {
				ui.Text(c, l.PickEmpty).Muted()
			}
		})
	}, func() {
		s.syncStudioChecks()
		count := len(s.pickSel)
		if s.pickTab == 3 && strings.TrimSpace(s.pickURL) != "" {
			count = 1
		}
		ui.Text(c, l.PickSelected+": "+strconv.Itoa(count)).Muted()
		if ui.Button(c, l.PickCancel).Outline().Clicked() {
			c.After(func() { s.pickOpen = false })
		}
		if ui.Button(c, l.PickAdd+" "+strconv.Itoa(count)).Disabled(count == 0).Clicked() {
			c.After(func() { a.addStudioPickedAPIs() })
		}
	})
}

func (a *App) studioPickRow(c ui.C, gi, ai int, source string, api studioAPI) {
	s := &a.loadStudio
	key := source + "/" + strconv.Itoa(gi) + "/" + strconv.Itoa(ai)
	checked, ok := s.pickChecks[key]
	if !ok {
		v := s.pickSel[key]
		checked = &v
		s.pickChecks[key] = checked
	}
	row := ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).PadY(Space1).
		HitWith(ui.ID(c), api.Name, gfx.HitOptions{Role: gfx.RoleCheckbox, Selected: *checked}).Children(func() {
		ui.Checkbox(c, checked, "")
		ui.Text(c, string(api.Method)).Bold().Color(a.palette.MethodColor(api.Method)).FontSize(c.Theme().Metrics.FontSizeS)
		ui.Text(c, api.Name).Grow(1).Ellipsis()
		ui.Text(c, api.URL).Muted().FontSize(c.Theme().Metrics.FontSizeS).Ellipsis()
	})
	if row.Clicked() {
		c.After(func() { *checked = !*checked })
	}
}

func (s *loadStudioState) resetStudioPicker() {
	s.pickSel = map[string]bool{}
	s.pickChecks = map[string]*bool{}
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
	if s.pickTab == 3 {
		if strings.TrimSpace(s.pickURL) != "" {
			method := model.MethodGet
			sc.APIs = append(sc.APIs, studioAPI{Name: s.pickName, Method: method, URL: s.pickURL})
		}
	} else {
		sources := a.loadStudioSources()
		for gi, src := range sources {
			for ai, api := range src.APIs {
				if s.pickSel[src.Label+"/"+strconv.Itoa(gi)+"/"+strconv.Itoa(ai)] {
					sc.APIs = append(sc.APIs, api)
				}
			}
		}
	}
	s.pickOpen = false
	s.resetStudioPicker()
	s.pickName, s.pickURL = "", ""
	s.openAPI = len(sc.APIs) - 1
}
