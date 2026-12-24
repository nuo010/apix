package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/apix/apix/internal/functional"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/runner"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type functionalRunJob struct {
	suite        functional.Suite
	collections  []model.Collection
	environments []model.Environment
	settings     model.Settings
}

type functionalState struct {
	confirmOpen bool
	loaded      bool
	dir         string
	store       *functional.Store
	suites      []functional.Suite
	selectedID  string
	draft       functional.Suite

	// Step builder selectors
	pickColID string
	pickReqID string

	job    *functionalRunJob
	effect *ui.EffectState[functional.SuiteReport, *functionalRunJob]
	report *functional.SuiteReport
}

func (a *App) ensureFunctionalLoaded() {
	st := &a.functional
	if st.loaded {
		return
	}
	st.loaded = true
	dir, err := storage.Dir()
	if err != nil {
		return
	}
	st.dir = dir
	s, err := functional.OpenStore(dir)
	if err != nil {
		return
	}
	st.store = s
	st.suites = s.List()
	if len(st.suites) > 0 {
		a.selectFunctionalSuite(st.suites[0])
	}
}

func (a *App) selectFunctionalSuite(suite functional.Suite) {
	st := &a.functional
	st.selectedID = suite.ID
	st.draft = suite.Clone()
	st.report = nil
}

func (a *App) declareFunctional(c ui.C) {
	st := &a.functional
	if st.job == nil {
		return
	}
	if st.effect == nil {
		st.effect = ui.NewEffectKeyed(func(ctx context.Context, job *functionalRunJob) (functional.SuiteReport, error) {
			rep := functional.Run(ctx, a.Svc.Requests, job.collections, job.environments, job.settings, job.suite, functional.RunOptions{})
			return rep, nil
		})
	}
	ui.Effect(c.Key("functional-run"), st.effect, st.job)
	rep, _, ok := st.effect.Take()
	if !ok {
		return
	}
	st.job = nil
	st.report = &rep
}

func (a *App) functionalPage(c ui.C) {
	a.ensureFunctionalLoaded()
	c = c.Key("functional-page")
	ui.Row(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
		a.functionalSidebar(c)
		ui.Divider(c).Vertical()
		a.functionalDetail(c)
	})
	a.functionalDeleteDialog(c)
}

// functionalDeleteDialog keeps a suite deletion deliberate: the list is short and
// a removed suite's steps are not recoverable.
func (a *App) functionalDeleteDialog(c ui.C) {
	st, labels := &a.functional, a.S.Functional
	if !st.confirmOpen {
		return
	}
	ui.Modal(c, &st.confirmOpen, labels.Delete, func() {
		ui.Wrap(c, labels.ConfirmDelete)
		ui.Text(c, st.draft.Name).Bold().Ellipsis()
	}, func() {
		if ui.Button(c, a.S.Common.Cancel).Outline().Clicked() {
			st.confirmOpen = false
		}
		if ui.Button(c, a.S.Common.Delete).Destructive().Clicked() {
			id := st.selectedID
			c.After(func() {
				st.confirmOpen = false
				if st.store != nil {
					_ = st.store.Delete(id)
					st.suites = st.store.List()
				} else {
					st.suites = slices.DeleteFunc(st.suites, func(su functional.Suite) bool { return su.ID == id })
				}
				if len(st.suites) > 0 {
					a.selectFunctionalSuite(st.suites[0])
				} else {
					st.selectedID = ""
				}
			})
		}
	})
}

func (a *App) functionalSidebar(c ui.C) {
	st, theme, labels := &a.functional, c.Theme(), a.S.Functional
	ui.Column(c).Width(Space6 * 12).Shrink(0).FillHeight().Background(a.palette.Sidebar).Children(func() {
		ui.Column(c).FillWidth().Pad(Space3).Gap(Space2).Children(func() {
			a.studioSidebarHeader(c, icons.ListChecks, labels.Title, func() {
				if ui.Button(c, labels.NewSuite).Icon(icons.Plus).IconOnly().Tooltip(labels.NewSuite).Clicked() {
					c.After(func() {
						suite := functional.Suite{
							ID:   storage.NewID(),
							Name: fmt.Sprintf("Suite %d", len(st.suites)+1),
						}
						if st.store != nil {
							if saved, err := st.store.Save(suite); err == nil {
								st.suites = st.store.List()
								a.selectFunctionalSuite(saved)
								return
							}
						}
						st.suites = append(st.suites, suite)
						a.selectFunctionalSuite(suite)
					})
				}
			})
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Children(func() {
				if len(st.suites) == 0 {
					ui.Wrap(c, labels.NoSuites).FillWidth().Pad(Space3).Muted()
					return
				}
				for i, suite := range st.suites {
					kc := c.KeyInt(i)
					selected := suite.ID == st.selectedID
					btn := ui.ButtonBase(kc, suite.Name).FillWidth().Pad(Space2).Gap(Space2).
						Justify(ui.Start).Radius(theme.Metrics.RadiusControl).
						Hover(ui.Look{}.Background(theme.Hover)).
						Pressed(ui.Look{}.Background(theme.Muted)).
						Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
					if selected {
						btn.Background(theme.Accent)
					}
					btn.Children(func() {
						ui.Icon(kc, icons.ListChecks).Size(Space4, Space4).Color(theme.Primary)
						ui.Column(kc).Grow(1).MinWidth(0).Children(func() {
							ui.Text(kc, suite.Name).Bold().Ellipsis()
							ui.Text(kc, fmt.Sprintf("%d %s", len(suite.Steps), labels.Steps)).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
						})
					})
					if btn.Clicked() {
						chosen := suite
						c.After(func() { a.selectFunctionalSuite(chosen) })
					}
				}
			})
		})
	})
}

func (a *App) functionalDetail(c ui.C) {
	st, theme, labels := &a.functional, c.Theme(), a.S.Functional
	ui.Scroll(c).Grow(1).MinWidth(0).FillHeight().Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Pad(Space4).Gap(Space4).Children(func() {
			if st.selectedID == "" {
				ui.Wrap(c, labels.NoSuites).FillWidth().Muted()
				return
			}
			running := st.job != nil

			// Header actions
			ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(c, st.draft.Name).Weight(themes.WeightSemibold).FontSize(theme.Metrics.FontSizeL).Grow(1).MinWidth(0).Ellipsis()
				runLabel := labels.Run
				if running {
					runLabel = labels.Running
				}
				if ui.Button(c, runLabel).Icon(icons.Play).Disabled(running || len(st.draft.Steps) == 0).Clicked() {
					c.After(func() {
						st.job = &functionalRunJob{
							suite:        st.draft.Clone(),
							collections:  a.Svc.Collections.List(),
							environments: a.Svc.Environments.List(),
							settings:     a.Svc.Settings.Get(),
						}
					})
				}
				if ui.Button(c, labels.Save).Icon(icons.Save).Outline().Clicked() {
					c.After(func() {
						if st.store != nil {
							saved, err := st.store.Save(st.draft)
							if err != nil {
								a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
								return
							}
							st.draft = saved
							st.suites = st.store.List()
						}
						a.Toast(labels.Save, st.draft.Name, ui.ToastSuccess)
					})
				}
				if ui.Button(c, labels.CopyCLI).Icon(icons.Copy).Outline().Clicked() {
					cmd := functional.HeadlessCommand(st.draft, st.dir)
					c.After(func() {
						_ = app.SetClipboardText(cmd)
						a.Toast(labels.Copied, cmd, ui.ToastSuccess)
					})
				}
				if ui.Button(c, labels.Delete).Icon(icons.Trash2).Outline().Clicked() {
					st.confirmOpen = true
				}
			})

			// Suite settings card
			envs := a.Svc.Environments.List()
			envIDs := make([]string, 0, len(envs)+1)
			envIDs = append(envIDs, "")
			envNames := map[string]string{"": labels.NoEnvironment}
			for _, e := range envs {
				envIDs = append(envIDs, e.ID)
				envNames[e.ID] = e.Name
			}
			studioCard(c, labels.Title, icons.Settings, func() {
				ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
					ui.TextField(c, &st.draft.Name, labels.SuiteName, labels.SuiteName).Grow(1).MinWidth(0)
					ui.Select(c, &st.draft.EnvironmentID, envIDs, func(id string) string {
						if n, ok := envNames[id]; ok {
							return n
						}
						return labels.NoEnvironment
					}).Label(labels.Environment).Width(Space6 * 8)
				})
				ui.Row(c).FillWidth().Gap(Space4).Items(ui.Center).Children(func() {
					ui.Switch(c, &st.draft.Bail, labels.Bail)
					ui.Switch(c, &st.draft.UseCookieSession, labels.CookieSession)
				})
			})

			// Cross-Collection Steps Card
			cols := a.Svc.Collections.List()
			studioCard(c, labels.Steps, icons.Layers, func() {
				if len(st.draft.Steps) == 0 {
					ui.Text(c, labels.NoSteps).Muted()
				}
				for i, step := range st.draft.Steps {
					kc := c.KeyInt(i)
					stepTitle := step.Name
					if stepTitle == "" {
						stepTitle = step.RequestID
					}
					ui.Row(kc).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
						ui.Text(kc, fmt.Sprintf("%d.", i+1)).Muted().Width(Space6).Shrink(0)
						ui.Text(kc, stepTitle).Bold().Grow(1).MinWidth(0).Ellipsis()
						ui.Text(kc, step.CollectionID).Muted().FontSize(theme.Metrics.FontSizeS).Width(Space6 * 6).Ellipsis()
						if ui.Button(kc, labels.RemoveStep).Icon(icons.Trash2).Outline().Clicked() {
							idx := i
							c.After(func() {
								st.draft.Steps = append(st.draft.Steps[:idx], st.draft.Steps[idx+1:]...)
							})
						}
					})
				}
				ui.Divider(c)
				if len(cols) > 0 {
					colIDs := make([]string, 0, len(cols))
					colByID := make(map[string]model.Collection, len(cols))
					for _, col := range cols {
						colIDs = append(colIDs, col.ID)
						colByID[col.ID] = col
					}
					if _, ok := colByID[st.pickColID]; !ok {
						st.pickColID = colIDs[0]
					}
					var reqs []model.Request
					collectFunctionalRequests(colByID[st.pickColID].Items, &reqs)
					reqIDs := make([]string, 0, len(reqs))
					reqNames := make(map[string]string, len(reqs))
					for _, r := range reqs {
						reqIDs = append(reqIDs, r.ID)
						reqNames[r.ID] = fmt.Sprintf("[%s] %s", r.Method, r.Name)
					}
					if _, ok := reqNames[st.pickReqID]; !ok && len(reqIDs) > 0 {
						st.pickReqID = reqIDs[0]
					}
					ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
						ui.Select(c, &st.pickColID, colIDs, func(id string) string { return colByID[id].Name }).
							Label(labels.PickCollection).Width(Space6 * 8)
						if len(reqIDs) > 0 {
							ui.Select(c, &st.pickReqID, reqIDs, func(id string) string { return reqNames[id] }).
								Label(labels.PickRequest).Grow(1)
							if ui.Button(c, labels.AddStep).Icon(icons.Plus).Clicked() {
								colID, reqID, reqName := st.pickColID, st.pickReqID, reqNames[st.pickReqID]
								c.After(func() {
									st.draft.Steps = append(st.draft.Steps, functional.Step{
										ID:           storage.NewID(),
										Name:         reqName,
										CollectionID: colID,
										RequestID:    reqID,
									})
								})
							}
						}
					})
				}
			})

			// Results & Assertions Summary Card
			studioCard(c, labels.Results, icons.Check, func() {
				if st.report == nil {
					ui.Text(c, labels.NoResults).Muted()
					return
				}
				rep := st.report
				outcomeColor := theme.Success
				if rep.Outcome == runner.Failed {
					outcomeColor = theme.Danger
				}
				ui.Row(c).FillWidth().Gap(Space4).Items(ui.Center).Children(func() {
					ui.Text(c, strings.ToUpper(string(rep.Outcome))).Bold().Color(outcomeColor)
					ui.Text(c, fmt.Sprintf("%s: %d  %s: %d  %s: %d",
						labels.Passed, rep.PassedSteps, labels.Failed, rep.FailedSteps, labels.Skipped, rep.SkippedSteps))
					ui.Text(c, fmt.Sprintf("%s: %d/%d", labels.Assertions, rep.PassedAssertions, rep.TotalAssertions)).Muted()
					ui.Text(c, fmt.Sprintf("%dms", rep.DurationMs)).Muted()
				})
				ui.Divider(c)
				for i, step := range rep.Steps {
					kc := c.KeyInt(i)
					col := theme.Success
					if step.Outcome == runner.Failed {
						col = theme.Danger
					} else if step.Outcome == runner.Skipped {
						col = theme.MutedForeground
					}
					ui.Row(kc).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
						ui.Text(kc, fmt.Sprintf("#%d", step.Ordinal)).Muted().Width(Space6 * 2).Shrink(0)
						ui.Text(kc, step.Name).Grow(1).MinWidth(0).Ellipsis()
						ui.Text(kc, string(step.Outcome)).Bold().Color(col).Width(Space6 * 4).Shrink(0)
						if step.StatusCode > 0 {
							ui.Text(kc, fmt.Sprintf("%d", step.StatusCode)).Color(a.palette.StatusColor(theme, step.StatusCode)).Width(Space6 * 2).Shrink(0)
						}
						ui.Text(kc, fmt.Sprintf("%dms", step.DurationMs)).Muted().Width(Space6 * 3).Shrink(0)
					})
					if step.Error != "" {
						ui.Wrap(kc, step.Error).FillWidth().FontSize(theme.Metrics.FontSizeS).Color(theme.Danger)
					}
				}
			})
		})
	})
}

func collectFunctionalRequests(items []model.Item, out *[]model.Request) {
	for _, item := range items {
		if item.Type == model.ItemRequest && item.Request != nil {
			*out = append(*out, *item.Request)
		}
		collectFunctionalRequests(item.Items, out)
	}
}
