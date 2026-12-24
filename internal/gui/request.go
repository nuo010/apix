package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/apix/apix/internal/auth"
	"github.com/apix/apix/internal/execution"
	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/importer"
	"github.com/apix/apix/internal/model"
	requestservice "github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/update"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type requestSection uint8

const (
	requestParams requestSection = iota
	requestHeaders
	requestBody
	requestAuth
	requestScripts
	requestSettings
	requestNotes
)

var requestSections = []requestSection{requestParams, requestHeaders, requestBody, requestAuth, requestScripts, requestSettings, requestNotes}

var requestBodyModes = []model.BodyMode{model.BodyNone, model.BodyFormData, model.BodyURLEncoded, model.BodyRaw, model.BodyBinary}

// requestBodyFormats is the raw-body language list used by Postman: each entry
// selects the syntax and the Content-Type sent when the user has not set one.
var requestBodyFormats = []string{"text", "JavaScript", "JSON", "HTML", "XML"}
var requestFileModes = []bool{false, true}
var requestAPIKeyLocations = []model.APIKeyIn{model.APIKeyInHeader, model.APIKeyInQuery}

// requestState keeps section selection and table identities separately per tab.
type requestState struct {
	tabs    map[int]*requestTabState
	cookies manualCookieState
}

type requestTabState struct {
	saved                                      bool
	sectionArrival                             panelArrival[requestSection]
	auth                                       authEditorState
	section                                    requestSection
	params, headers, encoded, form             kvTableState
	jsonBody                                   requestJSONEditor
	rawBody                                    requestJSONEditor
	rawXMLContentType, rawXMLText              string
	rawXMLChecked, rawIsXML                    bool
	url                                        string
	urlField                                   varFieldState
	requestID                                  string
	transfer                                   *requestTransferState
	downloadJob                                *sendJob
	downloadPath                               string
	pickJob                                    *requestDownloadPick
	pick                                       *ui.EffectState[string, *requestDownloadPick]
	writeJob                                   *requestDownload
	write                                      *ui.EffectState[struct{}, *requestDownload]
	timeout, responseDisplay, responseDownload requestNumberSetting
	httpVersion                                model.HTTPVersion
	graphQLBody, graphQLQuery                  string
	graphQLVariables                           string
	graphQLRaw, graphQLError                   bool
	graphQLSchema                              graphQLSchemaState
	editorEnhance                              EditorEnhanceState
	captions                                   [requestNotes + 1]requestSectionCaption
}

type requestSectionCaption struct {
	label, accessible, countLabel string
	count                         int
}

type requestDownload struct {
	path string
	body []byte
}

type requestDownloadPick struct {
	options app.SaveFileOptions
	body    []byte
}

func (a *App) requestTab(t *Tab) *requestTabState {
	if a.request.tabs == nil {
		a.request.tabs = make(map[int]*requestTabState)
	}
	s := a.request.tabs[t.ID]
	// OpenRequest can replace the request in an existing empty tab. Preserve
	// its authored URL and Params: sending merges them after expansion, where
	// raw placeholders may become equal or introduce URL delimiters. Parsing
	// or materializing query rows here could silently change that behavior.
	// Only explicit URL/table edits synchronize the two representations.
	if s == nil || s.requestID != t.Request.ID {
		s = &requestTabState{url: t.Request.URL, requestID: t.Request.ID}
		if version, _ := soapBodyInfo(&t.Request); version != soapNone {
			s.section = requestBody
		}
		s.headers.headers = true
		s.params.requestStyle, s.headers.requestStyle, s.encoded.requestStyle = true, true, true
		s.params.highlightVars = true
		s.headers.highlightVars = true
		s.encoded.highlightVars = true
		s.params.onGhostToggle = func(key string, enabled bool) {
			t.Request.SetOmitParam(key, !enabled)
			t.Dirty = true
		}
		s.headers.onGhostToggle = func(key string, enabled bool) {
			t.Request.SetOmitHeader(key, !enabled)
			t.Dirty = true
		}
		s.pick = ui.NewEffectKeyed(func(_ context.Context, job *requestDownloadPick) (string, error) {
			return app.SaveFile(job.options)
		})
		s.write = ui.NewEffectKeyed(func(_ context.Context, job *requestDownload) (struct{}, error) {
			return struct{}{}, os.WriteFile(job.path, job.body, 0600)
		})
		a.request.tabs[t.ID] = s
	}
	// Closing a tab releases its editor state on the next declaration.
	for id := range a.request.tabs {
		if !slices.ContainsFunc(a.tabs, func(tab *Tab) bool { return tab.ID == id }) {
			delete(a.request.tabs, id)
		}
	}
	return s
}

func (a *App) requestPane(c ui.C, t *Tab) {
	s := a.requestTab(t)
	a.requestDownloads(c)
	pastedCurl := false
	if s.url != t.Request.URL {
		if a.tryImportPastedCurl(t, s) {
			pastedCurl = true
		} else {
			requestParamsFromURL(&t.Request)
			s.url = t.Request.URL
		}
	}
	if s.params.syncRows(&t.Request.Params) {
		t.Dirty = true
		requestURLFromParams(&t.Request)
		s.url = t.Request.URL
	}
	panel := ui.Column(c).Fill().PadX(Space3).PadY(Space3).Gap(Space1)
	s.sectionArrival.paint(c.Key("request-section-arrival"), panel, s.section)
	panel.Children(func() {
		a.requestURLBar(c, t, s, pastedCurl)
		a.requestSectionTabs(c, t, s)
		body := &t.Request.Body
		inheritedParams, inheritedHeaders, inheritedBodyHint := a.globalInheritedRows(t)
		fullHeightBody := s.section == requestBody &&
			(body.Mode == model.BodyRaw || body.Mode == model.BodyJSON && body.ContentType != graphQLBodyTag)
		if fullHeightBody {
			ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
				a.requestBodySection(c, t, s)
				if inheritedBodyHint != "" {
					ui.Wrap(c, inheritedBodyHint).FillWidth().Muted().FontSize(c.Theme().Metrics.FontSizeS)
				}
			})
			return
		}
		if s.section == requestScripts {
			ui.Column(c).FillWidth().Grow(1).MinHeight(0).PadTop(Space1).Children(func() { a.scriptsSection(c, t) })
			return
		}
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).AlwaysScrollbars().Children(func() {
			ui.Column(c).FillWidth().Gap(Space2).Children(func() {
				switch s.section {
				case requestParams:
					labels := a.S.Request
					s.params.inherited = inheritedParams
					if a.kvTableWithLabels(c, &s.params, &t.Request.Params, labels.QueryParameters, labels.ParamName, labels.ParamValue, labels.Description, labels.AddParam) {
						t.Dirty = true
						requestURLFromParams(&t.Request)
						s.url = t.Request.URL
						c.After(func() {
							t.Dirty = true
							requestURLFromParams(&t.Request)
							s.url = t.Request.URL
						})
					}
				case requestHeaders:
					labels := a.S.Request
					s.headers.foldDefaultHeaders = true
					s.headers.defaults = requestDefaultHeaders(&t.Request)
					s.headers.inherited = inheritedHeaders
					if a.kvTableWithLabels(c, &s.headers, &t.Request.Headers, labels.Headers, labels.HeaderName, labels.HeaderValue, labels.Description, labels.AddHeader,
						func(c ui.C) { a.requestDefaultHeadersButton(c, &s.headers) }) {
						t.Dirty = true
					}
				case requestBody:
					a.requestBodySection(c, t, s)
					if inheritedBodyHint != "" {
						ui.Wrap(c, inheritedBodyHint).FillWidth().Muted().FontSize(c.Theme().Metrics.FontSizeS)
					}
				case requestAuth:
					a.requestAuthSection(c, t)
				case requestSettings:
					a.requestSettingsSection(c, t, s)
				case requestNotes:
					a.requestNotesSection(c, t)
				}
			})
		})
	})
	if ui.Shortcut(c, ui.Primary, "enter") && !t.Sending && !s.graphQLError {
		a.Send(t)
	}
	if ui.Shortcut(c, ui.Primary, "s") {
		c.After(func() { a.RequestSave(t) })
	}
}

func (a *App) requestNotesSection(c ui.C, t *Tab) {
	labels := a.S.Common
	if ui.TextArea(c, &t.Request.Notes, labels.Notes, labels.NotesPlaceholder).FillWidth().Height(6 * Space6).Changed() {
		t.Dirty = true
	}
}

func requestMethodLabel(m model.Method) string { return string(m) }

func (a *App) requestSectionLabel(section requestSection) string {
	s := &a.S.Request
	switch section {
	case requestParams:
		return s.Params
	case requestHeaders:
		return s.Headers
	case requestBody:
		return s.Body
	case requestAuth:
		return s.Auth
	case requestSettings:
		return s.Settings
	case requestNotes:
		return a.S.Common.Notes
	default:
		return s.Scripts
	}
}

func (a *App) requestBodyModeLabel(mode model.BodyMode) string {
	s := &a.S.Request
	switch mode {
	case model.BodyJSON:
		return "JSON"
	case model.BodyRaw:
		return "raw"
	case model.BodyFormData:
		return s.FormData
	case model.BodyURLEncoded:
		return s.URLEncoded
	case model.BodyBinary:
		return s.Binary
	default:
		return s.None
	}
}

func (a *App) requestBodyFormatLabel(value string, graphQL bool) string {
	if graphQL {
		return "GraphQL"
	}
	if value == "text" {
		return a.S.Request.Text
	}
	return value
}

func requestBodyFormatOf(b model.Body) string {
	if b.Mode == model.BodyJSON {
		return "JSON"
	}
	ct := strings.ToLower(strings.TrimSpace(b.ContentType))
	switch {
	case strings.Contains(ct, "javascript"):
		return "JavaScript"
	case strings.Contains(ct, "html"):
		return "HTML"
	case strings.Contains(ct, "xml"):
		return "XML"
	default:
		return "text"
	}
}

func requestBodyFormatApply(format string) (model.BodyMode, string) {
	switch format {
	case "JSON":
		return model.BodyJSON, ""
	case "JavaScript":
		return model.BodyRaw, "application/javascript"
	case "HTML":
		return model.BodyRaw, "text/html"
	case "XML":
		return model.BodyRaw, "application/xml"
	default:
		return model.BodyRaw, "text/plain"
	}
}

func (a *App) editorWidth(c ui.C) float32 {
	if a.snippetsOpen && a.workbenchPanelsFit(c) {
		return a.snippetSplit.Pos - 2*Space4
	}
	width := c.Bounds().Width - RailWidth - a.sideSplit.Pos - rightRailWidth - Space2 - 2*Space3
	if a.workbenchPanelsFit(c) && (a.varPanelOpen || a.snippetsOpen || a.showRequestInspector || a.inspectorOverlay) {
		width -= studioInspectorWidth
	}
	return width
}
func (a *App) bodyModeRadiosFit(c ui.C) bool {
	return a.editorWidth(c) >= Space6*33+max(0, c.Theme().Metrics.FontSizeM-13)*Space6
}

func (a *App) requestBodySection(c ui.C, t *Tab, s *requestTabState) {
	b := &t.Request.Body
	theme := c.Theme()
	ui.Row(c.Key("body-toolbar")).FillWidth().Height(TabBarHeight).Shrink(0).Gap(Space1).Items(ui.Center).Children(func() {
		mode := b.Mode
		switch mode {
		case model.BodyJSON:
			mode = model.BodyRaw
		case "":
			mode = model.BodyNone
		}
		initial := mode
		if a.bodyModeRadiosFit(c) {
			rc := c.Key("modes")
			ui.Row(rc).Gap(Space2).Items(ui.Center).Shrink(0).FocusGroup(ui.FocusHorizontal).Children(func() {
				for _, option := range requestBodyModes {
					ui.Radio(rc.Key(string(option)), &mode, option, a.requestBodyModeLabel(option))
				}
			})
		} else {
			ui.Select(c.Key("mode"), &mode, requestBodyModes, a.requestBodyModeLabel).
				Label(a.S.Request.BodyMode).Small().Width(Space6 * 5).ListMaxWidth(Space6 * 7).ListMaxHeight(Space6 * 9).Shrink(0).Background(theme.Muted).Changed()
		}
		if initial != model.BodyRaw && mode == initial {
			ui.Row(c).Width(Space1).Shrink(0)
			if ui.Button(c.Key("quick-json"), "JSON").Icon(icons.Braces).Small().Ghost().Shrink(0).Clicked() {
				mode = model.BodyRaw
			}
		}
		if mode != initial {
			b.Mode, t.Dirty = mode, true
			if mode == model.BodyRaw {
				b.Mode, b.ContentType = model.BodyJSON, ""
				c.After(func() { s.jsonBody.focusOnOpen = true })
			} else if b.ContentType == graphQLBodyTag {
				b.ContentType = ""
			}
		}
		if b.Mode != model.BodyJSON && b.Mode != model.BodyRaw {
			return
		}
		graphQL := b.Mode == model.BodyJSON && b.ContentType == graphQLBodyTag
		bodyFormat := requestBodyFormatOf(*b)
		if ui.Select(c.Key("format"), &bodyFormat, requestBodyFormats, func(value string) string {
			return a.requestBodyFormatLabel(value, graphQL)
		}).Label(a.S.Request.BodyFormat).Small().Width(Space6 * 5).ListMaxWidth(Space6 * 7).Shrink(0).Background(theme.Muted).Disabled(graphQL).Changed() {
			t.Dirty = true
			b.Mode, b.ContentType = requestBodyFormatApply(bodyFormat)
		}
		if b.Mode == model.BodyRaw {
			if ui.TextField(c.Key("content-type"), &b.ContentType, a.S.Request.ContentType, "text/plain").
				Width(Space6 * 8).MinWidth(Space6 * 4).Height(theme.Metrics.ControlHeight - Space1).Background(theme.Card).Changed() {
				t.Dirty = true
			}
			if !s.rawXMLChecked || s.rawXMLContentType != b.ContentType || s.rawXMLText != b.Text {
				s.rawXMLChecked = true
				s.rawXMLContentType, s.rawXMLText = b.ContentType, b.Text
				s.rawIsXML = format.IsXML(b.ContentType, []byte(b.Text))
			}
		}
		ui.Spacer(c)
		a.editorEnhanceButtons(c.Key("body-enhance"), &s.editorEnhance)
		if !graphQL && (b.Mode == model.BodyJSON || s.rawIsXML && b.Mode == model.BodyRaw) {
			if ui.Button(c.Key("pretty"), a.S.Request.Format).Icon(icons.Braces).IconOnly().Ghost().
				Size(theme.Metrics.ControlHeight-Space1, theme.Metrics.ControlHeight-Space1).Tooltip(a.S.Request.Format).Clicked() {
				if b.Mode == model.BodyJSON {
					var out bytes.Buffer
					if err := json.Indent(&out, []byte(b.Text), "", "  "); err != nil {
						a.Toast(a.S.Request.InvalidJSON, err.Error(), ui.ToastError)
					} else if text := out.String(); text != b.Text {
						b.Text, t.Dirty = text, true
					}
				} else if pretty, err := format.PrettyXML([]byte(b.Text)); err != nil {
					a.Toast(a.S.Request.InvalidXML, err.Error(), ui.ToastError)
				} else if pretty != b.Text {
					b.Text, t.Dirty = pretty, true
				}
			}
		}
		if b.Mode == model.BodyJSON && !graphQL {
			if ui.Button(c.Key("compact"), a.S.Request.Compact).Icon(icons.Minimize2).IconOnly().Ghost().
				Size(theme.Metrics.ControlHeight-Space1, theme.Metrics.ControlHeight-Space1).Tooltip(a.S.Request.Compact).Clicked() {
				if compact, err := format.CompactJSON([]byte(b.Text)); err != nil {
					a.Toast(a.S.Request.InvalidJSON, err.Error(), ui.ToastError)
				} else if compact != b.Text {
					b.Text, t.Dirty = compact, true
				}
			}
		}
		if b.Mode == model.BodyJSON && !graphQL {
			s.jsonBody.structure.update(b.Text)
			a.codeFoldButton(c.Key("body-fold"), &s.jsonBody.structure, func() { s.jsonBody.native.Editor.MoveTo(0, false) })
		}
	})
	a.requestContentTypeWarning(c.Key("content-type-conflict"), t)
	switch b.Mode {
	case model.BodyJSON:
		if b.ContentType == graphQLBodyTag && a.graphQLBodySection(c, t, s) {
			return
		}
		ui.Column(c).FillWidth().Grow(1).MinHeight(Space6 * 4).Clip().Children(func() {
			if s.jsonBody.declare(c, a, t, &b.Text, a.S.Request.BodyText, a.palette) {
				t.Dirty = true
			}
			a.editorEnhanceFindPanel(c, &s.editorEnhance, &b.Text, func() { t.Dirty = true }, true)
		})
	case model.BodyRaw:
		a.soapBodyControls(c, t)
		ui.Column(c).FillWidth().Grow(1).MinHeight(Space6 * 4).Clip().Children(func() {
			if s.rawBody.declareRaw(c, a, t, &b.Text, a.S.Request.BodyText, a.palette, s.rawIsXML) {
				t.Dirty = true
			}
			a.editorEnhanceFindPanel(c, &s.editorEnhance, &b.Text, func() { t.Dirty = true }, true)
		})
	default:
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			switch b.Mode {
			case model.BodyURLEncoded:
				if a.kvTable(c, &s.encoded, &b.URLEncoded) {
					t.Dirty = true
				}
			case model.BodyFormData:
				a.requestFileDropBar(c.Key("form-drop"), t)
				a.requestFormSection(c, t, &s.form, true)
			case model.BodyBinary:
				a.requestFileDropBar(c.Key("bin-drop"), t)
				a.requestFileField(c, t, &b.FilePath)
			}
		})
	}
}

// requestContentTypeConflict finds an enabled explicit Content-Type header
// whose media type disagrees with the body format. Sending keeps the header.
func requestContentTypeConflict(req *model.Request) (int, string) {
	b := req.Body
	expected := ""
	switch {
	case b.Mode == model.BodyJSON:
		expected = "application/json"
	case b.Mode == model.BodyRaw && strings.TrimSpace(b.ContentType) != "":
		expected = strings.TrimSpace(b.ContentType)
	default:
		return -1, ""
	}
	for i, header := range req.Headers {
		if header.Disabled || !strings.EqualFold(strings.TrimSpace(header.Key), "Content-Type") {
			continue
		}
		if strings.Contains(header.Value, "{{") || contentTypeCompatible(header.Value, expected) {
			return -1, ""
		}
		return i, expected
	}
	return -1, ""
}

func contentTypeCompatible(header, expected string) bool {
	got, _, errGot := mime.ParseMediaType(header)
	want, _, errWant := mime.ParseMediaType(expected)
	if errGot != nil || errWant != nil {
		return strings.EqualFold(strings.TrimSpace(header), strings.TrimSpace(expected))
	}
	family := func(media string) string {
		switch {
		case media == "application/json" || media == "text/json" || strings.HasSuffix(media, "+json"):
			return "json"
		case strings.HasSuffix(media, "/xml") || strings.HasSuffix(media, "+xml"):
			return "xml"
		}
		return media
	}
	return family(got) == family(want)
}

func (a *App) requestContentTypeWarning(c ui.C, t *Tab) {
	index, expected := requestContentTypeConflict(&t.Request)
	if index < 0 {
		return
	}
	theme, labels := c.Theme(), &a.S.Request
	ui.Row(c).FillWidth().Shrink(0).PadX(Space2).PadY(Space1).Gap(Space2).Items(ui.Center).
		Background(a.palette.Warning.WithAlpha(0.1)).Radius(theme.Metrics.RadiusControl).Children(func() {
		ui.Icon(c, icons.TriangleAlert).Size(compactIconSize, compactIconSize).Color(a.palette.Warning).Shrink(0)
		ui.Text(c, fmt.Sprintf(labels.ContentTypeConflict, t.Request.Headers[index].Value)).
			FontSize(theme.Metrics.FontSizeS).Grow(1).MinWidth(0).Ellipsis()
		if ui.Button(c, fmt.Sprintf(labels.ContentTypeUse, expected)).Small().Outline().Shrink(0).Clicked() {
			t.Request.Headers[index].Value, t.Dirty = expected, true
		}
	})
}

func (a *App) requestFileModeLabel(file bool) string {
	if file {
		return a.S.Request.File
	}
	return a.S.Request.Text
}

func (a *App) requestFormSection(c ui.C, t *Tab, s *kvTableState, allowFiles bool) {
	rows := &t.Request.Body.Form
	if s.syncForm(rows) {
		t.Dirty = true
	}
	display := *rows
	if len(display) == 0 || !formBlank(display[len(display)-1]) {
		display = append(slices.Clone(display), model.FormField{})
	}
	s.resize(len(display))
	theme := c.Theme()
	rowHeight := theme.Metrics.ControlHeight
	field := varFieldStyle{
		height: rowHeight, padX: Space3, radius: theme.Metrics.RadiusControl,
		borderWidth: 1, borderColor: theme.Input, bgColor: theme.Background,
		grow: 1, hasBasis: true, basis: 0,
	}
	for i := range display {
		r, state := &display[i], s.rows[i]
		if i < len(*rows) {
			r = &(*rows)[i]
		}
		state.enabled = !r.Disabled
		// Every row keeps the same trailing slot, so the text/file control stays
		// in one column whether or not this row can be deleted yet.
		ui.Row(c.KeyInt(state.id)).FillWidth().Height(rowHeight).Gap(Space2).Items(ui.Center).Children(func() {
			if ui.Checkbox(c, &state.enabled, "").Label(a.S.Request.Enabled).Disabled(i >= len(*rows)).Changed() {
				r.Disabled, t.Dirty = !state.enabled, true
			}
			if a.varTextField(c.Part("form-key"), t, &state.varKey, &r.Key, a.S.Common.Key, a.S.Common.Key, field).Changed() {
				state.syncedKey = r.Key
				t.Dirty = true
			}
			if allowFiles && ui.Choice(c, &r.File, requestFileModes, a.requestFileModeLabel).Shrink(0).Height(rowHeight).Changed() {
				t.Dirty = true
			}
			if allowFiles && r.File {
				a.requestFileField(c, t, &r.Value)
			} else if a.varTextField(c.Part("form-val"), t, &state.varValue, &r.Value, a.S.Common.Value, a.S.Common.Value, field).Changed() {
				state.syncedValue = r.Value
				t.Dirty = true
			}
			ui.Row(c).Width(rowHeight).Shrink(0).Center().Children(func() {
				if i < len(*rows) && ui.Button(c, a.S.Common.Delete).Icon(icons.Trash2).IconOnly().Ghost().
					Size(rowHeight, rowHeight).Clicked() {
					c.After(func() {
						*rows = slices.Delete(*rows, i, i+1)
						s.rows = slices.Delete(s.rows, i, i+1)
						t.Dirty = true
					})
				}
			})
		})
		if i == len(*rows) && !formBlank(*r) {
			newRow := *r
			c.After(func() { *rows = append(*rows, newRow); t.Dirty = true })
		}
	}
}

func (a *App) requestFileField(c ui.C, t *Tab, path *string) {
	height := c.Theme().Metrics.ControlHeight
	ui.Row(c).FillWidth().Grow(1).MinWidth(0).Gap(Space2).Items(ui.Center).Children(func() {
		if ui.TextField(c, path, a.S.Request.FilePath, "").Grow(1).Basis(0).MinWidth(0).Shrink(1).Height(height).Changed() {
			t.Dirty = true
		}
		if ui.Button(c, a.S.Request.Browse).Shrink(0).Height(height).Clicked() {
			c.After(func() {
				paths, err := app.OpenFiles(app.OpenFileOptions{Title: a.S.Request.Browse})
				if err != nil && !errors.Is(err, app.ErrCanceled) {
					a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
				} else if len(paths) > 0 && paths[0] != *path {
					*path, t.Dirty = paths[0], true
				}
			})
		}
	})
}

func (a *App) requestAuthTypeLabel(kind model.AuthType) string {
	s := &a.S.Request
	switch kind {
	case model.AuthInherit:
		return s.AuthInherit
	case model.AuthBearer:
		return s.Bearer
	case model.AuthBasic:
		return s.Basic
	case model.AuthAPIKey:
		return s.APIKey
	case model.AuthDigest:
		return s.Digest
	case "", model.AuthNone:
		return s.None
	default:
		return s.AuthUnsupported
	}
}

func (a *App) requestAPIKeyInLabel(in model.APIKeyIn) string {
	if in == model.APIKeyInQuery {
		return a.S.Request.InQuery
	}
	return a.S.Request.InHeader
}

func (a *App) requestAuthSection(c ui.C, t *Tab) {
	s := &a.requestTab(t).auth
	if a.authEditor(c, &t.Request.Auth, s, true, false) {
		t.Dirty = true
	}
	if t.Request.Auth.Type == model.AuthInherit {
		col, _ := a.Svc.Collections.Get(t.CollectionID)
		a.authPreview(c, s, col, t.Request.ID)
	}
}

// Split the raw URL before parsing its query: url.Parse rejects variable hosts
// such as https://{{host}}. The path and fragment retain their exact spelling.
func requestURLParts(raw string) (base, query, fragment string) {
	base, fragment, hasFragment := strings.Cut(raw, "#")
	if hasFragment {
		fragment = "#" + fragment
	}
	base, query, _ = strings.Cut(base, "?")
	return base, query, fragment
}

func requestParamsFromURL(req *model.Request) {
	_, query, _ := requestURLParts(req.URL)
	var rows []model.KV
	used := make([]bool, len(req.Params))
	for part := range strings.SplitSeq(query, "&") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		key, err := url.QueryUnescape(key)
		if err != nil {
			return
		} // Keep rows while an escape is still being typed.
		value, err = url.QueryUnescape(value)
		if err != nil {
			return
		}
		row := model.KV{Key: key, Value: value}
		for i, old := range req.Params {
			if !used[i] && !old.Disabled && old.Key == key {
				row.Description, used[i] = old.Description, true
				break
			}
		}
		rows = append(rows, row)
	}
	for _, row := range req.Params {
		if row.Disabled || row.Key == "" {
			rows = append(rows, row)
		}
	}
	req.Params = rows
}

func requestQueryEscape(value string) string {
	// Escape literal text, but leave whole variable tokens byte-for-byte intact.
	var out strings.Builder
	for {
		start := strings.Index(value, "{{")
		if start < 0 {
			out.WriteString(url.QueryEscape(value))
			break
		}
		end := strings.Index(value[start+2:], "}}")
		if end < 0 {
			out.WriteString(url.QueryEscape(value))
			break
		}
		end += start + 4
		out.WriteString(url.QueryEscape(value[:start]))
		out.WriteString(value[start:end])
		value = value[end:]
	}
	return out.String()
}

func requestURLFromParams(req *model.Request) {
	base, _, fragment := requestURLParts(req.URL)
	var query strings.Builder
	for _, row := range req.Params {
		if row.Disabled || row.Key == "" {
			continue
		}
		if query.Len() > 0 {
			query.WriteByte('&')
		}
		query.WriteString(requestQueryEscape(row.Key))
		query.WriteByte('=')
		query.WriteString(requestQueryEscape(row.Value))
	}
	if query.Len() > 0 {
		base += "?" + query.String()
	}
	req.URL = base + fragment
}

func (a *App) tryImportPastedCurl(t *Tab, s *requestTabState) bool {
	pasted := t.Request.URL
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(s.url)), "curl") || importer.Detect(pasted) != importer.KindCurl {
		return false
	}
	// The single-line editor folds line continuations before exposing the edit.
	if raw, err := readClipboardText(); err == nil && raw != pasted && text.SingleLine(raw) == pasted {
		pasted = raw
	}
	if cleaned, ok := importer.ExtractCurl(pasted); ok {
		pasted = cleaned
	}
	if _, err := importer.Curl(pasted); err != nil {
		return false
	}
	t.Request.URL = s.url
	a.openImportCurl(pasted)
	return true
}

// requestMethodTriggerWidth fits the longest method name beside its chevron.
// A fixed width clips OPTIONS under the arrow.
func requestMethodTriggerWidth(c ui.C) float32 {
	theme := c.Theme()
	var widest float32
	for _, method := range model.Methods {
		widest = max(widest, c.Canvas().TextWidthWeight(string(method), theme.Metrics.FontSizeM, gfx.WeightSemibold))
	}
	return max(Space6*4, widest+3*Space2+compactIconSize)
}

// methodMenuFill is the open list's surface: a step off the page, never the
// stark popover white.
func methodMenuFill(theme *ui.Theme) ui.Color {
	return theme.Popover.Mix(theme.Muted, 0.72)
}

func (a *App) requestMethodSelect(c ui.C, t *Tab, controlHeight float32) gfx.ID {
	method := ui.SelectBase(c, &t.Request.Method, model.Methods, requestMethodLabel).Label(a.S.Request.Method).
		Width(requestMethodTriggerWidth(c)).Height(controlHeight).Shrink(0)
	_, open := method.Popup()
	method.Draw(func(d *ui.DrawContext) { a.paintMethodTrigger(d, t.Request.Method, open) })
	if popup, ok := method.Popup(); ok {
		current := t.Request.Method
		popup.Draw(func(d *ui.DrawContext) { a.paintMethodMenu(d, method, current) })
	}
	if method.Changed() {
		t.Dirty = true
	}
	return method.N().ID
}

func (a *App) paintMethodTrigger(d *ui.DrawContext, method model.Method, open bool) {
	theme := d.Theme
	color := a.palette.MethodColor(method)
	chevron, arrowColor := icons.ChevronDown, theme.MutedForeground
	if open {
		chevron = icons.ChevronUp
	}
	if open || d.State.Hovered || d.State.Pressed {
		arrowColor = color
		bounds := d.Rect.Inset(gfx.Insets{Top: Space1 / 2, Bottom: Space1 / 2, Left: Space1 / 2, Right: Space1 / 2})
		d.Canvas.Rounded(bounds, theme.Metrics.RadiusControl-Space1/2, d.Fade(color.WithAlpha(0.10)))
	}
	icon := compactIconSize - 2
	arrowX := d.Rect.Right() - Space2 - icon
	textX := d.Rect.X + Space2
	d.Canvas.Label(string(method), gfx.Rect{
		X: textX, Y: d.Rect.Y, Width: arrowX - Space1 - textX, Height: d.Rect.Height,
	}, gfx.TextStyle{Size: theme.Metrics.FontSizeM, Weight: gfx.WeightSemibold, Color: d.Fade(color)})
	d.Canvas.DrawIcon(chevron, gfx.Rect{
		X: arrowX, Y: d.Rect.Y + (d.Rect.Height-icon)/2, Width: icon, Height: icon,
	}, d.Fade(arrowColor))
}

func (a *App) paintMethodMenu(d *ui.DrawContext, method ui.Box, current model.Method) {
	// The option list's hit lives on the select overlay. Paint there too, or the
	// page underneath (the parameter table) covers the menu.
	d.Canvas.PushLayer(d.Frame.WidgetLayer() + 1)
	defer d.Canvas.PopLayer()
	theme := d.Theme
	radius := theme.Metrics.RadiusSurface
	d.Canvas.Elevate(d.Rect, radius, gfx.ShadowSM)
	d.Canvas.RoundedBorder(d.Rect, radius, 1, d.Fade(theme.Border), d.Fade(methodMenuFill(theme)))
	for i, item := range model.Methods {
		row := method.Part(i)
		if row.Width <= 0 || row.Height <= 0 {
			continue
		}
		a.paintMethodOption(d, row, item, item == current)
	}
}

func (a *App) paintMethodOption(d *ui.DrawContext, row gfx.Rect, method model.Method, selected bool) {
	theme := d.Theme
	color := a.palette.MethodColor(method)
	hot := methodOptionHot(d, row, string(method))
	pill := row.Inset(gfx.Insets{Left: Space1, Right: Space1, Top: 1, Bottom: 1})
	switch {
	case selected && hot:
		d.Canvas.Rounded(pill, theme.Metrics.RadiusControl, d.Fade(color.WithAlpha(0.18)))
	case selected:
		d.Canvas.Rounded(pill, theme.Metrics.RadiusControl, d.Fade(color.WithAlpha(0.12)))
	case hot:
		d.Canvas.Rounded(pill, theme.Metrics.RadiusControl, d.Fade(theme.Hover))
	}
	weight := gfx.WeightSemibold
	check := compactIconSize - 2
	d.Canvas.Label(string(method), gfx.Rect{
		X: pill.X + Space2, Y: pill.Y, Width: pill.Width - Space2*2 - check - Space1, Height: pill.Height,
	}, gfx.TextStyle{Size: theme.Metrics.FontSizeM, Weight: weight, Color: d.Fade(color)})
	if selected {
		d.Canvas.DrawIcon(icons.Check, gfx.Rect{
			X: pill.Right() - Space2 - check, Y: pill.Y + (pill.Height-check)/2, Width: check, Height: check,
		}, d.Fade(color))
	}
}

// methodOptionHot reports whether the pointer or the keyboard is on this row.
// The select owns the option hits; they are declared before the panel is painted.
func methodOptionHot(d *ui.DrawContext, row gfx.Rect, label string) bool {
	hot, focus := d.Canvas.Hovered(), d.Canvas.FocusVisible()
	if hot.IsZero() && focus.IsZero() {
		return false
	}
	hits := d.Canvas.Hits()
	for i := len(hits) - 1; i >= 0; i-- {
		hit := hits[i]
		if hit.Role != gfx.RoleOption || hit.Label != label || hit.Bounds.Y < row.Y || hit.Bounds.Y >= row.Bottom() {
			continue
		}
		return hit.ID == hot || hit.ID == focus
	}
	return false
}

func (a *App) requestURLBar(c ui.C, t *Tab, s *requestTabState, pastedCurl bool) {
	theme, labels := c.Theme(), &a.S.Request
	controlHeight := max(theme.Metrics.ControlHeight, 2*Space4)
	height := controlHeight + Space1
	actionWidth := max(Space6*4, c.Canvas().TextWidthWeight(labels.Cancel, theme.Metrics.FontSizeM, gfx.WeightMedium)+3*Space4)
	if t.isSSE() {
		actionWidth = max(actionWidth, c.Canvas().TextWidthWeight(a.S.Response.SSEDisconnect, theme.Metrics.FontSizeM, gfx.WeightMedium)+3*Space4)
	}
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		var methodID gfx.ID
		ui.Row(c.Key("address-bar")).Basis(0).Grow(1).MinWidth(0).Height(height).PadX(Space1).Items(ui.Center).
			Radius(theme.Metrics.RadiusControl).Background(theme.Muted).Border(1, theme.Border).DrawOver(func(d *ui.DrawContext) {
			focused := d.Canvas.Focused()
			if !focused.IsZero() && (focused == s.urlField.id || focused == methodID) {
				d.Canvas.RoundedOutline(d.Rect, d.Theme.Metrics.RadiusControl, 2, d.Theme.Ring)
			}
		}).Children(func() {
			methodID = a.requestMethodSelect(c, t, controlHeight)
			ui.Divider(c).Vertical().Height(controlHeight - Space4)
			field := a.varTextField(c.Part("url"), t, &s.urlField, &t.Request.URL, labels.URL, "https://", varFieldStyle{
				mono: true, placeholderColor: a.palette.Placeholder,
				height:   controlHeight,
				padX:     Space3,
				radius:   theme.Metrics.RadiusControl,
				bgColor:  theme.Muted,
				minWidth: Space6 * 4,
				grow:     1,
			})
			if field.Changed() && !pastedCurl {
				if !a.tryImportPastedCurl(t, s) {
					t.Dirty = true
					requestParamsFromURL(&t.Request)
					s.url = t.Request.URL
				}
			}
			if field.Submitted() && !t.Sending && !s.graphQLError {
				a.Send(t)
			}
		})
		if t.Sending {
			caption := labels.Cancel
			streaming := t.isSSE() || (t.sse != nil && t.sse.status != 0)
			if streaming {
				caption = a.S.Response.SSEDisconnect
			}
			var stop ui.Box
			if streaming {
				stop = ui.Button(c, caption).Icon(icons.X).Width(actionWidth).Height(height).Radius(theme.Metrics.RadiusControl).Shrink(0).Destructive()
			} else {
				stop = controlFeedback(ui.ButtonBase(c, caption).Width(actionWidth).Height(height).Justify(ui.Center).Shrink(0).PadX(Space2).Gap(Space1).
					Items(ui.Center).Radius(theme.Metrics.RadiusControl).Background(theme.Accent), theme)
				stop.Tooltip(labels.Sending + " " + caption).Children(func() {
					ui.Spinner(c).Size(compactIconSize, compactIconSize).Shrink(0)
					ui.Text(c, caption).Color(theme.AccentForeground).Weight(gfx.WeightMedium)
				})
			}
			if stop.Clicked() {
				a.Cancel(t)
			}
		} else if ui.Button(c, labels.Send).Icon(icons.Send).Width(actionWidth).Height(height).Shrink(0).Disabled(s.graphQLError).Clicked() {
			a.Send(t)
		}
		caption, glyph := labels.Save, icons.Save
		if successPulse(c.Key("save"), &s.saved) && !t.Dirty {
			caption, glyph = labels.Saved, icons.Check
		}
		save := ui.Button(c, caption).Label(labels.Save).Icon(glyph).Outline().Shadow(gfx.ShadowNone).Width(Space6 * 4).Height(height).Radius(theme.Metrics.RadiusControl).Shrink(0).Tooltip(labels.Save)
		if c.Bounds().Width-a.sideSplit.Pos-RailWidth < Space6*27 {
			save.IconOnly().Width(height)
		}
		if save.Clicked() {
			c.After(func() { a.RequestSave(t) })
		}
	})
}

func (a *App) requestSectionTabs(c ui.C, t *Tab, s *requestTabState) {
	ui.Row(c).FillWidth().Height(c.Theme().Metrics.ControlHeight + Space1).Shrink(0).Items(ui.Center).Children(func() {
		ui.Scroll(c).Grow(1).MinWidth(0).FillHeight().Sideways().Children(func() {
			a.requestSectionTabList(c, t, s)
		})
	})
}

func (a *App) requestSectionTabList(c ui.C, t *Tab, s *requestTabState) {
	theme, canvas := c.Theme(), c.Canvas()
	sections := requestSections
	if t.isSSE() {
		sections = []requestSection{requestParams, requestHeaders, requestBody, requestSettings}
		if !slices.Contains(sections, s.section) {
			s.section = requestParams
		}
	}
	counts := make([]int, len(sections))
	widths := make([]float32, len(sections))
	var tabWidth, total float32
	for i, section := range sections {
		count := 0
		var rows []model.KV
		switch section {
		case requestParams:
			rows = t.Request.Params
		case requestHeaders:
			rows = t.Request.Headers
		case requestBody:
			if t.Request.Body.Mode == model.BodyURLEncoded {
				rows = t.Request.Body.URLEncoded
			}
			if t.Request.Body.Mode == model.BodyFormData {
				for _, row := range t.Request.Body.Form {
					if !row.Disabled && row.Key != "" {
						count++
					}
				}
			}
		}
		for _, row := range rows {
			if !row.Disabled && row.Key != "" {
				count++
			}
		}
		if section == requestHeaders && !isWebSocket(t.Request) {
			count += len(requestDefaultHeaders(&t.Request))
		}
		counts[i] = count
		width := canvas.TextWidthWeight(a.requestSectionLabel(section), theme.Metrics.FontSizeM, gfx.WeightBold)
		if count > 0 {
			width += canvas.TextWidth(strconv.Itoa(count), theme.Metrics.FontSizeS) + 2*Space1
		}
		widths[i] = width + 2*Space1
		total += widths[i]
		tabWidth = max(tabWidth, widths[i])
	}
	// Preserve equal tabs where possible. On narrow panes give long translated
	// captions the room that short captions would otherwise leave unused.
	available := a.editorWidth(c) - float32(len(sections)-1)*Space1
	compact := tabWidth*float32(len(sections)) > available
	extra := max(0, available-total) / float32(len(sections))
	ui.Row(c).Grow(1).MinWidth(0).FillHeight().Items(ui.Center).Gap(Space1).FocusGroup(ui.FocusHorizontal).Children(func() {
		for i, section := range sections {
			label := a.requestSectionLabel(section)
			if t.isSSE() && section == requestSettings {
				label = a.S.Response.SSESettings
			}
			caption := &s.captions[section]
			if caption.label != label || caption.count != counts[i] {
				caption.label, caption.count, caption.accessible = label, counts[i], label
				if counts[i] > 0 {
					caption.countLabel = strconv.Itoa(counts[i])
					caption.accessible += " " + caption.countLabel
				}
			}
			fg := theme.MutedForeground
			if s.section == section {
				fg = theme.AccentForeground
			}
			width := tabWidth
			if compact {
				width = widths[i] + extra
			}
			tab := ui.TabBase(c.KeyInt(int(section)), &s.section, section, caption.accessible).
				Width(width).Shrink(0).Height(theme.Metrics.ControlHeight + Space1).PadX(Space1).Gap(Space1).
				Items(ui.Center).Justify(ui.Center)
			controlFeedback(tab, theme)
			tab.Radius(theme.Metrics.RadiusControl)
			tab.Children(func() {
				title := ui.Text(c, label).Color(fg).FontSize(theme.Metrics.FontSizeM)
				if s.section == section {
					title.Bold()
				}
				if counts[i] > 0 {
					ui.Text(c, caption.countLabel).Muted().Background(theme.Muted).FontSize(theme.Metrics.FontSizeS).
						PadX(Space1 / 2).Radius(theme.Metrics.RadiusControl / 2)
				}
				if s.section == section {
					ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Height(Space1 / 2).Background(theme.Primary)
				}
			})
		}
	})
}

func requestDefaultHeaders(req *model.Request) []model.KV {
	var defaults []model.KV
	has := func(key string) bool {
		return slices.ContainsFunc(req.Headers, func(row model.KV) bool {
			return !row.Disabled && strings.EqualFold(row.Key, key)
		})
	}
	if !has("User-Agent") {
		defaults = append(defaults, model.KV{Key: "User-Agent", Value: "apix/" + update.Current, Disabled: req.OmitsHeader("User-Agent")})
	}
	if req.Method != model.MethodHead && !has("Accept-Encoding") && !has("Range") {
		defaults = append(defaults, model.KV{Key: "Accept-Encoding", Value: "gzip", Disabled: req.OmitsHeader("Accept-Encoding")})
	}
	contentType := ""
	switch req.Body.Mode {
	case model.BodyJSON:
		contentType = "application/json"
	case model.BodyRaw:
		contentType = req.Body.ContentType
		if contentType == "" {
			contentType = "text/plain"
		}
	case model.BodyFormData:
		contentType = "multipart/form-data"
	case model.BodyURLEncoded:
		contentType = "application/x-www-form-urlencoded"
	case model.BodyBinary:
		contentType = "application/octet-stream"
	}
	if contentType != "" && !has("Content-Type") {
		defaults = append(defaults, model.KV{Key: "Content-Type", Value: contentType, Disabled: req.OmitsHeader("Content-Type")})
	}
	return defaults
}

func (a *App) requestDefaultHeadersButton(c ui.C, state *kvTableState) {
	if len(state.defaults) == 0 {
		return
	}
	label, icon := a.S.Request.ShowDefaultHeaders, icons.Eye
	if state.defaultOpen {
		label, icon = a.S.Request.HideDefaultHeaders, icons.EyeOff
	}
	if ui.Button(c, label).Icon(icon).IconOnly().Ghost().Size(c.Theme().Metrics.ControlHeight, c.Theme().Metrics.ControlHeight).
		Tooltip(label).Shrink(0).Clicked() {
		state.defaultOpen = !state.defaultOpen
	}
}

var requestToggles = []model.Toggle{model.ToggleInherit, model.ToggleOn, model.ToggleOff}

func (a *App) requestToggleLabel(toggle model.Toggle) string {
	switch toggle {
	case model.ToggleOn:
		return a.S.Request.On
	case model.ToggleOff:
		return a.S.Request.Off
	default:
		return a.S.Request.Inherit
	}
}

func (a *App) requestSettingsSection(c ui.C, t *Tab, s *requestTabState) {
	labels, options := &a.S.Request, &t.Request.Options
	inherited := (model.RequestOptions{}).Resolve(a.Svc.Settings.Get())
	placeholder := strconv.Itoa(inherited.TimeoutMs)
	if inherited.TimeoutMs == model.NoTimeout {
		placeholder = a.S.Settings.NoTimeout
	}
	ui.Column(c).FillWidth().MaxWidth(Space6 * 23).Gap(Space3).PadRight(Space2).Children(func() {
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			a.requestConnectionHeading(c, t)
			a.requestNumberField(c.Key("timeout"), t, labels.Timeout, placeholder, &s.timeout, &options.TimeoutMs, 9223372036854, true)
			ui.Wrap(c, labels.TimeoutHelp).Muted().FillWidth()
			a.requestSettingToggle(c, t, labels.FollowRedirects, &options.FollowRedirects)
			s.httpVersion = options.HTTPVersion.Effective()
			ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(c, labels.HTTPVersion).Grow(1)
				versions := []model.HTTPVersion{model.HTTPVersionAuto, model.HTTPVersion11, model.HTTPVersion2}
				if ui.Choice(c, &s.httpVersion, versions, func(v model.HTTPVersion) string {
					switch v {
					case model.HTTPVersion11:
						return labels.HTTPVersion11
					case model.HTTPVersion2:
						return labels.HTTPVersion2
					default:
						return labels.HTTPVersionAuto
					}
				}).Label(labels.HTTPVersion).Changed() {
					options.HTTPVersion, t.Dirty = s.httpVersion, true
				}
			})
			if s.httpVersion == model.HTTPVersion2 {
				ui.Wrap(c, labels.HTTPVersion2Help).Muted().FillWidth()
			}
		})
		ui.Divider(c)
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			ui.Text(c, labels.SecurityGroup).Bold()
			a.requestSettingToggle(c, t, labels.VerifyTLS, &options.VerifyTLS)
		})
		ui.Divider(c)
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			ui.Text(c, a.S.Response.Title).Bold()
			a.requestNumberField(c.Key("response-display"), t, labels.ResponseDisplayKB, strconv.Itoa(responseDisplayKB(inherited.ResponseDisplayKB)), &s.responseDisplay, &options.ResponseDisplayKB, uint64(maxResponseDisplayKB), false)
			a.requestNumberField(c.Key("response-download"), t, labels.ResponseDownloadMB, responseDownloadPlaceholder(inherited.ResponseDownloadMB), &s.responseDownload, &options.ResponseDownloadMB, maxResponseDownloadMB, true)
			ui.Wrap(c, labels.ResponseLimitsHelp).Muted().FillWidth()
		})
		ui.Divider(c)
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			ui.Text(c, labels.CookiesGroup).Bold()
			a.requestCookieControls(c)
		})
		ui.Divider(c)
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			ui.Text(c, labels.CaptureGroup).Bold()
			a.requestSettingToggle(c, t, labels.CaptureNetlog, &options.CaptureNetlog)
			ui.Wrap(c, labels.CaptureNetlogHelp).Muted().FillWidth()
			a.requestSettingToggle(c, t, labels.CaptureHistory, &options.CaptureHistory)
			ui.Wrap(c, labels.CaptureHistoryHelp).Muted().FillWidth()
		})
		a.requestProxyControls(c, t)
	})
}

const (
	maxResponseDisplayKB  = int(^uint(0)>>1) / 1024
	maxResponseDownloadMB = (1<<63 - 1) >> 20
)

func responseDownloadPlaceholder(limit int) string {
	if limit == -1 {
		return "0"
	}
	if limit == 0 {
		limit = requestservice.DefaultMaxBodyBytes >> 20
	}
	return strconv.Itoa(limit)
}

type requestNumberSetting struct {
	text  string
	value int
}

func (a *App) requestNumberField(c ui.C, t *Tab, label, placeholder string, state *requestNumberSetting, value *int, maxValue uint64, zeroUnlimited bool) {
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, label).Grow(1)
		if next, changed := state.input(c, label, placeholder, *value, maxValue, zeroUnlimited); changed {
			*value, t.Dirty = next, true
		}
	})
}

func (state *requestNumberSetting) input(c ui.C, label, placeholder string, value int, maxValue uint64, zeroUnlimited bool) (int, bool) {
	if state.value != value {
		state.value, state.text = value, ""
		if value > 0 {
			state.text = strconv.Itoa(value)
		} else if value < 0 && zeroUnlimited {
			state.text = "0"
		}
	}
	if !ui.TextField(c, &state.text, label, placeholder).Width(Space6 * 8).Changed() {
		return value, false
	}
	input := strings.TrimSpace(state.text)
	if input == "" {
		return 0, value != 0
	}
	next, err := strconv.Atoi(input)
	if err != nil || next < 0 || uint64(next) > maxValue || next == 0 && !zeroUnlimited {
		return value, false
	}
	if next == 0 {
		next = -1
	}
	return next, value != next
}

func (a *App) requestSettingToggle(c ui.C, t *Tab, label string, value *model.Toggle) {
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, label).Grow(1)
		if ui.Choice(c, value, requestToggles, a.requestToggleLabel).Label(label).Changed() {
			t.Dirty = true
		}
	})
}

// This is declared with the editor, and uses completed sends from the shell.
// Visiting another request tab still finishes any pending download.
func (a *App) requestDownloads(c ui.C) {
	for _, tab := range a.tabs {
		state := a.request.tabs[tab.ID]
		if state == nil {
			continue
		}
		if state.downloadJob != nil {
			if tab.job != state.downloadJob {
				state.downloadJob = nil
			} else if !tab.Sending {
				state.downloadJob = nil
				if tab.Response != nil && tab.Response.Truncated {
					a.Toast(a.S.Common.Error, a.S.Request.DownloadTruncated, ui.ToastError)
				} else if tab.Response != nil && tab.Err == "" {
					if state.downloadPath != "" {
						state.writeJob = &requestDownload{path: state.downloadPath, body: tab.Response.Body}
					} else {
						opts := requestDownloadSaveOptions(a.S.Response.Download, a.S.Request.DownloadName, a.S.Request.DownloadAllFiles, tab.Response, tab.Request.URL)
						state.pickJob = &requestDownloadPick{options: opts, body: tab.Response.Body}
					}
				}
			}
		}
		if state.pickJob != nil {
			ui.Effect(c.Part("download-pick"), state.pick, state.pickJob)
			if path, err, ok := state.pick.Take(); ok {
				body := state.pickJob.body
				state.pickJob = nil
				if errors.Is(err, app.ErrCanceled) {
					continue
				}
				if err != nil {
					a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
					continue
				}
				if path != "" {
					state.downloadPath = path
					state.writeJob = &requestDownload{path: path, body: body}
				}
			}
		}
		if state.writeJob != nil {
			ui.Effect(c, state.write, state.writeJob)
			if _, err, ok := state.write.Take(); ok {
				state.writeJob = nil
				if err != nil {
					a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
				}
			}
		}
	}
}

// requestCURL receives an already resolved copy, leaving the stored request
// untouched. Arguments use POSIX shell quoting, including embedded apostrophes.
func requestCURL(req model.Request) string {
	command, _ := requestCURLChecked(req)
	return command
}

func (a *App) copyRequestCURL(t *Tab) {
	command, err := a.requestCURLFor(t)
	if err != nil {
		return
	}
	a.ignoreClipboardCurl(command)
	if err := app.SetClipboardText(command); err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
	}
}

func (a *App) requestCURLFor(t *Tab) (string, error) {
	req := t.Request.Clone()
	cfg, _, err := a.effectiveAuth(t)
	if err != nil {
		return "", a.authFailure(t, true)
	}
	req.Auth = cfg
	col, _ := a.Svc.Collections.Get(t.CollectionID)
	req.Headers = execution.ResolveHeaders(col, req.ID, req.Headers)
	req = execution.ExpandRequest(req, a.Svc.Settings.Get(), a.VarsFor(t))
	if err := auth.Validate(req.Auth); err != nil {
		return "", a.authFailure(t, false)
	}
	command, err := requestCURLChecked(req)
	if err != nil {
		t.Err = a.S.Request.CURLFailed
		a.Toast(a.S.Common.Error, t.Err, ui.ToastError)
		return "", errors.New(t.Err)
	}
	return command, nil
}

func requestCURLChecked(req model.Request) (string, error) {
	base, rawQuery, fragment := requestURLParts(req.URL)
	u := url.URL{RawQuery: rawQuery, ForceQuery: strings.Contains(strings.TrimSuffix(req.URL, fragment), "?")}
	if err := requestservice.MergeQuery(&u, req.Params, req.Auth); err != nil {
		return "", err
	}
	req.URL = base
	if u.RawQuery != "" || u.ForceQuery {
		req.URL += "?" + u.RawQuery
	}
	req.URL += fragment
	headers := make(http.Header)
	for _, row := range req.Headers {
		if !row.Disabled && row.Key != "" {
			headers.Add(row.Key, row.Value)
		}
	}
	if err := auth.ApplyHeaders(headers, req.Auth); err != nil {
		return "", err
	}
	// Digest credentials travel as curl's -u plus --digest; a static
	// Authorization header would be wrong because the exchange is challenge-based.
	digestCredentials := ""
	if req.Auth.Type == model.AuthDigest && headers.Get("Authorization") == "" {
		digestCredentials = req.Auth.Username + ":" + req.Auth.Password
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	var out strings.Builder
	out.WriteString("curl -X ")
	out.WriteString(quote(string(req.Method)))
	if digestCredentials != "" {
		out.WriteString(" --digest -u ")
		out.WriteString(quote(digestCredentials))
	}
	header := func(key, value string) { out.WriteString(" -H "); out.WriteString(quote(key + ": " + value)) }
	hasContentType := false
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		for _, value := range headers[key] {
			if value == "" {
				// curl's semicolon form sends an explicitly empty header.
				out.WriteString(" -H ")
				out.WriteString(quote(key + ";"))
			} else {
				header(key, value)
			}
		}
		hasContentType = hasContentType || strings.EqualFold(key, "Content-Type")
	}
	out.WriteByte(' ')
	out.WriteString(quote(req.URL))
	body := req.Body
	data := func(flag, value string) {
		out.WriteByte(' ')
		out.WriteString(flag)
		out.WriteByte(' ')
		out.WriteString(quote(value))
	}
	switch body.Mode {
	case model.BodyJSON, model.BodyRaw:
		if !hasContentType {
			contentType := body.ContentType
			if body.Mode == model.BodyJSON {
				contentType = "application/json"
			} else if contentType == "" {
				contentType = "text/plain"
			}
			header("Content-Type", contentType)
		}
		data("--data-raw", body.Text)
	case model.BodyBinary:
		if !hasContentType {
			header("Content-Type", "application/octet-stream")
		}
		data("--data-binary", "@"+body.FilePath)
	case model.BodyURLEncoded:
		if !hasContentType {
			header("Content-Type", "application/x-www-form-urlencoded")
		}
		data("--data-raw", requestservice.EncodeForm(body.URLEncoded))
	case model.BodyFormData:
		for _, row := range body.Form {
			if row.Disabled || strings.TrimSpace(row.Key) == "" {
				continue
			}
			if row.File {
				data("--form", row.Key+"=@"+row.Value)
			} else {
				data("--form-string", row.Key+"="+row.Value)
			}
		}
	}
	return out.String(), nil
}
