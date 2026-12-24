// Package gui is apix's user interface, written with Viva.
//
// The App owns the window layout and the send pipeline. Every feature lives
// in its own file and owns its own state struct and draw functions:
//
//	request.go      request editor (method, URL, params, headers, body, auth)
//	response.go     response viewer (status, time, size, headers, body)
//	history.go      history sidebar pane
//	collections.go  collections sidebar pane and "save request" dialog
//	env.go          environment selector, editor and Vars()
//	importer.go     import (Postman / curl) button and dialog
//	settings.go     settings button and dialog (theme, language, history limit)
//	tabs.go         request tab bar and OpenRequest
//	scripts.go      pre-request / test script hooks
//
// A feature PR edits its own file(s) and does not change app.go; if it needs
// a new hook from the shell, it says so in its PR description.
package gui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/apix/apix/internal/execution"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/mtls"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/storage"
	"github.com/apix/apix/internal/vars"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type tabKind uint8

const (
	requestTabKind tabKind = iota
	collectionSettingsTabKind
)

// Tab is a request with its latest result, or a collection/folder configuration.
type Tab struct {
	ID       int
	Kind     tabKind
	TargetID string // folder ID for configuration; empty means collection root
	Request  model.Request
	Response *model.Response
	// Err is the transport error of the last send, if any.
	// ErrDetail keeps the original text when Err is a shorter summary.
	Err            string
	ErrDetail      string
	missingURLVars []string
	Sending        bool
	// CollectionID is the collection the request was opened from or saved
	// to; empty for an unsaved request.
	CollectionID string
	// Dirty is set by editors when the request changes after load/save.
	Dirty bool
	// Tests are the results of the last test script run (scripts.go).
	Tests []TestResult

	job             *sendJob
	send            *ui.EffectState[sendResult, sendKey]
	sse             *sseState
	sseURL          string
	failedRedirects *model.Response
	netlogID        string
}

// TestResult is one assertion reported by a test script.
type TestResult struct {
	Name   string
	Passed bool
	Error  string
}

type sendJob struct {
	req           model.Request
	vars          []model.KV
	plan          *execution.Plan
	cookieSession *request.CookieSession
	persistentJar http.CookieJar
	certs         []mtls.CertEntry
	writeBack     bool
	environmentID string
	transfer      *requestTransferMailbox
}

type sendKey struct {
	job    *sendJob
	stream *sseMailbox
}

type sendResult struct {
	job    *sendJob
	result execution.Result
}

// Section is what the left rail selects: the list shown in the sidebar.
type Section int

const (
	SectionAPIs         Section = iota // collections tree, the default
	SectionEnvironments                // environment list and editor
	SectionSettings                    // settings page
)

// Sections lists the rail items in display order.
var Sections = []Section{SectionAPIs, SectionEnvironments, SectionSettings}

// MainPage is what the titlebar navigation selects: the main area's content.
type MainPage int

const (
	PageWorkbench  MainPage = iota // sidebar + request tabs + editor + response
	PageHistory                    // full-width history
	PageSettings                   // retired; settings is a dialog. Kept so later pages stay stable.
	PageMockServer                 // built-in self-hosted mock server
	PageFunctional                 // cross-collection functional tests
	PageLoadStudio                 // scene-based load test studio
	PageGlobalParameters
)

// Pages lists the full-width pages and the workbench. Settings is a dialog,
// not one of these pages.
var Pages = []MainPage{PageWorkbench, PageHistory, PageMockServer, PageFunctional, PageLoadStudio, PageGlobalParameters}

// appWindow is the part of a native window the shell needs for close-to-tray.
type appWindow interface {
	Hide()
	Show()
	Frame() (gfx.Rect, bool)
}

// appTraySwitch adds or removes the system tray icon and reports whether it is
// present. The launch layer owns the native status item behind this callback.
type appTraySwitch func(show bool) bool

// App is the whole application's UI state.
type App struct {
	Svc service.Services
	// S is the active string table; replace it to switch language.
	S                    *i18n.Strings
	theme                ui.Theme
	palette              Palette
	themeMode            string
	fontSize             string
	showRequestInspector bool
	inspectorOverlay     bool
	snippetsState
	varPanelOpen bool
	varPanel     varPanelState
	hiddenRail   model.RailHidden
	themeSynced  bool
	syncedDark   bool
	window       appWindow
	traySwitch   appTraySwitch
	trayActive   bool
	// Platform is the OS the window runs on ("darwin", "windows", "linux");
	// tests set it to check each platform's titlebar.
	Platform string

	tabs   []*Tab
	active int
	nextID int

	// Section is the rail selection, Main the page behind the settings dialog.
	// Feature code may set them (a settings shortcut opens the dialog).
	Section Section
	Main    MainPage

	sideSplit ui.SplitterState
	mainSplit ui.SplitterState
	// windowSize is the frame the last session closed with; it seeds the next
	// window so a resized app stays resized.
	windowSize     gfx.Size
	toasts         []workbenchToast
	nextToast      int
	toastPaintedAt time.Duration

	// Feature state, one struct per feature file.
	request          requestState
	response         responseState
	history          historyState
	collections      collectionsState
	env              envState
	importer         importerState
	settings         settingsState
	titlebar         titlebarState
	menuExport       menuExportState
	tabBarState      tabsState
	session          sessionState
	scripts          scriptsState
	search           searchState
	websocket        websocketState
	grpc             grpcState
	p1               p1State
	mockserver       mockserverState
	functional       functionalState
	loadStudio       loadStudioState
	globalParameters globalParametersState
}

// New builds the App around svc, applying the stored settings.
func New(svc service.Services) *App {
	a := &App{Svc: svc, Platform: runtime.GOOS}
	a.sideSplit = ui.SplitterState{Pos: SidebarWidth}
	a.snippetWrap = true
	a.mainSplit = ui.SplitterState{Ratio: 0.5}
	a.ApplySettings(svc.Settings.Get())
	a.NewTab()
	return a
}

// ApplySettings switches language, theme, and font size to those in s.
// Theme "system" follows the OS appearance (re-read every paint by syncTheme).
func (a *App) ApplySettings(s model.Settings) {
	a.S = i18n.For(i18n.Lang(s.Language))
	a.themeMode = themes.Mode(s.Theme)
	a.fontSize = themes.FontSize(s.FontSize)
	a.showRequestInspector = s.ShowRequestInspector
	a.hiddenRail = s.HiddenRail
	a.ensureVisibleMain()
	a.syncTheme()
	a.syncSystemTray()
}

// Dark reports whether the App currently paints with the dark theme.
func (a *App) Dark() bool {
	switch a.themeMode {
	case "dark":
		return true
	case "system":
		return app.SystemAppearance() == app.AppearanceDark
	}
	return false
}

func (a *App) syncTheme() {
	dark := a.Dark()
	a.syncedDark = dark
	a.themeSynced = true
	theme, palette := themes.Resolve(dark)
	a.theme = themes.ApplyFontSize(theme, a.fontSize)
	a.palette = palette
	if dark {
		app.SetNativeAppearance(app.AppearanceDark)
	} else {
		app.SetNativeAppearance(app.AppearanceLight)
	}
}

// ConfigureSystemTray binds the native window and status-item callback after
// the window opens, then applies the stored tray preference.
func (a *App) ConfigureSystemTray(window appWindow, set appTraySwitch) {
	a.window, a.traySwitch = window, set
	a.syncSystemTray()
}

func (a *App) syncSystemTray() {
	if a.traySwitch == nil {
		a.trayActive = false
		return
	}
	a.trayActive = a.traySwitch(!a.Svc.Settings.Get().HideSystemTrayIcon)
}

// handleCloseRequest keeps the window in the tray only when both a tray icon
// and the stay-in-tray preference are active; every other case closes normally.
func (a *App) handleCloseRequest(allow func()) {
	a.rememberWindowGeometry()
	s := a.Svc.Settings.Get()
	if a.window == nil || !a.trayActive || s.HideSystemTrayIcon || s.QuitOnWindowClose {
		allow()
		return
	}
	a.window.Hide()
}

// rememberWindowGeometry stores the live window size so the next launch opens at
// the same shape. It is read only while the window is going away: sampling the
// frame during a drag would rewrite the session file on every frame.
func (a *App) rememberWindowGeometry() {
	if a.window == nil {
		return
	}
	frame, ok := a.window.Frame()
	if !ok || frame.Width < windowMinWidth || frame.Height < windowMinHeight {
		return
	}
	a.windowSize = gfx.Size{Width: frame.Width, Height: frame.Height}
	a.persistSession()
}

func (a *App) handleWindowClosed() {
	a.rememberWindowGeometry()
	if a.traySwitch == nil {
		return
	}
	a.trayActive = a.traySwitch(false)
}

// Config returns the window configuration for the App's page: a custom
// titlebar the app paints itself (titlebar.go), on every platform.
func (a *App) Config() app.Config {
	page := ui.NewPage(ui.PageConfig{View: a.Page, Theme: &a.theme, ScrollbarSize: scrollbarSize})
	width, height := defaultWindowWidth, defaultWindowHeight
	if a.windowSize.Width >= windowMinWidth && a.windowSize.Height >= windowMinHeight {
		width, height = a.windowSize.Width, a.windowSize.Height
	}
	return ui.Configure(page, a.windowConfig(app.Config{
		OnFileDrop:     a.handleImportFileDrop,
		OnCloseRequest: a.handleCloseRequest,
		OnClosed:       a.handleWindowClosed,
		Title:          a.S.Common.AppName, Width: int(width), Height: int(height), MinWidth: int(windowMinWidth), MinHeight: int(windowMinHeight),
	}))
}

// Active returns the tab being edited.
func (a *App) Active() *Tab { return a.tabs[a.active] }

// Tabs returns the open tabs.
func (a *App) Tabs() []*Tab { return a.tabs }

// NewTab opens an empty request in a new tab and makes it active.
func (a *App) NewTab() *Tab {
	a.nextID++
	t := &Tab{ID: a.nextID, Request: model.NewRequest(storage.NewID())}
	t.send = ui.NewEffectKeyed(a.run)
	a.tabs = append(a.tabs, t)
	a.active = len(a.tabs) - 1
	return t
}

// CloseTab closes tab i, keeping at least one tab open.
func (a *App) CloseTab(i int) {
	if i < 0 || i >= len(a.tabs) {
		return
	}
	delete(a.collections.settings, a.tabs[i].ID)
	a.tabs = append(a.tabs[:i:i], a.tabs[i+1:]...)
	if len(a.tabs) == 0 {
		a.NewTab()
	}
	if a.active >= len(a.tabs) || a.active > i {
		a.active = max(0, a.active-1)
	}
}

// Send starts sending t's request with the current variables. The result
// arrives on a later paint; Cancel stops it.
func (a *App) Send(t *Tab) {
	if t == nil || t.Kind != requestTabKind {
		return
	}
	if t.Request.Method == model.MethodGRPC {
		a.invokeGRPC(t, a.grpcTab(t))
		return
	}
	if isWebSocket(t.Request) {
		s := a.websocketTab(t)
		if s.conn == nil {
			a.websocketConnect(t, s)
		} else {
			a.websocketSend(s)
		}
		return
	}
	col, _ := a.Svc.Collections.Get(t.CollectionID)
	settings := a.Svc.Settings.Get()
	p1 := a.ensureP1()
	plan, err := execution.New(execution.Input{
		Request:    t.Request,
		Collection: col,
		Variables:  a.VarsFor(t),
		Globals:    p1.globals.Enabled(),
		CookieJar:  p1.cookies,
		ModuleDir:  a.p1ModuleDir(),
		Settings:   settings,
	})
	if err != nil {
		a.authFailure(t, true)
		return
	}
	// Preserve immediate feedback and the previous response for script-free
	// invalid auth. Scripts can change auth variables, so those validate in Run.
	if !plan.HasPreScript() && plan.ValidateAuth() != nil {
		a.authFailure(t, false)
		return
	}
	if t.sse != nil {
		t.sse.release()
		if t.sse.status != 0 {
			delete(a.response.views, t.ID)
		}
		t.sse = nil
	}
	jobReq := plan.Request()
	var persistentJar http.CookieJar
	if jobReq.Options.CookieJar == model.ToggleOn {
		persistentJar = p1.cookies
	}
	env, _ := a.activeEnvironment()
	state := a.requestTab(t)
	if state.transfer != nil {
		state.transfer.mailbox.release()
	}
	state.transfer = newRequestTransferState()
	t.job = &sendJob{
		transfer:      state.transfer.mailbox,
		writeBack:     settings.PersistScriptVars,
		environmentID: env.ID,
		req:           jobReq,
		vars:          plan.Variables(),
		plan:          plan,
		cookieSession: a.manualCookieSessionFor(t),
		persistentJar: persistentJar,
		certs:         p1.certs.List(),
	}
	t.Sending, t.Err, t.ErrDetail, t.Response, t.Tests = true, "", "", nil, nil
	t.missingURLVars = nil
	t.failedRedirects = nil
	a.resetScripts(t)
}

// Cancel stops t's request in flight.
func (a *App) Cancel(t *Tab) {
	if t.Request.Method == model.MethodGRPC {
		if state := a.grpc.tabs[t.ID]; state != nil && state.job != nil {
			state.job = nil
			state.err = context.Canceled
		}
		return
	}
	if t.Sending {
		if t.job != nil && t.job.transfer != nil {
			t.job.transfer.release()
		}
		if t.sse != nil {
			t.sse.release()
			t.sse.canceledAt = time.Now()
		}
		t.Sending = false
		t.Err = context.Canceled.Error()
	}
}

// Toast shows a short message.
func (a *App) Toast(title, description string, kind ui.ToastKind) {
	for i := range a.toasts {
		if toast := &a.toasts[i]; toast.title == title && toast.detail == description {
			toast.expires, toast.kind, toast.closing = 0, kind, false
			return
		}
	}
	if len(a.toasts) == components.ToastQueueLimit {
		a.toasts = slices.Delete(a.toasts, 0, 1)
	}
	a.nextToast++
	a.toasts = append(a.toasts, workbenchToast{serial: a.nextToast, title: title, detail: description, kind: kind})
}

func (a *App) run(ctx context.Context, key sendKey) (sendResult, error) {
	ctx = request.WithCookieSession(ctx, key.job.cookieSession)
	ctx = request.WithPersistentCookieJar(ctx, key.job.persistentJar)
	ctx = request.WithClientCerts(ctx, key.job.certs)
	if key.job.transfer != nil {
		ctx = request.WithDownloadObserver(ctx, request.DownloadObserver{
			Confirm: key.job.transfer.confirm, Progress: key.job.transfer.publish,
		})
	}
	if key.stream != nil {
		if sender, ok := a.Svc.Requests.(sseSender); ok {
			adapter := &ssePlanSender{sender: sender, stream: key.stream}
			result := key.job.plan.Run(ctx, adapter)
			if result.Response == nil {
				result.Response = adapter.partial
			}
			return sendResult{job: key.job, result: result}, nil
		}
	}
	return sendResult{job: key.job, result: key.job.plan.Run(ctx, a.Svc.Requests)}, nil
}

// Inspect only the post-script URL that failed validation. A template in a
// draft edited during the send must not change the diagnosis.
func missingURLVariables(r execution.Result) []string {
	if r.SentRequest == nil || r.Stage != execution.StageTransport || r.Err == nil || len(r.FailedRedirects) > 0 ||
		errors.Is(r.Err, context.Canceled) || errors.Is(r.Err, context.DeadlineExceeded) ||
		!strings.Contains(strings.ToLower(r.Err.Error()), "invalid url") {
		return nil
	}
	return vars.Unresolved(r.SentRequest.URL, nil)
}

func friendlyRequestError(s *i18n.Strings, err error) string {
	if errors.Is(err, context.Canceled) {
		return context.Canceled.Error()
	}
	raw := err.Error()
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "url is empty"), strings.Contains(lower, "invalid url"):
		return s.Request.URLRequired
	case strings.Contains(lower, "no such host"),
		strings.Contains(lower, "dial "),
		strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "connection reset"),
		strings.Contains(lower, "i/o timeout"),
		strings.Contains(lower, "network is unreachable"):
		return s.Request.ConnectFailed
	default:
		return raw
	}
}

// declareSends declares each sending tab's effect and applies results.
func (a *App) declareSends(c ui.C) {
	a.pruneResponseViews()
	for _, t := range a.tabs {
		if !t.Sending {
			continue
		}
		tabContext := c.KeyInt(t.ID)
		a.declareRequestTransfer(tabContext, t)
		key := sendKey{job: t.job, stream: a.declareSSE(tabContext, t)}
		ui.Effect(tabContext, t.send, key)
		res, _, ok := t.send.Take()
		if !ok || res.job != t.job {
			continue
		}
		t.Sending = false
		r := res.result
		if t.sse != nil {
			t.sse.finish(r.Err)
			if t.sse.status == 0 {
				t.sse = nil
			} else {
				t.sseURL = t.sse.draftURL
			}
		}
		a.applyScripts(t, r)
		a.applyScriptVarWriteBack(res.job, r)
		entry := model.HistoryEntry{At: time.Now(), Request: r.HistoryRequest, Duration: r.FailedDuration}
		entry.Request.Example = nil
		if r.SentRequest != nil {
			sent := r.SentRequest.Clone()
			sent.Example = nil
			entry.SentRequest = &sent
		}
		entry.OmitCredentials()
		// Identical snapshots add nothing; keep only meaningful differences.
		if entry.SentRequest != nil && bytes.Equal(requestContentJSON(entry.Request), requestContentJSON(*entry.SentRequest)) {
			entry.SentRequest = nil
		}
		if r.Response == nil && (len(r.FailedTimeline) > 0 || r.FailedDuration > 0) {
			entry.Response = &model.HistoryResponse{Timeline: r.FailedTimeline}
		}
		if r.Err != nil {
			raw := r.Err.Error()
			t.Err = friendlyRequestError(a.S, r.Err)
			if t.Err != raw {
				t.ErrDetail = raw
			} else {
				t.ErrDetail = ""
			}
			if missing := missingURLVariables(r); len(missing) > 0 {
				names := strings.Join(missing[:min(2, len(missing))], ", ")
				if len(missing) > 2 {
					names += fmt.Sprintf(" +%d", len(missing)-2)
				}
				t.Err = fmt.Sprintf(a.S.Request.MissingURLVars, names)
				t.ErrDetail = "" // Raw parse errors may include resolved secrets.
				t.missingURLVars = missing
			}
			if len(r.FailedRedirects) != 0 {
				t.failedRedirects = &model.Response{Redirects: r.FailedRedirects}
				t.Err = i18n.ResponseRedirectsFor(a.S.Lang).RequestFailed
				// The redirect panel is the explanation. The raw client error
				// includes the next-hop URL, which can carry credentials.
				t.ErrDetail = ""
			}
			if r.Stage == execution.StageValidation {
				a.authFailure(t, false)
			}
			entry.Error = t.Err
			if res.job.cookieSession != nil && r.TransportStarted {
				entry.Error = a.S.Request.CookieSessionHistoryError
			}
		} else if r.Pre.Err != nil {
			t.Err = a.S.Scripts.PreScriptError
		}
		if r.Response != nil && (r.Err == nil || t.sse != nil) {
			t.Response = r.Response
			entry.StatusCode, entry.Duration = r.Response.StatusCode, r.Response.Duration
			entry.Response = r.Response.HistorySnapshot()
		}
		if !r.TransportStarted {
			continue
		}
		t.netlogID = ""
		if res.job.req.Options.CaptureNetlog != model.ToggleOff {
			t.netlogID = a.recordNetworkEvent(res.job, r)
		}
		if res.job.req.Options.CaptureHistory == model.ToggleOff {
			continue
		}
		if err := a.Svc.History.Add(entry); err != nil {
			a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		}
	}
}

// requestContentJSON compares what the request sends, ignoring identity and
// per-send resolved options so an unchanged request is stored only once.
func requestContentJSON(req model.Request) []byte {
	req.ID = ""
	req.Options = model.RequestOptions{}
	if len(req.Params) == 0 {
		req.Params = nil
	}
	if len(req.Headers) == 0 {
		req.Headers = nil
	}
	if len(req.Body.Form) == 0 {
		req.Body.Form = nil
	}
	if len(req.Body.URLEncoded) == 0 {
		req.Body.URLEncoded = nil
	}
	req.Example = nil
	return mustJSON(req)
}

// Page declares the whole window:
//
//	+----------------------------------------------------------------+
//	| titlebar: window controls, logo, page nav, search, env, user   |  titlebar.go
//	+------+-----------------+---------------------------------------+
//	| rail | sidebar (list)  | main: tabs / request / response       |
//	|      |                 |   or a full-width page                |
//	+------+-----------------+---------------------------------------+
func (a *App) Page(c ui.C) {
	if a.themeMode == "system" && (!a.themeSynced || a.Dark() != a.syncedDark) {
		a.syncTheme()
	}
	a.declareSends(c)
	a.persistSession()
	a.declareWebSockets(c)
	a.declareGRPC(c.Key("grpc"))
	a.declareCollectionRunner(c)
	a.declareMockServer(c)
	a.declareFunctional(c)
	a.declareLoadStudio(c)
	if a.collections.runner.open {
		a.collectionRunnerPage(c)
		return
	}
	height := c.Bounds().Height - TitlebarHeight
	ui.Column(c).Fill().Background(a.palette.Surface).Children(func() {
		a.titlebarStrip(c)
		row := ui.Row(c).FillWidth().Height(max(0, height)).Shrink(0)
		if a.Main == PageWorkbench {
			row.Background(c.Theme().Card)
		}
		row.Children(func() {
			a.studioRail(c)
			switch a.Main {
			case PageHistory:
				ui.Column(c).Grow(1).FillHeight().Children(func() { a.historyPage(c) })
			case PageMockServer:
				a.mockServerPage(c)
			case PageFunctional:
				a.functionalPage(c)
			case PageLoadStudio:
				a.loadStudioPage(c)
			case PageGlobalParameters:
				a.globalParametersPage(c)
			default:
				ui.Column(c).Width(a.sideSplit.Pos).Shrink(0).FillHeight().Background(c.Theme().Card).Children(func() {
					a.sidebar(c)
				})
				ui.Splitter(c, &a.sideSplit).Mins(sidebarMinWidth, sidebarMaxWidth).Label(a.S.Shell.SidebarLabel)
				a.workbench(c)
			}
		})
	})
	a.dialogs(c)
	a.menuExportDialog(c.Key("menu-export"))
	a.searchPalette(c)
	a.paintToasts(c.Key("toasts"))
}

// SelectSection shows section s. Settings opens its dialog and leaves the
// current page in place. The others show the workbench with that list.
func (a *App) SelectSection(s Section) {
	if s == SectionSettings {
		a.openSettings()
		return
	}
	a.Section, a.Main = s, PageWorkbench
}

func (a *App) sectionLabel(s Section) string {
	switch s {
	case SectionEnvironments:
		return a.S.Shell.Environments
	case SectionSettings:
		return a.S.Shell.Settings
	}
	return a.S.Shell.APIs
}

// sidebar shows the selected section's list.
func (a *App) sidebar(c ui.C) {
	ui.Column(c).Fill().Children(func() {
		switch a.Section {
		case SectionEnvironments:
			a.envSidebar(c)
		default:
			a.collectionsPane(c)
		}
	})
}

// workbench is the tab bar over the request editor and the response. While
// the Environments section is selected, the env PR's editor may take the
// whole area instead.
func (a *App) workbench(c ui.C) {
	if a.Section == SectionEnvironments && a.envReady() {
		ui.Column(c).Grow(1).FillHeight().Background(a.palette.Surface).Children(func() { a.envMain(c) })
		return
	}
	ui.Row(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(a.palette.Surface).Children(func() {
			a.tabBar(c)
			t := a.Active()
			if t.Kind == collectionSettingsTabKind {
				// Continue already authorized request downloads while editing settings.
				a.requestDownloads(c.KeyInt(t.ID))
				a.collectionSettingsPane(c.KeyInt(t.ID), t)
				return
			}
			if isWebSocket(t.Request) {
				a.websocketPane(c.KeyInt(t.ID), t)
				return
			}
			if t.Request.Method == model.MethodGRPC {
				a.grpcPane(c.KeyInt(t.ID), t)
				return
			}
			ui.Row(c).FillWidth().Basis(0).Grow(1).MinHeight(0).Background(c.Theme().Card).Children(func() {
				if a.snippetsOpen && a.workbenchPanelsFit(c) {
					a.resizableSnippets(c, t)
					return
				}
				ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(c.Theme().Card).Children(func() { a.httpWorkbench(c, t) })
				if !a.snippetsOpen && !a.varPanelOpen && (a.showRequestInspector || a.inspectorOverlay) && a.workbenchPanelsFit(c) {
					a.studioRequestInspector(c, t)
				}
				if a.workbenchPanelsFit(c) {
					if a.varPanelOpen {
						a.varPanelView(c, t)
					}
				} else {
					a.workbenchPanelDrawers(c, t)
				}
			})
		})
		a.studioRightRail(c)
	})
}

func (a *App) httpWorkbench(c ui.C, t *Tab) {
	request := ui.Column(c).FillWidth().MinWidth(0).Height(a.mainSplit.Pos).Shrink(0)
	request.Background(c.Theme().Card).PadX(Space1).Clip()
	request.Children(func() { a.requestPane(c.KeyInt(t.ID), t) })
	if event, ok := c.Canvas().PointerOn(a.mainSplit.ID); ok && event.Kind == gfx.PointerDown && event.ClickCount == 2 && event.Button == gfx.PointerButtonPrimary {
		a.mainSplit.Ratio = 0.5
	}
	ui.Splitter(c, &a.mainSplit).Mins(180, 180).Label(a.S.Shell.SplitLabel).Tooltip(a.S.Shell.SplitLabel).
		DrawOver(func(d *ui.DrawContext) {
			// Extend the rule through the inner half of the adjacent resize gutters.
			y := d.Rect.Y + (d.Rect.Height-1)/2
			d.Canvas.Fill(gfx.Rect{X: d.Rect.X - Space1, Y: y, Width: Space1, Height: 1}, d.Theme.Border)
			if a.snippetsOpen && a.workbenchPanelsFit(c) {
				d.Canvas.Fill(gfx.Rect{X: d.Rect.X + d.Rect.Width, Y: y, Width: Space1, Height: 1}, d.Theme.Border)
			}
			color := d.Theme.MutedForeground.WithAlpha(0.45)
			if d.State.Hovered || d.State.FocusVisible || a.mainSplit.Dragging() {
				color = d.Theme.Primary
			}
			width := min(Space6+Space3, d.Rect.Width)
			d.Canvas.Rounded(gfx.Rect{X: d.Rect.X + (d.Rect.Width-width)/2, Y: d.Rect.Y + (d.Rect.Height-Space1)/2,
				Width: width, Height: Space1}, gfx.RadiusFull, color)
		})
	response := ui.Column(c).FillWidth().MinWidth(0).Basis(0).Grow(1).MinHeight(0)
	response.Background(c.Theme().Card).PadX(Space1).Children(func() { a.responsePane(c.KeyInt(t.ID), t) })
}

// dialogs declares every feature's modal dialogs; each returns at once when closed.
func (a *App) dialogs(c ui.C) {
	a.collectionsDialogs(c)
	a.envDialog(c)
	a.importDialog(c)
	a.settingsDialog(c)
	a.p1Dialogs(c)
}
