package gui

import (
	"fmt"
	"strings"

	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/vars"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var snippetLangs = []string{"cURL", "Go", "Python", "JavaScript"}

// studioRightRail is the thin icon rail on the workbench's right edge, the
// way EasyPostman carries its panel toggles there.
func (a *App) studioRightRail(c ui.C) {
	// Sit beside the tab strip. The titlebar rule already separates these
	// buttons from the window controls.
	ui.Column(c).Width(rightRailWidth).Shrink(0).FillHeight().Background(a.palette.Sidebar).
		PadTop(Space2).PadBottom(Space2).Gap(Space1).Items(ui.Center).Children(func() {
		infoVisible := (a.showRequestInspector || a.inspectorOverlay) && !a.snippetsOpen && !a.varPanelOpen && a.workbenchPanelsFit(c)
		a.railToggle(c, icons.FileText, a.S.Snippets.InfoPanel, infoVisible || a.inspectorOverlay, func() {
			if !a.workbenchPanelsFit(c) {
				a.inspectorOverlay = !a.inspectorOverlay
				a.snippetsOpen, a.varPanelOpen = false, false
				return
			}
			a.snippetsOpen, a.varPanelOpen, a.inspectorOverlay = false, false, false
			current := a.Svc.Settings.Get()
			current.ShowRequestInspector = !infoVisible
			a.showRequestInspector = current.ShowRequestInspector
			a.saveSettingsAfter(c, current)
		})
		a.railToggle(c, icons.CodeXml, a.S.Snippets.CodePanel, a.snippetsOpen, func() {
			a.snippetsOpen = !a.snippetsOpen
			a.varPanelOpen = false
			if a.snippetsOpen {
				a.closeRequestInspector(c)
			}
		})
		a.railToggle(c, icons.Variable, a.S.VarPanel.Rail, a.varPanelOpen, func() {
			a.varPanelOpen = !a.varPanelOpen
			a.snippetsOpen = false
			if a.varPanelOpen {
				a.closeRequestInspector(c)
			}
		})
	})
}

// closeRequestInspector turns the info panel off. Code and variable panels
// replace it; closing those must not bring the info panel back.
func (a *App) closeRequestInspector(c ui.C) {
	a.inspectorOverlay = false
	if !a.showRequestInspector {
		return
	}
	current := a.Svc.Settings.Get()
	current.ShowRequestInspector = false
	a.showRequestInspector = false
	a.saveSettingsAfter(c, current)
}

func (a *App) workbenchPanelsFit(c ui.C) bool {
	return a.studioInspectorFits(c, rightRailWidth)
}

func (a *App) workbenchPanelDrawers(c ui.C, t *Tab) {
	spec := ui.DrawerSpec{Size: studioInspectorWidth, NonModal: true, Inset: gfx.Insets{Top: TitlebarHeight + TabBarHeight, Right: rightRailWidth}}
	ui.Drawer(c, &a.snippetsOpen, "", spec, func() { a.snippetsPanel(c, t) }, nil)
	ui.Drawer(c, &a.varPanelOpen, "", spec, func() { a.varPanelView(c, t) }, nil)
	ui.Drawer(c, &a.inspectorOverlay, "", spec, func() { a.studioRequestInspector(c, t) }, nil)
}

func (a *App) railToggle(c ui.C, icon gfx.Icon, label string, active bool, flip func()) {
	theme := c.Theme()
	bg, fg := ui.Color{}, theme.MutedForeground
	hover := ui.Look{}.Background(theme.Hover)
	pressed := ui.Look{}.Background(theme.Secondary)
	if active {
		bg, fg = theme.Primary, theme.PrimaryForeground
		hover = ui.Look{}.Background(theme.Primary.Mix(theme.PrimaryForeground, 0.14)).Border(theme.Primary)
		pressed = ui.Look{}.Background(theme.Primary.Mix(theme.Foreground, 0.16)).Border(theme.Primary)
	}
	button := ui.ButtonBase(c, label).Size(railButtonSize, railButtonSize).
		Radius(theme.Metrics.RadiusControl).Background(bg).
		Hover(hover).Pressed(pressed).Focus(ui.Look{}.Ring(2, theme.Ring)).Transition().
		Tooltip(label)
	if active {
		button.Border(1, theme.Primary)
	}
	button.Children(func() {
		ui.Icon(c, icon).Size(Space4+Space1, Space4+Space1).Color(fg)
	})
	if button.Clicked() {
		flip()
	}
}

func (a *App) snippetsPanel(c ui.C, t *Tab) {
	theme, l := c.Theme(), &a.S.Snippets
	if a.snippetLang == "" {
		a.snippetLang = snippetLangs[0]
	}
	studioSidePanel(c, func() {
		ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
			ui.Text(c, l.Title).Bold().Grow(1).Ellipsis()
			wrapBg := ui.Color{}
			if a.snippetWrap {
				wrapBg = theme.Accent
			}
			if ui.Button(c, l.Wrap).Icon(icons.WrapText).IconOnly().Ghost().Height(theme.Metrics.ControlHeight - 4).
				Tooltip(l.Wrap).Background(wrapBg).Shrink(0).Clicked() {
				a.snippetWrap = !a.snippetWrap
			}
			if ui.Button(c, l.Copy).Icon(icons.Copy).IconOnly().Ghost().Height(theme.Metrics.ControlHeight - 4).Tooltip(l.Copy).Shrink(0).Clicked() {
				a.responseCopy(c, strings.TrimSpace(a.buildSnippet(t)))
			}
			if ui.Button(c, a.S.Common.Close).Icon(icons.X).IconOnly().Ghost().Height(theme.Metrics.ControlHeight - 4).Tooltip(a.S.Common.Close).Shrink(0).Clicked() {
				a.snippetsOpen = false
			}
		})
		ui.Select(c, &a.snippetLang, snippetLangs, func(lang string) string { return lang }).
			Label(l.Language).FillWidth().Changed()
		code := a.buildSnippet(t)
		if code == "" {
			ui.Text(c, l.Empty).Muted().FontSize(theme.Metrics.FontSizeS)
			return
		}
		view := ui.State[responseCodeView](c, "snippet-code")
		view.set(code, format.TokenizeSnippet(a.snippetLang, code))
		view.frame = true
		view.declare(c, l.View, a.palette, a.snippetWrap, nil)
	})
}

// buildSnippet renders the tab's request as runnable code in the chosen
// language, with the same variable values the send pipeline would use.
func (a *App) buildSnippet(t *Tab) string {
	req := vars.Apply(t.Request, a.VarsFor(t))
	if strings.TrimSpace(req.URL) == "" {
		return ""
	}
	switch a.snippetLang {
	case "Go":
		return snippetGo(req)
	case "Python":
		return snippetPython(req)
	case "JavaScript":
		return snippetJavaScript(req)
	default:
		return snippetCURL(req)
	}
}

func snippetHeaders(req model.Request) []model.KV {
	var out []model.KV
	for _, h := range req.Headers {
		if !h.Disabled && h.Key != "" {
			out = append(out, h)
		}
	}
	return out
}

func snippetBody(req model.Request) string {
	switch req.Body.Mode {
	case model.BodyNone:
		return ""
	case model.BodyURLEncoded:
		var pairs []string
		for _, kv := range req.Body.URLEncoded {
			if !kv.Disabled && kv.Key != "" {
				pairs = append(pairs, kv.Key+"="+kv.Value)
			}
		}
		return strings.Join(pairs, "&")
	default:
		return req.Body.Text
	}
}

func snippetCURL(req model.Request) string {
	var b strings.Builder
	fmt.Fprintf(&b, "curl -X %s %s", req.Method, shellQuote(req.URL))
	for _, h := range snippetHeaders(req) {
		fmt.Fprintf(&b, " \\\n  -H %s", shellQuote(h.Key+": "+h.Value))
	}
	if body := snippetBody(req); body != "" {
		fmt.Fprintf(&b, " \\\n  -d %s", shellQuote(body))
	}
	return b.String()
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func snippetGo(req model.Request) string {
	var b strings.Builder
	body := snippetBody(req)
	if body != "" {
		fmt.Fprintf(&b, "body := strings.NewReader(%q)\n", body)
	} else {
		b.WriteString("var body io.Reader\n")
	}
	fmt.Fprintf(&b, "req, err := http.NewRequest(%q, %q, body)\nif err != nil {\n\tlog.Fatal(err)\n}\n", string(req.Method), req.URL)
	for _, h := range snippetHeaders(req) {
		fmt.Fprintf(&b, "req.Header.Set(%q, %q)\n", h.Key, h.Value)
	}
	b.WriteString("resp, err := http.DefaultClient.Do(req)\nif err != nil {\n\tlog.Fatal(err)\n}\ndefer resp.Body.Close()\ndata, err := io.ReadAll(resp.Body)\nif err != nil {\n\tlog.Fatal(err)\n}\nfmt.Println(string(data))")
	return b.String()
}

func snippetPython(req model.Request) string {
	var b strings.Builder
	b.WriteString("import requests\n\n")
	fmt.Fprintf(&b, "url = %q\n", req.URL)
	headers := snippetHeaders(req)
	if len(headers) > 0 {
		b.WriteString("headers = {\n")
		for _, h := range headers {
			fmt.Fprintf(&b, "    %q: %q,\n", h.Key, h.Value)
		}
		b.WriteString("}\n")
	}
	body := snippetBody(req)
	if body != "" {
		fmt.Fprintf(&b, "data = %q\n", body)
	}
	b.WriteString("resp = requests.request(")
	fmt.Fprintf(&b, "%q, url", strings.ToLower(string(req.Method)))
	if len(headers) > 0 {
		b.WriteString(", headers=headers")
	}
	if body != "" {
		b.WriteString(", data=data")
	}
	b.WriteString(")\nprint(resp.status_code, resp.text)")
	return b.String()
}

func snippetJavaScript(req model.Request) string {
	var b strings.Builder
	fmt.Fprintf(&b, "const resp = await fetch(%q, {\n  method: %q,\n", req.URL, string(req.Method))
	headers := snippetHeaders(req)
	if len(headers) > 0 {
		b.WriteString("  headers: {\n")
		for _, h := range headers {
			fmt.Fprintf(&b, "    %q: %q,\n", h.Key, h.Value)
		}
		b.WriteString("  },\n")
	}
	if body := snippetBody(req); body != "" {
		fmt.Fprintf(&b, "  body: %q,\n", body)
	}
	b.WriteString("});\nconsole.log(resp.status, await resp.text());")
	return b.String()
}
