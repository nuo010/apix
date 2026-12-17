package gui

import (
	"strconv"
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type varPanelState struct {
	scope      string
	refreshSeq int
	builtKey   string
	sections   []varSection
}

type varSection struct {
	badge string
	color ui.Color
	title string
	rows  []varRow
}

type varRow struct {
	key   string
	value string
	copy  string
	tip   string
}

// varPanel is the variable inspector toggled from the right rail: grouped
// sources with letter badges, live values and click-to-copy.
func (a *App) varPanelView(c ui.C, t *Tab) {
	theme, l := c.Theme(), &a.S.VarPanel
	a.varPanelBuild(t)
	s := &a.varPanel
	studioSidePanel(c, func() {
		ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
			ui.Text(c, l.Title).Bold().Grow(1).Ellipsis()
			if ui.Button(c, l.Refresh).Icon(icons.RefreshCw).IconOnly().Ghost().Height(theme.Metrics.ControlHeight - 4).Tooltip(l.Refresh).Shrink(0).Clicked() {
				s.refreshSeq++
				a.Toast(l.Refreshed, "", ui.ToastSuccess)
			}
			if ui.Button(c, l.Collapse).Icon(icons.X).IconOnly().Ghost().Height(theme.Metrics.ControlHeight - 4).Tooltip(l.Collapse).Shrink(0).Clicked() {
				a.varPanelOpen = false
			}
		})
		ui.Row(c).FillWidth().Gap(Space1).Children(func() {
			for _, scope := range []struct{ id, label string }{{"all", l.All}, {"used", l.Used}} {
				btn := ui.Button(c, scope.label).Small().Height(theme.Metrics.ControlHeight - 4)
				if s.scope == scope.id {
					btn.Background(theme.Accent).Color(theme.AccentForeground)
				} else {
					btn.Ghost()
				}
				if btn.Clicked() {
					s.scope = scope.id
				}
			}
		})
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
			if len(s.sections) == 0 && len(t.missingURLVars) == 0 {
				ui.Text(c, l.EmptyUsed).Muted().FontSize(theme.Metrics.FontSizeS)
				return
			}
			ui.Column(c).FillWidth().Gap(Space2).Children(func() {
				if len(t.missingURLVars) > 0 {
					ui.Text(c, a.S.Request.MissingAtSend).Bold().Color(theme.Danger).FontSize(theme.Metrics.FontSizeS)
					for i, name := range t.missingURLVars {
						ui.Wrap(c.Key("missing-url").KeyInt(i), "{{"+name+"}}").FillWidth()
					}
				}
				for i, sec := range s.sections {
					section := sec
					kc := c.KeyInt(i)
					ui.Column(kc).FillWidth().Gap(Space1).Children(func() {
						ui.Row(kc).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
							a.varBadge(kc, section.badge, section.color)
							ui.Text(kc, section.title+" ("+strconv.Itoa(len(section.rows))+")").
								Bold().FontSize(theme.Metrics.FontSizeS).Grow(1).Ellipsis()
						})
						for j, row := range section.rows {
							rk := kc.KeyInt(j)
							btn := ui.ButtonBase(rk, row.key).FillWidth().Height(theme.Metrics.ControlHeight - 4).
								PadX(Space2).Radius(theme.Metrics.RadiusControl).
								Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).
								Focus(ui.Look{}.Ring(2, theme.Ring)).Transition().Tooltip(row.tip).
								Children(func() {
									ui.Row(rk).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
										ui.Text(rk, row.key).Width(Space6*6 + Space2).Shrink(0).
											FontSize(theme.Metrics.FontSizeS).Ellipsis()
										ui.Text(rk, row.value).Grow(1).MinWidth(0).Muted().
											FontSize(theme.Metrics.FontSizeS).Ellipsis()
									})
								})
							if btn.Clicked() {
								a.varPanelCopy(c, row)
							}
						}
					})
				}
			})
		})
	})
}

func (a *App) varBadge(c ui.C, letter string, color ui.Color) {
	theme := c.Theme()
	ui.Row(c).Size(Space4+Space1, Space4+Space1).Shrink(0).Center().
		Background(color.WithAlpha(0.12)).Radius(theme.Metrics.RadiusControl).Children(func() {
		ui.Text(c, letter).FontSize(theme.Metrics.FontSizeS).Bold().Color(color)
	})
}

func (a *App) varPanelCopy(c ui.C, row varRow) {
	c.After(func() {
		if err := app.SetClipboardText(row.copy); err != nil {
			a.Toast(a.S.Response.CopyError, err.Error(), ui.ToastError)
			return
		}
		a.Toast(a.S.VarPanel.Copied, row.copy, ui.ToastSuccess)
	})
}

// varPanelBuild resolves the visible sections once per tab/scope/refresh key
// so scrolling and unrelated repaints do not re-read the services.
func (a *App) varPanelBuild(t *Tab) {
	s := &a.varPanel
	if s.scope == "" {
		s.scope = "all"
	}
	col, _ := a.Svc.Collections.Get(t.CollectionID)
	env, _ := a.activeEnvironment(col)
	key := strings.Join([]string{
		strconv.Itoa(t.ID), t.CollectionID, env.ID, strconv.Itoa(s.refreshSeq), s.scope,
	}, "|")
	if key == s.builtKey {
		return
	}
	s.builtKey = key
	l := &a.S.VarPanel
	used := a.varPanelUsed(t)
	s.sections = nil
	add := func(badge string, color ui.Color, title string, kvs []model.KV, token bool) {
		var rows []varRow
		for _, kv := range kvs {
			if kv.Disabled || kv.Key == "" || (s.scope == "used" && !used[kv.Key]) {
				continue
			}
			row := varRow{key: kv.Key, value: kv.Value, copy: kv.Value, tip: l.CopyValue}
			if token {
				row.copy = "{{" + kv.Key + "}}"
				row.tip = l.CopyToken
			}
			rows = append(rows, row)
		}
		if len(rows) > 0 {
			s.sections = append(s.sections, varSection{badge: badge, color: color, title: title, rows: rows})
		}
	}
	add("E", a.theme.Success, l.Env, env.Variables, false)
	add("C", a.theme.Primary, l.Collection, col.Variables, false)
	add("G", a.palette.Warning, l.Global, a.globalVariables(), false)
	add("$", a.palette.CodeLiteral, l.Builtins, a.builtinVariableDescriptions(), true)
}

func (a *App) builtinVariableDescriptions() []model.KV {
	l := &a.S.VarPanel
	return []model.KV{
		{Key: "$guid", Value: l.DGUID},
		{Key: "$uuid", Value: l.DUUID},
		{Key: "$timestamp", Value: l.DTimestamp},
		{Key: "$timestampMs", Value: l.DTimestampMs},
		{Key: "$isoTimestamp", Value: l.DIso},
		{Key: "$randomInt", Value: l.DRandomInt},
		{Key: "$randomBoolean", Value: l.DBool},
		{Key: "$randomHexColor", Value: l.DHex},
		{Key: "$randomAlphaNumeric", Value: l.DAlpha},
	}
}

// varPanelUsed collects the {{names}} the active request actually references.
func (a *App) varPanelUsed(t *Tab) map[string]bool {
	r := t.Request
	var sb strings.Builder
	sb.WriteString(r.URL)
	for _, kv := range r.Params {
		if !kv.Disabled {
			sb.WriteString(kv.Key)
			sb.WriteString(kv.Value)
		}
	}
	for _, kv := range r.Headers {
		if !kv.Disabled {
			sb.WriteString(kv.Key)
			sb.WriteString(kv.Value)
		}
	}
	sb.WriteString(r.Body.Text)
	for _, kv := range r.Body.URLEncoded {
		if !kv.Disabled {
			sb.WriteString(kv.Key)
			sb.WriteString(kv.Value)
		}
	}
	for _, f := range r.Body.Form {
		if !f.Disabled {
			sb.WriteString(f.Key)
			sb.WriteString(f.Value)
		}
	}
	sb.WriteString(r.Auth.Token)
	sb.WriteString(r.Auth.Username)
	sb.WriteString(r.Auth.Password)
	sb.WriteString(r.Auth.Key)
	sb.WriteString(r.Auth.Value)
	used := map[string]bool{}
	for _, tok := range parseVarTokens(sb.String(), nil) {
		used[tok.Name] = true
	}
	return used
}
