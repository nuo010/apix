package gui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/mockserver"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type mockserverState struct {
	loaded     bool
	dir        string
	store      *mockserver.Store
	mgr        *mockserver.Manager
	servers    []mockserver.ServerConfig
	selectedID string

	// Editable draft for the selected server.
	draft          mockserver.ServerConfig
	portText       string
	delayText      string
	selectedRoute  int
	routeStatusTxt string
	logs           []mockserver.CallLogEntry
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
	if len(st.servers) > 0 {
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
	st.syncRouteStatusText()
	if st.mgr != nil {
		st.logs = st.mgr.Logs(cfg.ID)
	}
}

func (st *mockserverState) syncRouteStatusText() {
	if st.selectedRoute >= 0 && st.selectedRoute < len(st.draft.Routes) {
		r := &st.draft.Routes[st.selectedRoute]
		if len(r.Examples) == 0 {
			r.Examples = []mockserver.ResponseExample{{
				ID: storage.NewID(), Name: "Default", StatusCode: 200, Body: `{"ok":true}`, Default: true,
			}}
		}
		st.routeStatusTxt = strconv.Itoa(r.Examples[0].StatusCode)
	} else {
		st.routeStatusTxt = "200"
	}
}

func (a *App) declareMockServer(c ui.C) {
	// Mock server lifecycle runs on explicit Start/Stop clicks; no idle polling.
	_ = c
}

func (a *App) mockServerPage(c ui.C) {
	a.ensureMockServerLoaded()
	c = c.Key("mockserver-page")
	ui.Row(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
		a.mockServerSidebar(c)
		ui.Divider(c).Vertical()
		a.mockServerDetail(c)
	})
}

func (a *App) mockServerSidebar(c ui.C) {
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	ui.Column(c).Width(Space6 * 12).Shrink(0).FillHeight().Background(a.palette.Sidebar).Children(func() {
		ui.Row(c).FillWidth().Pad(Space3).Gap(Space2).Items(ui.Center).Children(func() {
			ui.Text(c, labels.Title).FontSize(theme.Metrics.FontSizeL).Bold().Grow(1).Ellipsis()
			if ui.Button(c, labels.NewServer).Icon(icons.Plus).Clicked() {
				c.After(func() {
					cfg := mockserver.DefaultServerConfig(fmt.Sprintf("Mock %d", len(st.servers)+1))
					if st.store != nil {
						if saved, err := st.store.Save(cfg); err == nil {
							st.servers = st.store.List()
							a.selectMockServer(saved)
							return
						}
					}
					st.servers = append(st.servers, cfg)
					a.selectMockServer(cfg)
				})
			}
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Children(func() {
				if len(st.servers) == 0 {
					ui.Wrap(c, labels.NoServers).FillWidth().Pad(Space3).Muted()
					return
				}
				for i, srv := range st.servers {
					kc := c.KeyInt(i)
					selected := srv.ID == st.selectedID
					_, running := st.mgr.Running(srv.ID)
					btn := ui.ButtonBase(kc, srv.Name).FillWidth().Pad(Space2).Gap(Space2).
						Justify(ui.Start).Radius(theme.Metrics.RadiusControl).
						Hover(ui.Look{}.Background(theme.Hover)).
						Pressed(ui.Look{}.Background(theme.Muted)).
						Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
					if selected {
						btn.Background(theme.Accent)
					}
					btn.Children(func() {
						dotColor := theme.MutedForeground
						if running {
							dotColor = theme.Success
						}
						statusDot(kc, dotColor)
						ui.Column(kc).Grow(1).MinWidth(0).Children(func() {
							ui.Text(kc, srv.Name).Bold().Ellipsis()
							ui.Text(kc, fmt.Sprintf("%s:%d", srv.Host, srv.Port)).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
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
	st, theme, labels := &a.mockserver, c.Theme(), a.S.MockServer
	ui.Scroll(c).Grow(1).MinWidth(0).FillHeight().Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Pad(Space4).Gap(Space4).Children(func() {
			if st.selectedID == "" {
				ui.Wrap(c, labels.NoServers).FillWidth().Muted()
				return
			}
			addr, running := st.mgr.Running(st.selectedID)

			// Header actions bar
			ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(c, st.draft.Name).FontSize(theme.Metrics.FontSizeL).Bold().Grow(1).MinWidth(0).Ellipsis()
				if running {
					ui.Text(c, labels.Running+": http://"+addr).Color(theme.Success).FontSize(theme.Metrics.FontSizeS).Ellipsis()
					if ui.Button(c, labels.Stop).Icon(icons.X).Outline().Clicked() {
						id := st.selectedID
						c.After(func() {
							_ = st.mgr.Stop(id)
							st.logs = st.mgr.Logs(id)
						})
					}
				} else {
					ui.Text(c, labels.Stopped).Muted().FontSize(theme.Metrics.FontSizeS)
					if ui.Button(c, labels.Start).Icon(icons.Play).Clicked() {
						c.After(func() {
							a.saveCurrentMockServer()
							bound, err := st.mgr.Start(st.draft, a.Svc.Collections.List())
							if err != nil {
								a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
							} else {
								a.Toast(labels.Running, "http://"+bound, ui.ToastSuccess)
							}
						})
					}
				}
				if ui.Button(c, labels.Save).Icon(icons.Save).Outline().Clicked() {
					c.After(func() {
						if err := a.saveCurrentMockServer(); err != nil {
							a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
						} else {
							a.Toast(labels.Saved, st.draft.Name, ui.ToastSuccess)
						}
					})
				}
				if ui.Button(c, labels.CopyCLI).Icon(icons.Copy).Outline().Clicked() {
					cmd := mockserver.HeadlessCommand(st.draft, st.dir)
					c.After(func() {
						_ = app.SetClipboardText(cmd)
						a.Toast(labels.Copied, cmd, ui.ToastSuccess)
					})
				}
				if ui.Button(c, labels.Delete).Icon(icons.Trash2).Outline().Clicked() {
					id := st.selectedID
					c.After(func() {
						_ = st.mgr.Stop(id)
						if st.store != nil {
							_ = st.store.Delete(id)
							st.servers = st.store.List()
						} else {
							st.servers = slices.DeleteFunc(st.servers, func(s mockserver.ServerConfig) bool { return s.ID == id })
						}
						if len(st.servers) > 0 {
							a.selectMockServer(st.servers[0])
						} else {
							st.selectedID = ""
						}
					})
				}
			})

			// Server Settings Card
			studioCard(c, labels.Title, icons.Radio, func() {
				ui.Row(c).FillWidth().Gap(Space3).Children(func() {
					ui.TextField(c, &st.draft.Name, labels.ServerName, labels.ServerName).Grow(1).MinWidth(0)
					ui.TextField(c, &st.draft.Host, labels.Host, "127.0.0.1").Width(Space6 * 7)
					ui.TextField(c, &st.portText, labels.Port, "8088").Width(Space6 * 4)
					ui.TextField(c, &st.delayText, labels.DefaultDelayMs, "0").Width(Space6 * 5)
				})
				ui.Row(c).FillWidth().Gap(Space3).Items(ui.Center).Children(func() {
					ui.TextField(c, &st.draft.APIKey, labels.APIKey, labels.APIKeyHint).Grow(1).MinWidth(0)
					ui.Switch(c, &st.draft.CORSEnabled, labels.CORS)
				})
				ui.TextArea(c, &st.draft.GlobalScript, labels.GlobalScript, `// pm.response.setHeader("X-Mock", "apix");`).FillWidth().Height(Space6 * 3)
			})

			// Linked Collections Card
			cols := a.Svc.Collections.List()
			if len(cols) > 0 {
				studioCard(c, labels.LinkedCols, icons.Folder, func() {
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
								})
							}
						}
					})
				})
			}

			// Routes & Code Mock Card
			studioCard(c, labels.Routes, icons.Link, func() {
				ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
					ui.Flow(c).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
						for i, r := range st.draft.Routes {
							kc := c.KeyInt(i)
							label := fmt.Sprintf("%s %s", r.Method, r.Path)
							btn := ui.Button(kc, label).Outline()
							if i == st.selectedRoute {
								btn = ui.Button(kc, label)
							}
							if btn.Clicked() {
								idx := i
								c.After(func() {
									st.selectedRoute = idx
									st.syncRouteStatusText()
								})
							}
						}
					})
					if ui.Button(c, labels.AddRoute).Icon(icons.Plus).Outline().Clicked() {
						c.After(func() {
							st.draft.Routes = append(st.draft.Routes, mockserver.Route{
								ID:     storage.NewID(),
								Name:   "New Route",
								Method: "GET",
								Path:   "/api/example/:id",
								Examples: []mockserver.ResponseExample{{
									ID: storage.NewID(), Name: "OK", StatusCode: 200,
									Headers: []model.KV{{Key: "Content-Type", Value: "application/json"}},
									Body:    `{"ok":true}`, Default: true,
								}},
							})
							st.selectedRoute = len(st.draft.Routes) - 1
							st.syncRouteStatusText()
						})
					}
				})
				if st.selectedRoute >= 0 && st.selectedRoute < len(st.draft.Routes) {
					r := &st.draft.Routes[st.selectedRoute]
					if len(r.Examples) == 0 {
						r.Examples = []mockserver.ResponseExample{{ID: storage.NewID(), Name: "Default", StatusCode: 200, Default: true}}
					}
					ui.Divider(c)
					ui.Row(c).FillWidth().Gap(Space2).Children(func() {
						ui.TextField(c, &r.Method, labels.Method, "GET").Width(Space6 * 4)
						ui.TextField(c, &r.Path, labels.Path, "/api/users/:id").Grow(1).MinWidth(0)
						ui.TextField(c, &r.Name, labels.RouteName, labels.RouteName).Width(Space6 * 7)
						ui.TextField(c, &st.routeStatusTxt, labels.ResponseStatus, "200").Width(Space6 * 4)
					})
					ui.TextField(c, &r.MatchBody, labels.MatchBody, `{"kind":"book"}`).FillWidth()
					ui.TextArea(c, &r.Examples[0].Body, labels.ResponseBody, `{"ok":true}`).FillWidth().Height(Space6 * 4)
					ui.TextArea(c, &r.Script, labels.RouteScript, `// pm.response.setBody({ id: pm.request.pathVariable("id") });`).FillWidth().Height(Space6 * 4)
				}
			})

			// Call Logs Card
			studioCard(c, labels.CallLogs, icons.Activity, func() {
				ui.Row(c).FillWidth().Gap(Space2).Children(func() {
					if ui.Button(c, labels.RefreshLogs).Icon(icons.RefreshCw).Outline().Clicked() {
						id := st.selectedID
						c.After(func() { st.logs = st.mgr.Logs(id) })
					}
					if ui.Button(c, labels.ClearLogs).Icon(icons.Trash2).Outline().Clicked() {
						id := st.selectedID
						c.After(func() {
							st.mgr.ClearLogs(id)
							st.logs = nil
						})
					}
				})
				if len(st.logs) == 0 {
					ui.Text(c, labels.NoLogs).Muted()
				} else {
					for i, entry := range st.logs {
						if i >= 20 {
							break
						}
						kc := c.KeyInt(i)
						ui.Row(kc).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
							ui.Text(kc, entry.Method).Bold().Width(Space6 * 3).Shrink(0)
							ui.Text(kc, entry.Path).Grow(1).MinWidth(0).Ellipsis()
							ui.Text(kc, strconv.Itoa(entry.StatusCode)).Color(a.palette.StatusColor(theme, entry.StatusCode)).Width(Space6 * 2).Shrink(0)
							ui.Text(kc, fmt.Sprintf("%dms", entry.DurationMs)).Muted().Width(Space6 * 3).Shrink(0)
						})
					}
				}
			})
		})
	})
}

func (a *App) saveCurrentMockServer() error {
	st := &a.mockserver
	if p, err := strconv.Atoi(strings.TrimSpace(st.portText)); err == nil && p >= 0 && p <= 65535 {
		st.draft.Port = p
	}
	if d, err := strconv.Atoi(strings.TrimSpace(st.delayText)); err == nil && d >= 0 {
		st.draft.DefaultDelayMs = d
	}
	if st.selectedRoute >= 0 && st.selectedRoute < len(st.draft.Routes) {
		r := &st.draft.Routes[st.selectedRoute]
		if len(r.Examples) > 0 {
			if code, err := strconv.Atoi(strings.TrimSpace(st.routeStatusTxt)); err == nil && code >= 100 && code <= 599 {
				r.Examples[0].StatusCode = code
			}
		}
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
