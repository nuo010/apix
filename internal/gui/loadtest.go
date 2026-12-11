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
	loaded       bool
	plans        []loadtest.Plan
	selected     int
	concurrency  string
	durationMs   string
	iterations   string
	byIterations bool
	rampUpMs     string
	stairSteps   string
	stairHoldMs  string
	spikeBase    string
	spikePeak    string
	spikeAtMs    string
	spikeDurMs   string
	workersInput string
	syncedPlanID string
	runJob       *loadtestRunWork
	runEffect    *ui.EffectState[loadtest.Report, *loadtestRunWork]
	exportJob    *loadtestExportWork
	exportEffect *ui.EffectState[struct{}, *loadtestExportWork]
	report       *loadtest.Report
	lastErr      string
	runFailed    bool
	stopRun      context.CancelFunc
}

type loadtestRunWork struct {
	plan    loadtest.Plan
	workers []string
	sender  service.RequestService
	stop    context.Context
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
	if plans, err := loadtest.LoadConfig(""); err == nil && len(plans) > 0 {
		s.plans = plans
	}
	if len(s.plans) == 0 {
		p := loadtest.DefaultPlan(a.S.P3.LoadTestTitle + " 1")
		p.Steps[0].Request.URL = "http://127.0.0.1:8080/health"
		s.plans = []loadtest.Plan{p}
	}
	s.syncFieldsFromSelected()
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

func (s *loadtestState) syncFieldsFromSelected() {
	p := s.currentPlan()
	if p == nil || s.syncedPlanID == p.ID {
		return
	}
	s.syncedPlanID = p.ID
	tg := p.ThreadGroup
	s.concurrency = strconv.Itoa(tg.Concurrency)
	s.byIterations = tg.DurationMs == 0
	s.durationMs = strconv.Itoa(tg.DurationMs)
	s.iterations = strconv.Itoa(tg.Iterations)
	s.rampUpMs = strconv.Itoa(tg.RampUpMs)
	s.stairSteps = strconv.Itoa(tg.StairSteps)
	s.stairHoldMs = strconv.Itoa(tg.StairHoldMs)
	s.spikeBase = strconv.Itoa(tg.SpikeBase)
	s.spikePeak = strconv.Itoa(tg.SpikePeak)
	s.spikeAtMs = strconv.Itoa(tg.SpikeAtMs)
	s.spikeDurMs = strconv.Itoa(tg.SpikeDurationMs)
}

func (a *App) loadTestParameters(tg loadtest.ThreadGroup) (loadtest.ThreadGroup, error) {
	s, l := &a.loadtest, a.S.P3
	if tg.Mode == "" {
		tg.Mode = loadtest.ModeFixed
	}
	if !slices.Contains(loadtest.LoadModes, tg.Mode) {
		return tg, fmt.Errorf("%s", l.LoadTestBadMode)
	}
	type field struct {
		text, label  string
		value        *int
		min          int
		milliseconds bool
	}
	var fields []field
	if s.byIterations {
		tg.DurationMs = 0
		fields = append(fields, field{s.iterations, l.LoadTestIterations, &tg.Iterations, 1, false})
	} else {
		fields = append(fields, field{s.durationMs, l.LoadTestDurationMs, &tg.DurationMs, 1, true})
	}
	if tg.Mode != loadtest.ModeSpike {
		fields = append(fields, field{s.concurrency, l.LoadTestConcurrency, &tg.Concurrency, 1, false})
	}
	switch tg.Mode {
	case loadtest.ModeRampUp:
		fields = append(fields, field{s.rampUpMs, l.LoadTestRampUpMs, &tg.RampUpMs, 0, true})
	case loadtest.ModeStairs:
		fields = append(fields, field{s.stairSteps, l.LoadTestStairSteps, &tg.StairSteps, 1, false}, field{s.stairHoldMs, l.LoadTestStairHoldMs, &tg.StairHoldMs, 0, true})
	case loadtest.ModeSpike:
		fields = append(fields, field{s.spikeBase, l.LoadTestSpikeBase, &tg.SpikeBase, 1, false}, field{s.spikePeak, l.LoadTestSpikePeak, &tg.SpikePeak, 1, false},
			field{s.spikeAtMs, l.LoadTestSpikeAtMs, &tg.SpikeAtMs, 0, true}, field{s.spikeDurMs, l.LoadTestSpikeDurMs, &tg.SpikeDurationMs, 0, true})
	}
	for _, f := range fields {
		n, err := strconv.Atoi(strings.TrimSpace(f.text))
		if err != nil || n < f.min || (f.milliseconds && int64(n) > math.MaxInt64/int64(time.Millisecond)) {
			return tg, fmt.Errorf(l.LoadTestBadNumber, f.label, f.min)
		}
		*f.value = n
	}
	if tg.Mode == loadtest.ModeSpike && tg.SpikePeak < tg.SpikeBase {
		return tg, fmt.Errorf("%s", l.LoadTestBadSpike)
	}
	return tg, nil
}

func (a *App) startLoadTest(p *loadtest.Plan) error {
	s, l := &a.loadtest, a.S.P3
	plan := p.Clone()
	var err error
	plan.ThreadGroup, err = a.loadTestParameters(plan.ThreadGroup)
	if err != nil {
		return err
	}
	for i := range plan.Steps {
		step := &plan.Steps[i]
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
	}
	if err := plan.Validate(); err != nil {
		return err
	}
	var workers []string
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
	s.runJob = &loadtestRunWork{plan: plan, workers: workers, sender: a.Svc.Requests, stop: stop}
	return nil
}

func (a *App) declareLoadTest(c ui.C) {
	s := &a.loadtest
	if s.runJob != nil {
		if s.runEffect == nil {
			s.runEffect = ui.NewEffectKeyed(runLoadTestWork).Sequential()
		}
		ui.Effect(c.Key("loadtest-run"), s.runEffect, s.runJob)
		if rep, err, ok := s.runEffect.Take(); ok {
			s.stopRun()
			s.stopRun = nil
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
	return loadtest.Run(runCtx, work.plan, loadtest.RunOptions{Sender: work.sender})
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

func (a *App) loadtestPage(c ui.C) {
	c = c.Key("loadtest-page")
	a.ensureLoadTestPlans()
	s, theme, l := &a.loadtest, c.Theme(), a.S.P3
	s.syncFieldsFromSelected()

	ui.Row(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
		// Left plan list sidebar
		ui.Column(c).Width(Space6 * 10).Shrink(0).FillHeight().Background(a.palette.Sidebar).Pad(Space3).Gap(Space2).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
				ui.Text(c, l.LoadTestTitle).FontSize(theme.Metrics.FontSizeL).Bold().Grow(1)
				if ui.Button(c, l.LoadTestNewPlan).Icon(icons.Plus).Small().Outline().Clicked() {
					c.After(func() {
						p := loadtest.DefaultPlan(fmt.Sprintf("%s %d", l.LoadTestTitle, len(s.plans)+1))
						s.plans = append(s.plans, p)
						s.selected = len(s.plans) - 1
						s.syncedPlanID = ""
						s.syncFieldsFromSelected()
					})
				}
			})
			ui.Divider(c)
			ui.Scroll(c).Grow(1).FillWidth().Scrollbars().Children(func() {
				ui.Column(c).FillWidth().Gap(Space1).Children(func() {
					for i, p := range s.plans {
						row := c.KeyInt(i)
						selected := i == s.selected
						bg := a.palette.Sidebar
						fg := theme.Foreground
						if selected {
							bg = a.palette.RailActive
							fg = theme.Primary
						}
						item := ui.Row(row).FillWidth().Height(theme.Metrics.ControlHeight).PadX(Space2).Items(ui.Center).
							Radius(theme.Metrics.RadiusControl).Background(bg).
							HitWith(ui.ID(row), p.Name, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).
							Hover(ui.Look{}.Background(theme.Hover)).Children(func() {
							ui.Icon(row, icons.Activity).Size(Space4, Space4).Color(fg)
							ui.Text(row, p.Name).PadLeft(Space2).Grow(1).Ellipsis().Color(fg)
						})
						if item.Clicked() {
							idx := i
							row.After(func() {
								s.selected = idx
								s.syncedPlanID = ""
								s.syncFieldsFromSelected()
							})
						}
					}
				})
			})
		})
		ui.Divider(c).Vertical()

		// Main workbench: config + live/final metrics + trend chart + result tree
		p := s.currentPlan()
		if p == nil {
			return
		}
		busy := s.runJob != nil
		ui.Scroll(c).Grow(1).MinWidth(0).FillHeight().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Pad(Space4).Gap(Space3).Children(func() {
				// Toolbar
				ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
					ui.TextField(c, &p.Name, l.LoadTestPlanName, l.LoadTestPlanName).Grow(1)
					if !busy {
						if ui.Button(c, l.LoadTestRun).Icon(icons.Play).Clicked() {
							c.After(func() {
								s.lastErr = ""
								if err := a.startLoadTest(p); err != nil {
									s.lastErr = err.Error()
								}
							})
						}
					} else {
						if ui.Button(c, l.LoadTestStop).Destructive().Disabled(s.runJob.stop.Err() != nil).Clicked() {
							c.After(s.stopRun)
						}
					}
					if ui.Button(c, l.LoadTestSavePlan).Icon(icons.Save).Outline().Clicked() {
						c.After(func() {
							tg, err := a.loadTestParameters(p.ThreadGroup)
							if err != nil {
								s.lastErr = err.Error()
								return
							}
							p.ThreadGroup = tg
							s.lastErr = ""
							if err := loadtest.SaveConfig("", s.plans); err != nil {
								a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
							} else {
								a.Toast(l.LoadTestSaved, "", ui.ToastSuccess)
							}
						})
					}
					if ui.Button(c, l.LoadTestExportJSON).Icon(icons.Download).Outline().Disabled(s.report == nil || s.exportJob != nil).Clicked() {
						rep := *s.report
						c.After(func() { a.saveLoadTestReport("json", rep) })
					}
					if ui.Button(c, l.LoadTestExportCSV).Icon(icons.Download).Outline().Disabled(s.report == nil || s.exportJob != nil).Clicked() {
						rep := *s.report
						c.After(func() { a.saveLoadTestReport("csv", rep) })
					}
				})

				if busy {
					ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
						ui.Spinner(c)
						status := l.LoadTestRunning
						if s.runJob.stop.Err() != nil {
							status = l.LoadTestStopping
						}
						ui.Text(c, status).Muted()
					})
				}
				if s.lastErr != "" {
					ui.Wrap(c, s.lastErr).FillWidth().Color(theme.Danger)
				}

				// Thread group configuration card
				studioCard(c, l.LoadTestMode, icons.Timer, func() {
					ui.Choice(c, &p.ThreadGroup.Mode, loadtest.LoadModes, a.loadtestModeLabel)
					ui.Choice(c, &s.byIterations, []bool{false, true}, func(iterations bool) string {
						if iterations {
							return l.LoadTestByIteration
						}
						return l.LoadTestByDuration
					})
					ui.Row(c).FillWidth().Gap(Space2).Children(func() {
						if p.ThreadGroup.Mode != loadtest.ModeSpike {
							ui.Column(c).Grow(1).Gap(Space1).Children(func() {
								ui.Text(c, l.LoadTestConcurrency).FontSize(theme.Metrics.FontSizeS).Muted()
								ui.TextField(c, &s.concurrency, l.LoadTestConcurrency, "5").FillWidth()
							})
						}
						ui.Column(c).Grow(1).Gap(Space1).Children(func() {
							if s.byIterations {
								ui.Text(c, l.LoadTestIterations).FontSize(theme.Metrics.FontSizeS).Muted()
								ui.TextField(c.Key("iterations"), &s.iterations, l.LoadTestIterations, "1").FillWidth()
							} else {
								ui.Text(c, l.LoadTestDurationMs).FontSize(theme.Metrics.FontSizeS).Muted()
								ui.TextField(c.Key("duration"), &s.durationMs, l.LoadTestDurationMs, "5000").FillWidth()
							}
						})
					})
					ui.Row(c).FillWidth().Gap(Space2).Children(func() {
						switch p.ThreadGroup.Mode {
						case loadtest.ModeRampUp:
							ui.Column(c).Grow(1).Gap(Space1).Children(func() {
								ui.Text(c, l.LoadTestRampUpMs).FontSize(theme.Metrics.FontSizeS).Muted()
								ui.TextField(c, &s.rampUpMs, l.LoadTestRampUpMs, "2000").FillWidth()
							})
						case loadtest.ModeStairs:
							ui.Column(c).Grow(1).Gap(Space1).Children(func() {
								ui.Text(c, l.LoadTestStairSteps).FontSize(theme.Metrics.FontSizeS).Muted()
								ui.TextField(c, &s.stairSteps, l.LoadTestStairSteps, "3").FillWidth()
							})
							ui.Column(c).Grow(1).Gap(Space1).Children(func() {
								ui.Text(c, l.LoadTestStairHoldMs).FontSize(theme.Metrics.FontSizeS).Muted()
								ui.TextField(c, &s.stairHoldMs, l.LoadTestStairHoldMs, "1500").FillWidth()
							})
						case loadtest.ModeSpike:
							ui.Column(c).Grow(1).Gap(Space1).Children(func() {
								ui.Text(c, l.LoadTestSpikeBase).FontSize(theme.Metrics.FontSizeS).Muted()
								ui.TextField(c, &s.spikeBase, l.LoadTestSpikeBase, "2").FillWidth()
							})
							ui.Column(c).Grow(1).Gap(Space1).Children(func() {
								ui.Text(c, l.LoadTestSpikePeak).FontSize(theme.Metrics.FontSizeS).Muted()
								ui.TextField(c, &s.spikePeak, l.LoadTestSpikePeak, "10").FillWidth()
							})
							ui.Column(c).Grow(1).Gap(Space1).Children(func() {
								ui.Text(c, l.LoadTestSpikeAtMs).FontSize(theme.Metrics.FontSizeS).Muted()
								ui.TextField(c, &s.spikeAtMs, l.LoadTestSpikeAtMs, "1500").FillWidth()
							})
							ui.Column(c).Grow(1).Gap(Space1).Children(func() {
								ui.Text(c, l.LoadTestSpikeDurMs).FontSize(theme.Metrics.FontSizeS).Muted()
								ui.TextField(c, &s.spikeDurMs, l.LoadTestSpikeDurMs, "2000").FillWidth()
							})
						}
					})
					ui.Text(c, l.LoadTestWorkers).FontSize(theme.Metrics.FontSizeS).Muted()
					ui.TextField(c, &s.workersInput, l.LoadTestWorkers, l.LoadTestWorkersHint).FillWidth()
				})

				// Scenario steps card
				studioCard(c, l.LoadTestSteps, icons.Layers, func() {
					ui.Row(c).FillWidth().Gap(Space2).Children(func() {
						if ui.Button(c, l.LoadTestAddStep).Icon(icons.Plus).Small().Outline().Clicked() {
							c.After(func() {
								req := model.NewRequest(storage.NewID())
								req.Method = model.MethodGet
								p.Steps = append(p.Steps, loadtest.Step{
									ID:      storage.NewID(),
									Name:    fmt.Sprintf("Step %d", len(p.Steps)+1),
									Request: req,
								})
							})
						}
						if ui.Button(c, l.LoadTestImportTab).Icon(icons.Copy).Small().Outline().Clicked() {
							c.After(func() {
								if active := a.Active(); active != nil && active.Kind == requestTabKind {
									req := active.Request.Clone()
									name := req.Name
									if name == "" {
										name = fmt.Sprintf("Step %d", len(p.Steps)+1)
									}
									p.Steps = append(p.Steps, loadtest.Step{
										ID:      storage.NewID(),
										Name:    name,
										Request: req,
									})
								}
							})
						}
					})
					for i := range p.Steps {
						sc := c.KeyInt(i)
						step := &p.Steps[i]
						ui.Row(sc).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
							ui.Select(sc, &step.Request.Method, model.Methods, requestMethodLabel).Width(Space6 * 4)
							ui.TextField(sc, &step.Name, l.LoadTestPlanName, "Step").Width(Space6 * 6)
							ui.TextField(sc, &step.Request.URL, l.LoadTestStepURL, "http://127.0.0.1:8080/api").Grow(1)
							if len(p.Steps) > 1 && ui.Button(sc, a.S.Common.Delete).Icon(icons.Trash2).IconOnly().Ghost().Clicked() {
								idx := i
								sc.After(func() {
									p.Steps = append(p.Steps[:idx], p.Steps[idx+1:]...)
								})
							}
						})
					}
				})

				// Report & Trend Visualization
				if s.report != nil {
					status := l.LoadTestCompleted
					if s.report.Stopped {
						status = l.LoadTestStopped
					}
					ui.Wrap(c, s.report.PlanName+" · "+status).FillWidth().Muted()
					a.loadtestReportView(c, *s.report)
				} else if s.runFailed {
					ui.Text(c, l.LoadTestFailed).Color(theme.Danger)
				} else if !busy {
					ui.Wrap(c, l.LoadTestNoResults).Muted()
				}
			})
		})
	})
}

func (a *App) loadtestReportView(c ui.C, rep loadtest.Report) {
	theme, l := c.Theme(), a.S.P3
	m := rep.Metrics

	// Metrics summary strip
	ui.Row(c).FillWidth().Gap(Space2).Children(func() {
		a.loadtestMetricCard(c.Key("total"), l.LoadTestTotalReqs, strconv.FormatInt(m.TotalRequests, 10), theme.Foreground)
		a.loadtestMetricCard(c.Key("tps"), l.LoadTestTPS, fmt.Sprintf("%.1f/s", m.TPS), theme.Primary)
		errColor := theme.Foreground
		if m.ErrorCount > 0 {
			errColor = theme.Danger
		}
		a.loadtestMetricCard(c.Key("err"), l.LoadTestErrorRate, fmt.Sprintf("%.1f%% (%d)", m.ErrorRate*100, m.ErrorCount), errColor)
		a.loadtestMetricCard(c.Key("avg"), l.LoadTestAvgMs, fmt.Sprintf("%.1f ms", m.AvgMs), theme.Foreground)
		a.loadtestMetricCard(c.Key("p50"), l.LoadTestP50, fmt.Sprintf("%.1f ms", m.P50Ms), theme.Foreground)
		a.loadtestMetricCard(c.Key("p95"), l.LoadTestP95, fmt.Sprintf("%.1f ms", m.P95Ms), theme.Foreground)
		a.loadtestMetricCard(c.Key("p99"), l.LoadTestP99, fmt.Sprintf("%.1f ms", m.P99Ms), theme.Foreground)
	})

	// Trend bar chart using Viva Slot.Draw
	if len(rep.Trend) > 0 {
		studioCard(c, l.LoadTestTrend, icons.Activity, func() {
			trend := rep.Trend
			barColor := theme.Primary
			errBarColor := theme.Danger
			gridColor := theme.Border
			ui.Slot(c).FillWidth().Height(Space6 * 5).Draw(func(d *ui.DrawContext) {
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
				// Baseline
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

	// Result Tree (bounded)
	studioCard(c, l.LoadTestResultTree, icons.ListFilter, func() {
		limit := min(len(rep.ResultTree), 50)
		for i := 0; i < limit; i++ {
			sample := rep.ResultTree[len(rep.ResultTree)-1-i]
			rc := c.KeyInt(i)
			statusColor := a.palette.StatusColor(theme, sample.StatusCode)
			if sample.Error != "" {
				statusColor = theme.Danger
			}
			ui.Row(rc).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(rc, fmt.Sprintf("VU#%d", sample.VUID)).Width(Space6 * 2).FontSize(theme.Metrics.FontSizeS).Muted()
				ui.Text(rc, sample.Method).Width(Space6 * 2).Bold().FontSize(theme.Metrics.FontSizeS)
				ui.Text(rc, sample.StepName).Width(Space6 * 5).Ellipsis().FontSize(theme.Metrics.FontSizeS)
				ui.Text(rc, strconv.Itoa(sample.StatusCode)).Width(Space6 * 2).Color(statusColor).Bold().FontSize(theme.Metrics.FontSizeS)
				ui.Text(rc, fmt.Sprintf("%.1f ms", sample.LatencyMs)).Width(Space6 * 3).FontSize(theme.Metrics.FontSizeS).Muted()
				if sample.Error != "" {
					ui.Text(rc, sample.Error).Grow(1).Ellipsis().Color(theme.Danger).FontSize(theme.Metrics.FontSizeS)
				} else {
					ui.Text(rc, sample.URL).Grow(1).Ellipsis().Muted().FontSize(theme.Metrics.FontSizeS)
				}
			})
		}
	})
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
