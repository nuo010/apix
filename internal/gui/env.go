package gui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
	"github.com/apix/apix/internal/vars"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// envState owns the titlebar picker, sidebar menus and independent editor drafts.
type envState struct {
	picker     bool
	filter     string
	activeID   string
	drafts     []*envDraft
	selected   string
	rename     bool
	focusName  bool
	deleteOpen bool
	deleteID   string
	err        string
}

type envDraft struct {
	id, name  string
	variables []model.KV
	saved     model.Environment
	table     kvTableState
	menu      bool
}

// Vars returns send variables in order of increasing precedence. Disabled
// environment variables never shadow collection variables.
func (a *App) Vars() []model.KV {
	return a.VarsFor(a.Active())
}

// VarsFor uses the passed tab's collection, including when another tab is active.
// Pre-request script variables are appended by prepareSend at send start.
func (a *App) VarsFor(t *Tab) []model.KV {
	col, _ := a.Svc.Collections.Get(t.CollectionID)
	out := a.globalVariables()
	out = append(out, col.Variables...)
	if env, ok := a.activeEnvironment(col); ok {
		for _, kv := range env.Variables {
			if !kv.Disabled {
				out = append(out, kv)
			}
		}
	}
	return out
}

func (a *App) environmentCollection() model.Collection {
	if a.Main == PageWorkbench && a.Section != SectionEnvironments {
		col, _ := a.Svc.Collections.Get(a.Active().CollectionID)
		return col
	}
	return model.Collection{}
}

func (a *App) environmentFor(col model.Collection, id string) (model.Environment, bool) {
	if !col.EnvironmentScope.Shows(id) {
		return model.Environment{}, false
	}
	if env, ok := col.EnvironmentScope.FindLocal(id); ok {
		return env, true
	}
	return a.Svc.Environments.Get(id)
}

func (a *App) activeEnvironment(col model.Collection) (model.Environment, bool) {
	if col.EnvironmentScope != nil {
		return a.environmentFor(col, col.EnvironmentScope.ActiveID)
	}
	return a.environmentFor(col, a.Svc.Settings.Get().ActiveEnvID)
}

func (a *App) availableEnvironments(col model.Collection) []model.Environment {
	envs := a.Svc.Environments.List()
	if scope := col.EnvironmentScope; scope != nil {
		envs = slices.DeleteFunc(slices.Clone(envs), func(env model.Environment) bool {
			_, local := scope.FindLocal(env.ID)
			return local
		})
		envs = append(envs, scope.Local...)
	}
	return envs
}

func (a *App) visibleEnvironments(col model.Collection) []model.Environment {
	return slices.DeleteFunc(a.availableEnvironments(col), func(env model.Environment) bool {
		return !col.EnvironmentScope.Shows(env.ID)
	})
}

// UnresolvedVars lists distinct missing names in URL then enabled-header order.
func (a *App) UnresolvedVars() []string {
	req, vs := &a.Active().Request, a.Vars()
	out := vars.Unresolved(req.URL, vs)
	for _, h := range req.Headers {
		if h.Disabled {
			continue
		}
		for _, name := range vars.Unresolved(h.Value, vs) {
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	if cfg, _, err := a.effectiveAuth(a.Active()); err == nil && !isWebSocket(*req) && req.Method != model.MethodGRPC {
		var fields [2]string
		switch cfg.Type {
		case model.AuthBearer:
			fields[0] = cfg.Token
		case model.AuthBasic, model.AuthDigest:
			fields = [2]string{cfg.Username, cfg.Password}
		case model.AuthAPIKey:
			fields = [2]string{cfg.Key, cfg.Value}
		}
		for _, field := range fields {
			for _, name := range vars.Unresolved(field, vs) {
				if !slices.Contains(out, name) {
					out = append(out, name)
				}
			}
		}
	}
	return out
}

func (a *App) envSelector(c ui.C) {
	s, theme := &a.env, c.Theme()
	col := a.environmentCollection()
	active, hasActive := a.activeEnvironment(col)
	s.activeID = active.ID
	name := a.S.Env.NoEnvironment
	if hasActive {
		name = active.Name
	}
	fill, border := a.palette.Sidebar.Mix(theme.Foreground, 0.02), a.palette.Sidebar.Mix(theme.Border, 0.65)
	arrow, arrowColor := icons.ChevronDown, theme.MutedForeground
	if s.picker {
		fill, border = a.palette.Sidebar.Mix(theme.Primary, 0.08), theme.Primary.WithAlpha(0.45)
		arrow, arrowColor = icons.ChevronUp, theme.Primary
	}
	trigger := ui.ButtonBase(c, a.S.Env.SelectEnvironment).Height(TitlebarHeight-3*Space1).
		MinWidth(Space6*4).MaxWidth(Space6*7).Shrink(0).
		PadX(Space2).Gap(Space2).Justify(ui.Start).Radius(theme.Metrics.RadiusControl).
		Border(1, border).Background(fill).
		Hover(ui.Look{}.Background(fill.Mix(theme.Primary, 0.04))).
		Pressed(ui.Look{}.Background(fill.Mix(theme.Primary, 0.08))).
		Focus(ui.Look{}.Ring(Space1/4, theme.Ring)).Transition().Children(func() {
		if hasActive {
			statusDot(c, theme.Success)
		} else {
			ui.Icon(c, icons.Globe).Size(compactIconSize, compactIconSize).Color(theme.MutedForeground).Shrink(0)
		}
		ui.Text(c, name).FontSize(themes.FontAux).Grow(1).MinWidth(0).Ellipsis()
		ui.Icon(c, arrow).Size(compactIconSize, compactIconSize).Color(arrowColor).Shrink(0)
	})
	if !s.picker {
		trigger.Tooltip(name)
	}
	trigger.DrawOver(func(d *ui.DrawContext) {
		bar := &a.titlebar.bar
		if bar.Open.IsZero() {
			return
		}
		d.Canvas.PushLayer(bar.Layer)
		d.Canvas.PushFocusScope(bar.Scope)
		d.Canvas.HitWithOptions(d.Node.ID, d.Rect, d.Label, gfx.HitOptions{Role: gfx.RoleButton})
		d.Canvas.PopFocusScope()
		d.Canvas.PopLayer()
	})
	if trigger.Clicked() {
		s.picker = !s.picker
		a.titlebar.bar.Open = gfx.ID{}
	}
	ui.Menu(c, trigger, &s.picker, func(menu *ui.MenuItems) {
		menu.WidthRange(Space6*6, Space6*10)
		menu.RowHeight(TabBarHeight)
		for _, env := range a.visibleEnvironments(col) {
			name := env.Name
			if menu.Item(name).Chosen(env.ID == s.activeID).Clicked() {
				c.After(func() { a.selectEnvironment(col.ID, env.ID) })
			}
		}

	})
	missing := a.UnresolvedVars()
	if len(missing) > 0 {
		label := fmt.Sprintf(a.S.Env.Unresolved, len(missing))
		ui.Row(c).Size(Space2, Space2).Radius(Space1).Background(a.palette.Warning).
			Hit(ui.ID(c), label).Tooltip(a.S.Env.UnresolvedTip + strings.Join(missing, ", "))
	}
}

func (a *App) setActiveEnvironment(id string) {
	a.selectEnvironment(a.environmentCollection().ID, id)
}

func (a *App) selectEnvironment(collectionID, id string) {
	if collectionID != "" {
		col, ok := a.Svc.Collections.Get(collectionID)
		if !ok {
			return
		}
		if id != "" {
			if _, ok := a.environmentFor(col, id); !ok {
				return
			}
		}
		col.EnvironmentScope = col.EnvironmentScope.Clone()
		if col.EnvironmentScope == nil {
			col.EnvironmentScope = &model.CollectionEnvironmentScope{}
		}
		col.EnvironmentScope.ActiveID = id
		if err := a.Svc.Collections.Save(col); err != nil {
			a.Toast(a.S.Env.Error, "", ui.ToastError)
		}
		return
	}
	settings := a.Svc.Settings.Get()
	settings.ActiveEnvID = id
	if err := a.Svc.Settings.Save(settings); err != nil {
		a.Toast(a.S.Env.Error, err.Error(), ui.ToastError)
	}
}

func newEnvDraft(env model.Environment) *envDraft {
	env.Variables = slices.Clone(env.Variables)
	return &envDraft{id: env.ID, name: env.Name, variables: slices.Clone(env.Variables), saved: env}
}

func (d *envDraft) dirty() bool {
	return d.name != d.saved.Name || !slices.Equal(d.variables, d.saved.Variables)
}

func (d *envDraft) environment() model.Environment {
	env := d.saved
	env.Version, env.ID, env.Name = model.SchemaVersion, d.id, strings.TrimSpace(d.name)
	env.Variables = slices.Clone(d.variables)
	return env
}

func (s *envState) current() *envDraft {
	for _, d := range s.drafts {
		if d.id == s.selected {
			return d
		}
	}
	return nil
}

// syncEnvironments keeps unsaved drafts when the user changes section or row.
func (a *App) syncEnvironments() {
	s := &a.env
	envs := a.Svc.Environments.List()
	s.drafts = slices.DeleteFunc(s.drafts, func(d *envDraft) bool {
		return !slices.ContainsFunc(envs, func(e model.Environment) bool { return e.ID == d.id })
	})
	for _, env := range envs {
		if !slices.ContainsFunc(s.drafts, func(d *envDraft) bool { return d.id == env.ID }) {
			s.drafts = append(s.drafts, newEnvDraft(env))
		}
	}
	if s.selected != globalsSidebarID && s.current() == nil {
		s.selected = a.Svc.Settings.Get().ActiveEnvID
		if s.current() == nil && len(envs) > 0 {
			s.selected = envs[0].ID
		}
	}
}

func (a *App) openEnvironments() {
	a.SelectSection(SectionEnvironments)
	a.syncEnvironments()
}

func (a *App) uniqueEnvironmentName(name string) string {
	envs := a.Svc.Environments.List()
	base := strings.TrimSpace(name)
	name = base
	for i := 1; slices.ContainsFunc(envs, func(env model.Environment) bool { return strings.EqualFold(strings.TrimSpace(env.Name), name) }); i++ {
		name = fmt.Sprintf("%s -%d", base, i)
	}
	return name
}

func (a *App) defaultEnvironment(env model.Environment) bool {
	if id := a.Svc.Settings.Get().DefaultEnvID; id != "" {
		return env.ID == id
	}
	return strings.EqualFold(env.Name, "Default environment") || env.Name == "默认环境"
}

func (a *App) createEnvironment() {
	a.commitVariableEditor()
	env, err := a.Svc.Environments.Create(a.uniqueEnvironmentName(a.S.Env.NewEnvironment))
	if err != nil {
		a.envError(err)
		return
	}
	a.env.drafts = append(a.env.drafts, newEnvDraft(env))
	a.env.selected, a.env.rename, a.env.focusName, a.env.err = env.ID, true, true, ""
}

func (a *App) envError(err error) {
	a.env.err = a.S.Env.Error + ": " + err.Error()
	a.Toast(a.S.Env.Error, err.Error(), ui.ToastError)
}

func (a *App) envSidebar(c ui.C) {
	a.syncEnvironments()
	s, theme := &a.env, c.Theme()
	ui.Column(c).Fill().Pad(Space3).Gap(Space3).Children(func() {
		a.studioSidebarHeader(c, icons.Layers, a.S.Env.Title, func() {
			add := ui.Button(c, a.S.Env.New).Icon(icons.Plus).IconOnly().Tooltip(a.S.Env.New)
			if add.Clicked() {
				c.After(a.createEnvironment)
			}
		})
		sidebarFilter(c, &s.filter, a.S.Env.Filter, a.S.Env.ClearSearch)
		a.envGlobalsSidebarRow(c)
		activeID := a.Svc.Settings.Get().ActiveEnvID
		query := strings.ToLower(strings.TrimSpace(s.filter))
		ui.Scroll(c).FillWidth().Grow(1).Gap(Space1).Children(func() {
			found := false
			for _, env := range a.Svc.Environments.List() {
				if query != "" && !strings.Contains(strings.ToLower(env.Name), query) {
					continue
				}
				var draft *envDraft
				for _, d := range s.drafts {
					if d.id == env.ID {
						draft = d
						break
					}
				}
				if draft == nil {
					continue
				}
				found = true
				ui.Row(c.Key(env.ID)).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
					row := ui.ButtonBase(c, env.Name).Grow(1).Height(theme.Metrics.ControlHeight).
						PadX(Space2).Gap(Space2).Justify(ui.Start).Radius(theme.Metrics.RadiusControl).
						Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).Focus(ui.Look{}.Ring(Space1/2, theme.Ring)).Transition()
					row.Tooltip(env.Name)
					if s.selected == env.ID {
						row.Background(a.palette.RailActive)
					}
					row.Children(func() {
						color := theme.MutedForeground
						if activeID == env.ID {
							color = theme.Success
						}
						statusDot(c, color)
						ui.Text(c, env.Name).Grow(1).Ellipsis()
						if activeID == env.ID {
							ui.Icon(c, icons.Check).Size(Space4, Space4).Color(theme.Primary)
						}
					})
					if row.Clicked() && s.selected != env.ID {
						c.After(func() {
							a.commitVariableEditor()
							s.selected, s.rename, s.err = env.ID, false, ""
						})
					}
					more := ui.Button(c, a.S.Env.Actions).Icon(icons.Ellipsis).IconOnly().Ghost().Tooltip(a.S.Env.Actions)
					if more.Clicked() {
						draft.menu = !draft.menu
					}
					actions := func(menu *ui.MenuItems) { a.envActions(c, menu, draft) }
					ui.Menu(c, more, &draft.menu, actions)
					ui.ContextMenu(c, row, actions)
				})
			}
			if query != "" && !found {
				ui.Text(c, a.S.Env.NoMatches).Muted()
			}
		})
	})
}

func (a *App) envActions(c ui.C, menu *ui.MenuItems, d *envDraft) {
	s := &a.env
	if menu.Item(a.S.Env.SetActive).Icon(icons.Check).Disabled(a.Svc.Settings.Get().ActiveEnvID == d.id).Clicked() {
		c.After(func() { a.selectEnvironment("", d.id) })
	}
	menu.Separator()
	if menu.Item(a.S.Env.Rename).Disabled(a.defaultEnvironment(d.saved)).Clicked() {
		s.selected, s.rename, s.focusName, s.err = d.id, true, true, ""
	}
	if menu.Item(a.S.Env.Duplicate).Clicked() {
		c.After(func() {
			env := d.environment()
			env.ID, env.Name = storage.NewID(), a.uniqueEnvironmentName(fmt.Sprintf(a.S.Env.CopyName, env.Name, 1))
			if err := a.Svc.Environments.Save(env); err != nil {
				a.envError(err)
				return
			}
			s.drafts = append(s.drafts, newEnvDraft(env))
			s.selected, s.rename, s.focusName, s.err = env.ID, true, true, ""
		})
	}
	menu.Separator()
	if menu.Item(a.S.Env.Delete).Destructive().Clicked() {
		s.deleteID, s.deleteOpen, s.err = d.id, true, ""
	}
}

// envDialog hosts confirmations for the environment sidebar and editor.
func (a *App) envDialog(c ui.C) {
	s := &a.env
	if !s.deleteOpen {
		return
	}
	env, ok := a.Svc.Environments.Get(s.deleteID)
	if !ok {
		s.deleteOpen = false
		return
	}
	ui.Modal(c, &s.deleteOpen, a.S.Env.Delete, func() {
		ui.Wrap(c, fmt.Sprintf(a.S.Env.DeleteConfirm, env.Name))
		if s.err != "" {
			ui.Wrap(c, s.err).Color(c.Theme().Danger)
		}
	}, func() {
		if ui.Button(c, a.S.Env.Cancel).Outline().Clicked() {
			s.deleteOpen = false
		}
		if ui.Button(c, a.S.Env.Delete).Destructive().Clicked() {
			c.After(func() {
				settings := a.Svc.Settings.Get()
				if settings.ActiveEnvID == env.ID {
					next := settings
					next.ActiveEnvID = ""
					if err := a.Svc.Settings.Save(next); err != nil {
						a.envError(err)
						return
					}
				}
				if err := a.Svc.Environments.Delete(env.ID); err != nil {
					if a.Svc.Settings.Get() != settings {
						if restoreErr := a.Svc.Settings.Save(settings); restoreErr != nil {
							a.envError(restoreErr)
						}
					}
					a.envError(err)
					return
				}
				s.deleteOpen, s.err = false, ""
				a.syncEnvironments()
			})
		}
	})
}

func (a *App) envReady() bool { return true }

func (a *App) envMain(c ui.C) {
	a.syncEnvironments()
	if a.env.selected == globalsSidebarID {
		a.envGlobalsMain(c)
		return
	}
	s, theme := &a.env, c.Theme()
	ui.Column(c).Fill().Pad(Space4).Gap(Space3).Children(func() {
		d := s.current()
		if d == nil {
			ui.Column(c).Fill().Center().Gap(Space4).Children(func() {
				ui.Icon(c, icons.Globe).Size(Space6*2, Space6*2).Color(theme.MutedForeground)
				ui.Text(c, a.S.Env.Title).Bold().FontSize(theme.Metrics.FontSizeL)
				ui.Wrap(c, a.S.Env.Empty).Muted()
				if ui.Button(c, a.S.Env.New).Icon(icons.Plus).Clicked() {
					c.After(a.createEnvironment)
				}
			})
			if s.err != "" {
				ui.Wrap(c, s.err).Color(theme.Danger)
			}
			return
		}
		ui.Column(c.Key(d.id)).Grow(1).MinWidth(0).FillHeight().Gap(Space3).Children(func() {
			// Synchronize fields before dirty indicators and shortcut save see the draft.
			d.table.syncRows(&d.variables)
			d.table.searchable, d.table.zebra = true, true
			d.table.searchHint, d.table.clearTip = a.S.Env.SearchVars, a.S.Env.ClearSearch
			d.table.noMatches, d.table.caseTip, d.table.wordTip = a.S.Env.NoVarMatches, a.S.Env.CaseSensitive, a.S.Env.WholeWord
			ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
				if !s.rename || a.defaultEnvironment(d.saved) {
					ui.Text(c, d.name).Grow(1).Weight(themes.WeightSemibold).FontSize(theme.Metrics.FontSizeM).Ellipsis()
					return
				}
				name := ui.TextField(c, &d.name, a.S.Env.Name, a.S.Env.NewEnvironment).Grow(1)
				if s.focusName {
					s.focusName = false
					name.AutoFocus()
				}
				if name.Changed() {
					a.saveEnvironments()
				}
				if name.Submitted() && a.saveEnvironments() {
					s.rename = false
				}
			})
			ui.Divider(c)
			ui.Scroll(c).FillWidth().Grow(1).Gap(Space3).Children(func() {
				d.table.onCommit = func() { a.saveEnvironmentVariables(d) }
				a.kvTableWithLabels(c, &d.table, &d.variables, a.S.Env.Variables, a.S.Env.Key, a.S.Env.Value, a.S.Env.Description, a.S.Env.AddRow)
			})
			if s.err != "" {
				ui.Wrap(c, s.err).Color(theme.Danger)
			}
		})
	})
}

// saveEnvironments persists the current name and returns whether it is valid.
func (a *App) saveEnvironments() bool {
	s := &a.env
	d := s.current()
	if d == nil {
		return false
	}
	d.table.syncRows(&d.variables)
	if strings.TrimSpace(d.name) == "" {
		s.err, s.rename = a.S.Env.NameRequired, true
		return false
	}
	env := d.environment()
	if a.defaultEnvironment(d.saved) {
		env.Name = d.saved.Name
	}
	if slices.ContainsFunc(a.Svc.Environments.List(), func(other model.Environment) bool {
		return other.ID != env.ID && strings.EqualFold(strings.TrimSpace(other.Name), env.Name)
	}) {
		s.err = a.S.Env.NameDuplicate
		return false
	}
	if err := a.Svc.Environments.Save(env); err != nil {
		a.envError(err)
		return false
	}
	d.name, d.saved, s.err = env.Name, env, ""
	return true
}

func (a *App) commitVariableEditor() {
	if a.Main != PageWorkbench || a.Section != SectionEnvironments {
		return
	}
	if a.env.selected == globalsSidebarID {
		a.persistGlobals()
	} else if d := a.env.current(); d != nil {
		a.saveEnvironmentVariables(d)
	}
}

func (a *App) saveEnvironmentVariables(d *envDraft) {
	d.table.syncRows(&d.variables)
	if slices.Equal(d.variables, d.saved.Variables) {
		return
	}
	env, ok := a.Svc.Environments.Get(d.id)
	if !ok {
		return
	}
	if !slices.Equal(env.Variables, d.saved.Variables) {
		a.env.err = a.S.Env.VariablesConflict
		return
	}
	env.Variables = slices.Clone(d.variables)
	if err := a.Svc.Environments.Save(env); err != nil {
		a.envError(err)
		return
	}
	d.saved.Variables = env.Variables
	a.env.err = ""
}
