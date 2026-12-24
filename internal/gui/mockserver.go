package gui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/mockserver"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

var errMockPort = errors.New("invalid mock port")

type mockserverState struct {
	confirmOpen bool
	loaded      bool
	dir         string
	store       *mockserver.Store
	mgr         *mockserver.Manager
	servers     []mockserver.ServerConfig
	selectedID  string

	draft            mockserver.ServerConfig
	portText         string
	delayText        string
	selectedRoute    int
	selectedExample  int
	statusText       string
	exampleDelayText string
	headerText       string
	editorKey        string
	settingsOpen     bool
	tab              int
	scriptPick       string
	routePick        string

	logEffect *ui.EffectState[struct{}, int]
	logSeq    int
}

func (a *App) ensureMockServerLoaded() {
	st := &a.mockserver
	if st.mgr == nil {
		st.mgr = mockserver.NewManager()
	}
	if st.loaded {
		return
	}
	st.loaded = true
	dir, err := storage.Dir()
	if err != nil {
		return
	}
	st.dir = dir
	s, err := mockserver.OpenStore(dir)
	if err != nil {
		return
	}
	st.store = s
	st.servers = s.List()
	if len(st.servers) > 0 && st.selectedID == "" {
		a.selectMockServer(st.servers[0])
	}
}

func (a *App) selectMockServer(cfg mockserver.ServerConfig) {
	st := &a.mockserver
	st.selectedID = cfg.ID
	st.draft = cfg.Clone()
	st.portText = strconv.Itoa(cfg.Port)
	st.delayText = strconv.Itoa(cfg.DefaultDelayMs)
	st.selectedRoute = 0
	st.selectedExample = 0
	st.editorKey = ""
	st.settingsOpen = false
	a.refreshMockRoutes()
}

func (a *App) createMockServer() {
	st := &a.mockserver
	cfg := mockserver.DefaultServerConfig(fmt.Sprintf("%s %d", a.S.MockServer.Title, len(st.servers)+1))
	cfg.Routes = nil
	if st.store != nil {
		if saved, err := st.store.Save(cfg); err == nil {
			st.servers = st.store.List()
			a.selectMockServer(saved)
			return
		}
	}
	st.servers = append(st.servers, cfg)
	a.selectMockServer(cfg)
}

func (a *App) refreshMockRoutes() {
	st := &a.mockserver
	if a.Svc.Collections == nil {
		return
	}
	generated := mockserver.RoutesFromCollections(a.Svc.Collections.List(), st.draft.CollectionIDs)
	st.draft.Routes = mockserver.MergeCollectionRoutes(st.draft.Routes, generated)
}

func (a *App) reloadMockView() {
	a.refreshMockRoutes()
	a.mockserver.editorKey = ""
}

// refreshMockServer reloads collection routes and, when the server is running,
// saves and restarts it so the new routes are the ones being served.
func (a *App) refreshMockServer() {
	st := &a.mockserver
	id := st.selectedID
	running := false
	if st.mgr != nil && id != "" {
		_, running = st.mgr.Running(id)
	}
	a.reloadMockView()
	if id == "" {
		return
	}
	if err := a.saveCurrentMockServer(); err != nil {
		msg := err.Error()
		if errors.Is(err, errMockPort) {
			msg = a.S.MockServer.BadPort
		}
		a.Toast(a.S.Common.Error, msg, ui.ToastError)
		return
	}
	if !running {
		return
	}
	_ = st.mgr.Stop(id)
	if _, err := st.mgr.Start(st.draft, a.Svc.Collections.List()); err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
	}
}

func (a *App) declareMockServer(c ui.C) {
	st := &a.mockserver
	if st.mgr == nil {
		return
	}
	if st.logEffect == nil {
		mgr := st.mgr
		st.logEffect = ui.NewEffect[struct{}, int](func(ctx context.Context) (struct{}, error) {
			wake := mgr.Wake()
			if wake == nil {
				<-ctx.Done()
				return struct{}{}, ctx.Err()
			}
			select {
			case <-ctx.Done():
				return struct{}{}, ctx.Err()
			case <-wake:
				return struct{}{}, nil
			}
		})
	}
	if _, _, ok := st.logEffect.Take(); ok {
		st.logSeq++
	}
	ui.Effect(c.Key("mock-logs"), st.logEffect, st.logSeq)
}

func (a *App) mockServerPage(c ui.C) {
	a.ensureMockServerLoaded()
	c = c.Key("mockserver-page")
	ui.Row(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
		a.mockServerSidebar(c)
		ui.Divider(c).Vertical()
		a.mockServerDetail(c)
	})
	a.mockServerDeleteDialog(c)
}

// mockServerDeleteDialog asks before dropping a saved server configuration.
func (a *App) mockServerDeleteDialog(c ui.C) {
	st, labels := &a.mockserver, a.S.MockServer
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
				a.deleteMockServer(id)
			})
		}
	})
}

func (a *App) mockServerSidebar(c ui.C) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	ui.Column(c).Width(Space6 * 8).Shrink(0).FillHeight().Background(a.palette.Sidebar).Children(func() {
		ui.Column(c).FillWidth().Pad(Space3).Gap(Space2).Children(func() {
			a.studioSidebarHeader(c, icons.Radio, labels.Title, func() {
				if ui.Button(c, labels.NewServer).Icon(icons.Plus).IconOnly().Tooltip(labels.NewServer).Clicked() {
					c.After(func() { a.createMockServer() })
				}
			})
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Children(func() {
				for i, srv := range st.servers {
					kc := c.KeyInt(i)
					selected := srv.ID == st.selectedID
					_, running := st.mgr.Running(srv.ID)
					name := srv.Name
					if selected && strings.TrimSpace(st.draft.Name) != "" {
						name = st.draft.Name
					}
					btn := ui.ButtonBase(kc, name).FillWidth().Pad(Space2).Gap(Space2).
						Justify(ui.Start).Radius(theme.Metrics.RadiusControl).
						Hover(ui.Look{}.Background(theme.Hover)).
						Pressed(ui.Look{}.Background(theme.Muted)).
						Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
					if selected {
						btn.Background(theme.Secondary)
					}
					btn.Children(func() {
						dot := theme.MutedForeground
						if running {
							dot = theme.Success
						}
						statusDot(kc, dot)
						ui.Column(kc).Grow(1).MinWidth(0).Children(func() {
							color := theme.Foreground
							if selected {
								color = theme.Primary
							}
							ui.Text(kc, name).Bold().Color(color).Ellipsis()
							if running {
								ui.Text(kc, labels.Running).FontSize(theme.Metrics.FontSizeS).Color(theme.Success).Ellipsis()
							}
						})
					})
					if btn.Clicked() {
						chosen := srv
						c.After(func() { a.selectMockServer(chosen) })
					}
				}
			})
		})
	})
}

func (a *App) mockServerDetail(c ui.C) {
	st := &a.mockserver
	if st.selectedID == "" {
		a.mockServerEmpty(c)
		return
	}
	a.trackMockEditor()
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
		a.mockServerHeader(c)
		if st.settingsOpen {
			a.mockServerSettings(c)
		}
		a.mockServerTabs(c)
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Scrollbars().Children(func() {
			switch st.tab {
			case 1:
				a.mockServerScriptTab(c)
			case 2:
				a.mockServerLogsTab(c)
			case 3:
				a.mockServerStateTab(c)
			default:
				a.mockServerRoutesTab(c)
			}
		})
	})
}

func (a *App) mockServerEmpty(c ui.C) {
	theme, labels := c.Theme(), a.S.MockServer
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Items(ui.Center).Justify(ui.Center).Gap(Space3).Children(func() {
		ui.Icon(c, icons.Radio).Size(Space6*2, Space6*2).Color(theme.Primary)
		ui.Text(c, labels.EmptyTitle).Weight(themes.WeightSemibold).FontSize(theme.Metrics.FontSizeL)
		ui.Wrap(c, labels.NoServers).Width(Space6 * 16).Color(theme.MutedForeground)
		if ui.Button(c, labels.NewServer).Icon(icons.Plus).Clicked() {
			c.After(func() { a.createMockServer() })
		}
	})
}

func (a *App) mockServerHeader(c ui.C) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	addr, running := st.mgr.Running(st.selectedID)
	ui.Column(c).FillWidth().Shrink(0).Pad(Space3).Gap(Space2).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ui.Text(c, st.draft.Name).Weight(themes.WeightSemibold).FontSize(theme.Metrics.FontSizeM).Grow(1).MinWidth(0).Ellipsis()
			if running {
				base := "http://" + addr
				ui.Text(c, base).Color(theme.Success).FontSize(theme.Metrics.FontSizeS).Ellipsis()
				if ui.Button(c, labels.CopyURL).Icon(icons.Copy).IconOnly().Outline().Tooltip(labels.CopyURL).Clicked() {
					c.After(func() {
						_ = app.SetClipboardText(base)
						a.Toast(labels.Copied, base, ui.ToastSuccess)
					})
				}
			} else {
				ui.Text(c, labels.Stopped).Muted().FontSize(theme.Metrics.FontSizeS)
			}
		})
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			if ui.Button(c, labels.Start).Icon(icons.Play).Disabled(running).Clicked() {
				c.After(func() { a.startMockServer() })
			}
			if ui.Button(c, labels.Stop).Icon(icons.Square).Outline().Disabled(!running).Clicked() {
				id := st.selectedID
				c.After(func() { _ = st.mgr.Stop(id) })
			}
			if ui.Button(c, labels.Refresh).Icon(icons.RefreshCw).Outline().Clicked() {
				c.After(func() { a.refreshMockServer() })
			}
			ui.Spacer(c).Grow(1)
			if ui.Button(c, labels.CopyCLI).Icon(icons.Copy).Outline().Clicked() {
				c.After(func() { a.copyMockCommand() })
			}
			if ui.Button(c, labels.EditServer).Icon(icons.Pencil).Outline().Clicked() {
				c.After(func() { st.settingsOpen = !st.settingsOpen })
			}
			if ui.Button(c, labels.Delete).Icon(icons.Trash2).Outline().Clicked() {
				st.confirmOpen = true
			}
		})
	})
	ui.Divider(c)
}

func (a *App) startMockServer() {
	st, labels := &a.mockserver, a.S.MockServer
	if err := a.saveCurrentMockServer(); err != nil {
		msg := err.Error()
		if errors.Is(err, errMockPort) {
			msg = labels.BadPort
		}
		a.Toast(a.S.Common.Error, msg, ui.ToastError)
		return
	}
	a.refreshMockRoutes()
	bound, err := st.mgr.Start(st.draft, a.Svc.Collections.List())
	if err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		return
	}
	a.Toast(labels.Running, "http://"+bound, ui.ToastSuccess)
}

func (a *App) copyMockCommand() {
	st, labels := &a.mockserver, a.S.MockServer
	if err := a.applyMockNumbers(); err != nil {
		a.Toast(a.S.Common.Error, labels.BadPort, ui.ToastError)
		return
	}
	cmd := mockserver.HeadlessCommand(st.draft, st.dir)
	_ = app.SetClipboardText(cmd)
	a.Toast(labels.Copied, cmd, ui.ToastSuccess)
}

func (a *App) deleteMockServer(id string) {
	st := &a.mockserver
	_ = st.mgr.Stop(id)
	if st.store != nil {
		_ = st.store.Delete(id)
		st.servers = st.store.List()
	} else {
		st.servers = slices.DeleteFunc(st.servers, func(s mockserver.ServerConfig) bool { return s.ID == id })
	}
	if len(st.servers) > 0 {
		a.selectMockServer(st.servers[0])
		return
	}
	st.selectedID = ""
	st.draft = mockserver.ServerConfig{}
	st.editorKey = ""
	st.settingsOpen = false
}

func (a *App) mockServerSettings(c ui.C) {
	st, labels := &a.mockserver, a.S.MockServer
	ui.Column(c).FillWidth().Shrink(0).Pad(Space3).Gap(Space2).Background(c.Theme().Card).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			ui.TextField(c, &st.draft.Name, labels.ServerName, labels.ServerName).Grow(1).MinWidth(0)
			ui.TextField(c, &st.draft.Host, labels.Host, "127.0.0.1").Width(Space6 * 7)
			ui.TextField(c, &st.portText, labels.Port, "8088").Width(Space6 * 4)
			ui.TextField(c, &st.delayText, labels.DefaultDelayMs, "0").Width(Space6 * 5)
		})
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ui.TextField(c, &st.draft.APIKey, labels.APIKey, labels.APIKeyHint).Grow(1).MinWidth(0)
			ui.Switch(c, &st.draft.CORSEnabled, labels.CORS)
		})
		ui.Text(c, labels.LinkedCols).Bold().FontSize(c.Theme().Metrics.FontSizeS)
		cols := a.Svc.Collections.List()
		if len(cols) == 0 {
			ui.Text(c, labels.NoCollections).Muted()
		} else {
			ui.Flow(c).FillWidth().Gap(Space2).Children(func() {
				for i, col := range cols {
					kc := c.KeyInt(i)
					checked := slices.Contains(st.draft.CollectionIDs, col.ID)
					if ui.Checkbox(kc, &checked, col.Name).Changed() {
						colID := col.ID
						want := checked
						c.After(func() {
							if want && !slices.Contains(st.draft.CollectionIDs, colID) {
								st.draft.CollectionIDs = append(st.draft.CollectionIDs, colID)
							} else if !want {
								st.draft.CollectionIDs = slices.DeleteFunc(st.draft.CollectionIDs, func(s string) bool { return s == colID })
							}
							a.reloadMockView()
						})
					}
				}
			})
		}
		if ui.Button(c, labels.Save).Icon(icons.Save).Clicked() {
			c.After(func() { a.toastMockSave() })
		}
	})
	ui.Divider(c)
}

func (a *App) mockServerTabs(c ui.C) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	tabs := []string{labels.Routes, labels.TabScript, labels.TabLogs, labels.TabState}
	ui.Row(c).FillWidth().Shrink(0).Height(TabBarHeight).PadX(Space3).Gap(Space1).Items(ui.Center).Children(func() {
		for i, caption := range tabs {
			button := ui.TabBase(c.KeyInt(i), &st.tab, i, caption).Height(TabBarHeight).PadX(Space3).
				Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).
				Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
			button.Children(func() {
				color := theme.MutedForeground
				if st.tab == i {
					color = theme.Primary
					ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Height(2).Background(theme.Primary)
				}
				ui.Text(c, caption).Color(color)
			})
		}
	})
	ui.Divider(c)
}

func (a *App) mockServerRoutesTab(c ui.C) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	conflicts := mockserver.ConflictGroupCount(st.draft.Routes)
	noRoute := st.selectedRoute < 0 || st.selectedRoute >= len(st.draft.Routes)
	exampleCount := 0
	if !noRoute {
		exampleCount = len(st.draft.Routes[st.selectedRoute].Examples)
	}
	ui.Column(c).FillWidth().Pad(Space3).Gap(Space3).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			if ui.Button(c, labels.AddRoute).Icon(icons.Plus).Clicked() {
				c.After(func() { a.addMockRoute() })
			}
			if ui.Button(c, labels.AddExample).Icon(icons.Plus).Outline().Disabled(noRoute).Clicked() {
				c.After(func() { a.addMockExample() })
			}
			ui.Text(c, fmt.Sprintf("%s %d", labels.ExampleCount, exampleCount)).Muted().FontSize(theme.Metrics.FontSizeS)
			if conflicts > 0 {
				ui.Icon(c, icons.TriangleAlert).Size(Space4, Space4).Color(a.palette.Warning)
				ui.Text(c, fmt.Sprintf("%s %d", labels.Conflict, conflicts)).Color(a.palette.Warning).FontSize(theme.Metrics.FontSizeS)
			}
			ui.Spacer(c).Grow(1)
			if ui.Button(c, labels.Save).Icon(icons.Save).Outline().Disabled(st.selectedID == "").Clicked() {
				c.After(func() { a.toastMockSave() })
			}
			if ui.Button(c, labels.EditRoute).Icon(icons.Pencil).Outline().Disabled(noRoute).Clicked() {
				c.After(func() { st.tab = 0 })
			}
			if ui.Button(c, labels.DeleteExample).Icon(icons.Trash2).Outline().Disabled(noRoute).Clicked() {
				c.After(func() { a.deleteMockExample() })
			}
		})
		a.mockRouteTable(c)
		if !noRoute {
			a.mockRouteEditor(c)
		}
	})
}

func (a *App) mockRouteTable(c ui.C) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	ui.Column(c).FillWidth().Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).PadX(Space2).Children(func() {
			ui.Text(c, labels.Method).Width(Space6 * 3).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.Path).Grow(1).MinWidth(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.RequestName).Width(Space6 * 5).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.Source).Width(Space6 * 5).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.ResponseName).Width(Space6 * 4).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.ResponseStatus).Width(Space6 * 3).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.Mode).Width(Space6 * 3).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
		})
		rowKey := 0
		for i, route := range st.draft.Routes {
			examples := route.Examples
			if len(examples) == 0 {
				a.mockRouteRow(c.KeyInt(rowKey), i, 0, route, mockserver.ResponseExample{}, true)
				rowKey++
				continue
			}
			for j, example := range examples {
				a.mockRouteRow(c.KeyInt(rowKey), i, j, route, example, false)
				rowKey++
			}
		}
	})
}

func (a *App) mockRouteRow(c ui.C, routeIndex, exampleIndex int, route mockserver.Route, example mockserver.ResponseExample, empty bool) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	selected := routeIndex == st.selectedRoute && exampleIndex == st.selectedExample
	conflict := mockserver.RouteInConflict(st.draft.Routes, routeIndex)
	source := labels.SourceManual
	if mockserver.IsCollectionRoute(route) {
		source = labels.SourceCollection
	}
	mode := labels.ModeStatic
	if strings.TrimSpace(route.Script) != "" {
		mode = labels.ModeScript
	}
	status := ""
	exampleName := ""
	if !empty {
		status = strconv.Itoa(example.StatusCode)
		exampleName = example.Name
	}
	label := strings.TrimSpace(route.Method + " " + route.Path)
	btn := ui.ButtonBase(c, label).FillWidth().PadX(Space2).PadY(Space1).Gap(Space2).
		Justify(ui.Start).Radius(theme.Metrics.RadiusControl).
		Hover(ui.Look{}.Background(theme.Hover)).
		Pressed(ui.Look{}.Background(theme.Muted)).
		Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
	if selected {
		btn.Background(theme.Secondary)
	}
	btn.Children(func() {
		ui.Text(c, route.Method).Width(Space6 * 3).Shrink(0).Bold().FontSize(theme.Metrics.FontSizeS).
			Color(a.palette.MethodColor(model.Method(route.Method)))
		pathColor := theme.Foreground
		if conflict {
			pathColor = a.palette.Warning
		}
		ui.Text(c, route.Path).Grow(1).MinWidth(0).Ellipsis().Color(pathColor)
		ui.Text(c, route.Name).Width(Space6 * 5).Shrink(0).Ellipsis()
		ui.Text(c, source).Width(Space6 * 5).Shrink(0).Ellipsis().FontSize(theme.Metrics.FontSizeS)
		ui.Text(c, exampleName).Width(Space6 * 4).Shrink(0).Ellipsis()
		ui.Text(c, status).Width(Space6 * 3).Shrink(0).Color(a.palette.StatusColor(theme, example.StatusCode))
		ui.Text(c, mode).Width(Space6 * 3).Shrink(0).FontSize(theme.Metrics.FontSizeS)
	})
	if btn.Clicked() {
		ri, ei := routeIndex, exampleIndex
		c.After(func() {
			st.selectedRoute = ri
			st.selectedExample = ei
			st.editorKey = ""
			st.tab = 0
		})
	}
}

func (a *App) mockRouteEditor(c ui.C) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	if st.selectedRoute < 0 || st.selectedRoute >= len(st.draft.Routes) {
		return
	}
	route := &st.draft.Routes[st.selectedRoute]
	if st.selectedExample < 0 || st.selectedExample >= len(route.Examples) {
		return
	}
	example := &route.Examples[st.selectedExample]
	locked := mockserver.IsCollectionRoute(*route)
	ui.Divider(c)
	ui.Column(c.Key("mock-editor")).FillWidth().Gap(Space2).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			ui.TextField(c, &route.Name, labels.RequestName, labels.RequestName).Grow(1).MinWidth(0)
			ui.TextField(c, &example.Name, labels.ResponseName, labels.ResponseName).Grow(1).MinWidth(0)
		})
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			ui.TextField(c, &route.Method, labels.Method, "GET").Width(Space6 * 4).Disabled(locked)
			ui.TextField(c, &route.Path, labels.Path, "/users/:id").Grow(1).MinWidth(0).Disabled(locked)
			ui.TextField(c, &st.statusText, labels.ResponseStatus, "200").Width(Space6 * 4)
			ui.TextField(c, &st.exampleDelayText, labels.DelayMs, "0").Width(Space6 * 4)
		})
		isDefault := example.Default
		if ui.Checkbox(c, &isDefault, labels.DefaultExample).Changed() {
			ri, ei, on := st.selectedRoute, st.selectedExample, isDefault
			c.After(func() { a.setMockExampleDefault(ri, ei, on) })
		}
		ui.Text(c, labels.HeaderLines).FontSize(theme.Metrics.FontSizeS).Muted()
		ui.TextArea(c, &st.headerText, labels.HeaderLines, "Content-Type: application/json").FillWidth().Height(Space6 * 2)
		ui.Text(c, labels.ResponseBody).FontSize(theme.Metrics.FontSizeS).Muted()
		ui.TextArea(c, &example.Body, labels.ResponseBody, `{"ok":true}`).FillWidth().Height(Space6 * 3)
		ui.Text(c, labels.MatchBody).FontSize(theme.Metrics.FontSizeS).Muted()
		ui.TextField(c, &route.MatchBody, labels.MatchBody, `{"kind":"book"}`).FillWidth()
		ui.Text(c, labels.RouteScript).FontSize(theme.Metrics.FontSizeS).Muted()
		ui.TextArea(c, &route.Script, labels.RouteScript, `pm.response.setBody(JSON.stringify({id: pm.request.pathVariable("id")}));`).FillWidth().Height(Space6 * 3)
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ri := st.selectedRoute
			a.mockExampleChoice(c, &st.routePick, func(id string) {
				src, ok := mockserver.ExampleSource(id)
				if !ok || ri < 0 || ri >= len(st.draft.Routes) {
					return
				}
				st.draft.Routes[ri].Script = src
			})
			if ui.Button(c, labels.ClearScript).Outline().Clicked() {
				idx := st.selectedRoute
				c.After(func() {
					if idx >= 0 && idx < len(st.draft.Routes) {
						st.draft.Routes[idx].Script = ""
					}
				})
			}
			ui.Spacer(c).Grow(1)
			if ui.Button(c, labels.Save).Icon(icons.Save).Clicked() {
				c.After(func() { a.toastMockSave() })
			}
		})
	})
}

func (a *App) mockServerScriptTab(c ui.C) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	ui.Column(c).FillWidth().Pad(Space3).Gap(Space2).Children(func() {
		ui.Wrap(c, labels.ScriptHint).FillWidth().Muted().FontSize(theme.Metrics.FontSizeS)
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			a.mockExampleChoice(c, &st.scriptPick, func(id string) {
				if src, ok := mockserver.ExampleSource(id); ok {
					st.draft.GlobalScript = src
				}
			})
			if ui.Button(c, labels.ClearScript).Outline().Clicked() {
				c.After(func() { st.draft.GlobalScript = "" })
			}
			ui.Spacer(c).Grow(1)
			if ui.Button(c, labels.Save).Icon(icons.Save).Clicked() {
				c.After(func() { a.toastMockSave() })
			}
		})
		ui.TextArea(c, &st.draft.GlobalScript, labels.TabScript, "pm.response.setHeader(\"X-Mock\", \"apix\");").FillWidth().Height(Space6 * 12)
		ui.Wrap(c, labels.ScriptAPI).FillWidth().Muted().FontSize(theme.Metrics.FontSizeS)
	})
}

func (a *App) mockServerLogsTab(c ui.C) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	logs := []mockserver.CallLogEntry(nil)
	if st.mgr != nil {
		logs = st.mgr.Logs(st.selectedID)
	}
	ui.Column(c).FillWidth().Pad(Space3).Gap(Space2).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			if ui.Button(c, labels.ClearLogs).Icon(icons.Trash2).Outline().Clicked() {
				id := st.selectedID
				c.After(func() { st.mgr.ClearLogs(id) })
			}
		})
		if len(logs) == 0 {
			ui.Text(c, labels.NoLogs).Muted()
			return
		}
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			ui.Text(c, labels.LogTime).Width(Space6 * 4).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.Method).Width(Space6 * 3).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.Path).Grow(1).MinWidth(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.ResponseStatus).Width(Space6 * 3).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.LogLatency).Width(Space6 * 3).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.LogRoute).Width(Space6 * 4).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.LogHit).Width(Space6 * 2).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.LogError).Width(Space6 * 6).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
		})
		for i, entry := range logs {
			kc := c.KeyInt(i)
			hit := labels.HitNo
			if entry.Matched {
				hit = labels.HitYes
			}
			ui.Row(kc).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(kc, entry.Timestamp.Local().Format("15:04:05")).Width(Space6 * 4).Shrink(0).FontSize(theme.Metrics.FontSizeS)
				ui.Text(kc, entry.Method).Width(Space6 * 3).Shrink(0).Bold().FontSize(theme.Metrics.FontSizeS).
					Color(a.palette.MethodColor(model.Method(entry.Method)))
				ui.Text(kc, entry.Path).Grow(1).MinWidth(0).Ellipsis()
				ui.Text(kc, strconv.Itoa(entry.StatusCode)).Width(Space6 * 3).Shrink(0).Color(a.palette.StatusColor(theme, entry.StatusCode))
				ui.Text(kc, fmt.Sprintf("%d ms", entry.DurationMs)).Width(Space6 * 3).Shrink(0).Muted()
				ui.Text(kc, entry.RouteName).Width(Space6 * 4).Shrink(0).Ellipsis()
				ui.Text(kc, hit).Width(Space6 * 2).Shrink(0)
				ui.Text(kc, entry.Error).Width(Space6 * 6).Shrink(0).Ellipsis().Muted()
			})
		}
	})
}

func (a *App) mockServerStateTab(c ui.C) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	entries := []mockserver.StateEntry(nil)
	if st.mgr != nil {
		entries = st.mgr.State(st.selectedID)
	}
	ui.Column(c).FillWidth().Pad(Space3).Gap(Space2).Children(func() {
		if ui.Button(c, labels.Refresh).Icon(icons.RefreshCw).Outline().Clicked() {
			c.After(func() { a.reloadMockView() })
		}
		if len(entries) == 0 {
			ui.Text(c, labels.StateEmpty).Muted()
			return
		}
		ui.Row(c).FillWidth().Gap(Space2).Children(func() {
			ui.Text(c, labels.Session).Width(Space6 * 5).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.StateKey).Width(Space6 * 5).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
			ui.Text(c, labels.StateValue).Grow(1).MinWidth(0).Muted().FontSize(theme.Metrics.FontSizeS)
		})
		for i, entry := range entries {
			kc := c.KeyInt(i)
			ui.Row(kc).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(kc, entry.SessionID).Width(Space6 * 5).Shrink(0).Ellipsis()
				ui.Text(kc, entry.Key).Width(Space6 * 5).Shrink(0).Ellipsis()
				ui.Text(kc, entry.Value).Grow(1).MinWidth(0).Ellipsis()
			})
		}
	})
}

func (a *App) mockExampleChoice(c ui.C, pick *string, apply func(string)) {
	labels := a.S.MockServer
	ids := make([]string, 0, len(mockserver.CodeExamples)+1)
	ids = append(ids, "")
	for _, example := range mockserver.CodeExamples {
		ids = append(ids, example.ID)
	}
	if ui.Select(c, pick, ids, func(id string) string {
		if id == "" {
			return labels.Examples
		}
		return a.mockExampleTitle(id)
	}).Label(labels.Examples).MinWidth(Space6 * 8).Changed() {
		id := *pick
		c.After(func() { apply(id) })
	}
}

func (a *App) mockExampleTitle(id string) string {
	labels := a.S.MockServer
	switch id {
	case "body":
		return labels.ExBody
	case "auth":
		return labels.ExAuth
	case "echo":
		return labels.ExEcho
	case "query":
		return labels.ExQuery
	case "state":
		return labels.ExState
	case "delay":
		return labels.ExDelay
	case "path":
		return labels.ExPath
	default:
		return id
	}
}

func (a *App) addMockRoute() {
	st := &a.mockserver
	st.draft.Routes = append(st.draft.Routes, mockserver.Route{
		ID:     storage.NewID(),
		Name:   a.S.MockServer.NewRouteName,
		Method: "GET",
		Path:   "/ping",
		Examples: []mockserver.ResponseExample{{
			ID:         storage.NewID(),
			Name:       a.S.MockServer.NewExampleName,
			StatusCode: 200,
			Headers:    []model.KV{{Key: "Content-Type", Value: "application/json"}},
			Body:       `{"ok":true}`,
			Default:    true,
		}},
	})
	st.selectedRoute = len(st.draft.Routes) - 1
	st.selectedExample = 0
	st.editorKey = ""
	st.tab = 0
}

func (a *App) addMockExample() {
	st := &a.mockserver
	if st.selectedRoute < 0 || st.selectedRoute >= len(st.draft.Routes) {
		return
	}
	route := &st.draft.Routes[st.selectedRoute]
	route.Examples = append(route.Examples, mockserver.ResponseExample{
		ID:         storage.NewID(),
		Name:       a.S.MockServer.NewExampleName,
		StatusCode: 200,
		Headers:    []model.KV{{Key: "Content-Type", Value: "application/json"}},
		Body:       `{"ok":true}`,
	})
	st.selectedExample = len(route.Examples) - 1
	st.editorKey = ""
}

func (a *App) deleteMockExample() {
	st := &a.mockserver
	if st.selectedRoute < 0 || st.selectedRoute >= len(st.draft.Routes) {
		return
	}
	route := &st.draft.Routes[st.selectedRoute]
	if st.selectedExample < 0 || st.selectedExample >= len(route.Examples) {
		if !mockserver.IsCollectionRoute(*route) {
			st.draft.Routes = slices.Delete(st.draft.Routes, st.selectedRoute, st.selectedRoute+1)
			st.selectedRoute = 0
			st.selectedExample = 0
			st.editorKey = ""
		}
		return
	}
	if len(route.Examples) <= 1 && !mockserver.IsCollectionRoute(*route) {
		st.draft.Routes = slices.Delete(st.draft.Routes, st.selectedRoute, st.selectedRoute+1)
		st.selectedRoute = 0
		st.selectedExample = 0
		st.editorKey = ""
		return
	}
	route.Examples = slices.Delete(route.Examples, st.selectedExample, st.selectedExample+1)
	if len(route.Examples) == 0 {
		route.Examples = []mockserver.ResponseExample{{
			ID: storage.NewID(), Name: a.S.MockServer.NewExampleName, StatusCode: 200, Default: true, Body: `{"ok":true}`,
		}}
	}
	hasDefault := false
	for _, example := range route.Examples {
		if example.Default {
			hasDefault = true
			break
		}
	}
	if !hasDefault {
		route.Examples[0].Default = true
	}
	if st.selectedExample >= len(route.Examples) {
		st.selectedExample = len(route.Examples) - 1
	}
	st.editorKey = ""
}

func (a *App) setMockExampleDefault(routeIndex, exampleIndex int, on bool) {
	st := &a.mockserver
	if routeIndex < 0 || routeIndex >= len(st.draft.Routes) {
		return
	}
	route := &st.draft.Routes[routeIndex]
	if exampleIndex < 0 || exampleIndex >= len(route.Examples) {
		return
	}
	if !on {
		route.Examples[exampleIndex].Default = false
		return
	}
	for i := range route.Examples {
		route.Examples[i].Default = i == exampleIndex
	}
}

func (a *App) trackMockEditor() {
	st := &a.mockserver
	if st.selectedRoute >= len(st.draft.Routes) {
		st.selectedRoute = 0
	}
	if st.selectedRoute >= 0 && st.selectedRoute < len(st.draft.Routes) {
		if st.selectedExample >= len(st.draft.Routes[st.selectedRoute].Examples) {
			st.selectedExample = 0
		}
	}
	key := st.selectedID + ":" + strconv.Itoa(st.selectedRoute) + ":" + strconv.Itoa(st.selectedExample)
	if st.editorKey == "" || st.editorKey != key {
		st.editorKey = key
		a.syncMockEditor()
		return
	}
	a.flushMockExample()
}

func (a *App) syncMockEditor() {
	st := &a.mockserver
	example := a.currentMockExample()
	if example == nil {
		st.statusText = "200"
		st.exampleDelayText = "0"
		st.headerText = ""
		return
	}
	if example.StatusCode <= 0 {
		example.StatusCode = 200
	}
	st.statusText = strconv.Itoa(example.StatusCode)
	st.exampleDelayText = strconv.Itoa(example.DelayMs)
	st.headerText = formatMockHeaderLines(example.Headers)
}

func (a *App) flushMockExample() {
	st := &a.mockserver
	example := a.currentMockExample()
	if example == nil {
		return
	}
	if code, err := strconv.Atoi(strings.TrimSpace(st.statusText)); err == nil && code >= 100 && code <= 599 {
		example.StatusCode = code
	}
	if text := strings.TrimSpace(st.exampleDelayText); text == "" {
		example.DelayMs = 0
	} else if ms, err := strconv.Atoi(text); err == nil && ms >= 0 && ms <= mockserver.MaxDelayMs {
		example.DelayMs = ms
	}
	example.Headers = parseMockHeaderLines(st.headerText)
}

func (a *App) currentMockExample() *mockserver.ResponseExample {
	st := &a.mockserver
	if st.selectedRoute < 0 || st.selectedRoute >= len(st.draft.Routes) {
		return nil
	}
	route := &st.draft.Routes[st.selectedRoute]
	if st.selectedExample < 0 || st.selectedExample >= len(route.Examples) {
		return nil
	}
	return &route.Examples[st.selectedExample]
}

func (a *App) applyMockNumbers() error {
	st := &a.mockserver
	port, err := strconv.Atoi(strings.TrimSpace(st.portText))
	if err != nil || port < 0 || port > 65535 {
		return errMockPort
	}
	st.draft.Port = port
	if text := strings.TrimSpace(st.delayText); text == "" {
		st.draft.DefaultDelayMs = 0
	} else if delay, err := strconv.Atoi(text); err == nil && delay >= 0 && delay <= mockserver.MaxDelayMs {
		st.draft.DefaultDelayMs = delay
	}
	a.flushMockExample()
	return nil
}

func (a *App) saveCurrentMockServer() error {
	st := &a.mockserver
	if err := a.applyMockNumbers(); err != nil {
		return err
	}
	if st.store != nil {
		saved, err := st.store.Save(st.draft)
		if err != nil {
			return err
		}
		st.draft = saved
		st.servers = st.store.List()
		return nil
	}
	for i := range st.servers {
		if st.servers[i].ID == st.draft.ID {
			st.servers[i] = st.draft.Clone()
			break
		}
	}
	return nil
}

func (a *App) toastMockSave() {
	if err := a.saveCurrentMockServer(); err != nil {
		msg := err.Error()
		if errors.Is(err, errMockPort) {
			msg = a.S.MockServer.BadPort
		}
		a.Toast(a.S.Common.Error, msg, ui.ToastError)
		return
	}
	a.Toast(a.S.MockServer.Saved, a.mockserver.draft.Name, ui.ToastSuccess)
}

func parseMockHeaderLines(text string) []model.KV {
	var out []model.KV
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out = append(out, model.KV{Key: key, Value: strings.TrimSpace(value)})
	}
	return out
}

func formatMockHeaderLines(headers []model.KV) string {
	var b strings.Builder
	for _, header := range headers {
		if header.Disabled || strings.TrimSpace(header.Key) == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(header.Key)
		b.WriteString(": ")
		b.WriteString(header.Value)
	}
	return b.String()
}
