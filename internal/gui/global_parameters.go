package gui

import (
	"github.com/apix/apix/internal/execution"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/ui"
)

type globalParametersState struct {
	loaded           bool
	tab              Tab
	editor           requestTabState
	saved, attempted *model.GlobalParameters
	err              string
}

func (a *App) openGlobalParameters() {
	g := &a.globalParameters
	if !g.loaded || !g.tab.Dirty || g.err == a.S.GlobalParameters.Conflict {
		g.saved = a.Svc.Settings.Get().GlobalParameters.Clone()
		g.tab = Tab{ID: -1, Request: model.NewRequest("__global_parameters__")}
		if g.saved != nil {
			g.tab.Request.Params, g.tab.Request.Headers, g.tab.Request.Body = g.saved.Params, g.saved.Headers, g.saved.Body
			g.tab.Request = g.tab.Request.Clone()
		}
		g.editor = requestTabState{}
		g.editor.params = kvTableState{requestStyle: true, highlightVars: true}
		g.editor.headers = kvTableState{requestStyle: true, highlightVars: true, headers: true}
		g.editor.encoded = kvTableState{requestStyle: true, highlightVars: true}
		g.loaded, g.attempted, g.err = true, nil, ""
	}
	a.Main = PageGlobalParameters
}

func (g *globalParametersState) current() *model.GlobalParameters {
	r := g.tab.Request
	return &model.GlobalParameters{Params: r.Params, Headers: r.Headers, Body: r.Body}
}

func (a *App) saveGlobalParameters() {
	g := &a.globalParameters
	g.editor.params.syncRows(&g.tab.Request.Params)
	g.editor.headers.syncRows(&g.tab.Request.Headers)
	g.editor.encoded.syncRows(&g.tab.Request.Body.URLEncoded)
	g.editor.form.syncForm(&g.tab.Request.Body.Form)
	draft := g.current()
	if draft.Equal(g.attempted) {
		return
	}
	g.attempted = draft.Clone()
	current := a.Svc.Settings.Get()
	if !current.GlobalParameters.Equal(g.saved) {
		g.err = a.S.GlobalParameters.Conflict
		return
	}
	if !draft.Equal(g.saved) {
		current.GlobalParameters = g.attempted
		if err := a.Svc.Settings.Save(current); err != nil {
			g.err = err.Error()
			return
		}
	}
	g.saved, g.tab.Dirty, g.err = g.attempted, false, ""
}

func (a *App) globalParametersPage(c ui.C) {
	g, labels := &a.globalParameters, &a.S.GlobalParameters
	if !g.loaded {
		a.openGlobalParameters()
	}
	t, s := &g.tab, &g.editor
	ui.Column(c.Key("global-parameters-page")).Grow(1).FillHeight().MinWidth(0).Pad(Space4).Gap(Space3).Background(c.Theme().Card).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
			ui.Icon(c, icons.Globe).Size(Space4, Space4).Color(c.Theme().Primary)
			ui.Text(c, labels.Title).Weight(themes.WeightSemibold).FontSize(c.Theme().Metrics.FontSizeL).Grow(1)

		})
		ui.Wrap(c, labels.Description).FillWidth().Muted()
		ui.Wrap(c, labels.ScopeHelp).FillWidth().Muted().FontSize(c.Theme().Metrics.FontSizeS)
		ui.Tabs(c, &s.section, []requestSection{requestParams, requestHeaders, requestBody}, a.requestSectionLabel)
		if s.section == requestBody {
			ui.Wrap(c, labels.BodyHelp).FillWidth().Muted().FontSize(c.Theme().Metrics.FontSizeS)
			a.globalParametersBody(c.Key("body"), t, s)
		} else {
			ui.Scroll(c.KeyInt(int(s.section))).FillWidth().Grow(1).MinHeight(0).Children(func() {
				r := a.S.Request
				var changed bool
				if s.section == requestParams {
					changed = a.kvTableWithLabels(c, &s.params, &t.Request.Params, r.QueryParameters, r.ParamName, r.ParamValue, r.Description, r.AddParam)
				} else {
					changed = a.kvTableWithLabels(c, &s.headers, &t.Request.Headers, r.Headers, r.HeaderName, r.HeaderValue, r.Description, r.AddHeader)
				}
				t.Dirty = t.Dirty || changed
			})
		}
		if g.err != "" {
			ui.Wrap(c, g.err).FillWidth().Color(c.Theme().Danger)
		}
	})
	if _, clicked := c.Canvas().ClickTarget(); clicked {
		// Table actions defer their row changes until the click pass ends.
		c.After(func() {
			if t.Dirty {
				a.saveGlobalParameters()
			}
		})
	} else if t.Dirty {
		a.saveGlobalParameters()
	}
}

var globalBodyModes = []model.BodyMode{model.BodyNone, model.BodyJSON, model.BodyFormData, model.BodyURLEncoded, model.BodyRaw}

func (a *App) globalParametersBody(c ui.C, t *Tab, s *requestTabState) {
	body, labels := &t.Request.Body, &a.S.Request
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(Space2).Children(func() {
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			if ui.Select(c, &body.Mode, globalBodyModes, a.requestBodyModeLabel).Label(labels.BodyMode).Width(Space6 * 7).Changed() {
				t.Dirty = true
			}
			if body.Mode == model.BodyRaw && ui.TextField(c, &body.ContentType, labels.ContentType, "text/plain").Width(Space6*10).Changed() {
				t.Dirty = true
			}
		})
		switch body.Mode {
		case model.BodyJSON, model.BodyRaw:
			var changed bool
			if body.Mode == model.BodyJSON {
				changed = s.jsonBody.declare(c, a, t, &body.Text, labels.BodyText, a.palette)
			} else {
				changed = s.rawBody.declareRaw(c, a, t, &body.Text, labels.BodyText, a.palette, false)
			}
			t.Dirty = t.Dirty || changed
		case model.BodyFormData, model.BodyURLEncoded:
			ui.Scroll(c.Key(string(body.Mode))).FillWidth().Grow(1).MinHeight(0).Children(func() {
				if body.Mode == model.BodyFormData {
					a.requestFormSection(c, t, &s.form, false)
				} else if a.kvTable(c, &s.encoded, &body.URLEncoded) {
					t.Dirty = true
				}
			})
		}
	})
}

func (a *App) requestConnectionHeading(c ui.C, t *Tab) {
	labels := &a.S.GlobalParameters
	ui.Row(c.Key("request-connection-heading")).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
		ui.Text(c, a.S.Request.ConnectionGroup).Bold().Grow(1)
		if ui.Checkbox(c, &t.Request.DisableGlobalParameters, labels.DisableInheritance).Tooltip(labels.InheritanceHelp).Changed() {
			t.Dirty = true
		}
	})
}

// globalInheritedRows returns the read-only rows and body hint the global
// parameters would merge into this request, using the same precedence as the
// send pipeline and honoring the per-request opt-out.
func (a *App) globalInheritedRows(t *Tab) (params, headers []model.KV, bodyHint string) {
	settings := a.Svc.Settings.Get()
	if settings.GlobalParameters == nil || t.Request.DisableGlobalParameters {
		return
	}
	values := a.VarsFor(t)
	// Candidates ignore the request's omissions so a declined row stays visible
	// (rendered unchecked) rather than vanishing from the table.
	candidate := t.Request
	candidate.OmittedHeaders, candidate.OmittedParams = nil, nil
	own := execution.ExpandRequest(candidate, model.Settings{}, values)
	full := execution.ExpandRequest(candidate, settings, values)
	help := a.S.GlobalParameters.InheritedHelp
	if n := len(full.Params) - len(own.Params); n > 0 {
		params = append([]model.KV(nil), full.Params[:n]...)
		for i := range params {
			params[i].Description = help
			params[i].Disabled = t.Request.OmitsParam(params[i].Key)
		}
	}
	if n := len(full.Headers) - len(own.Headers); n > 0 {
		headers = append([]model.KV(nil), full.Headers[:n]...)
		for i := range headers {
			headers[i].Description = help
			headers[i].Disabled = t.Request.OmitsHeader(headers[i].Key)
		}
	}
	if full.Body.Mode != own.Body.Mode || full.Body.Text != own.Body.Text || len(full.Body.Form) != len(own.Body.Form) ||
		len(full.Body.URLEncoded) != len(own.Body.URLEncoded) {
		bodyHint = a.S.GlobalParameters.InheritedBodyHint
	}
	return
}
