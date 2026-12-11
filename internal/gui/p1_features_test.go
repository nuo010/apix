package gui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/request"
	"github.com/vivaui/viva/gfx"
)

func TestP1GlobalVariablesUIAndPrecedence(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)

	// Seed a global variable, collection variable, and environment variable with same key.
	if err := h.App.ensureP1().globals.Save([]model.KV{
		{Key: "shared", Value: "from-global"},
		{Key: "onlyGlobal", Value: "g-val"},
	}); err != nil {
		t.Fatal(err)
	}
	col, err := h.Svc.Collections.Create("Demo")
	if err != nil {
		t.Fatal(err)
	}
	col.EnvironmentScope = nil
	col.Variables = []model.KV{
		{Key: "shared", Value: "from-col"},
		{Key: "onlyCol", Value: "c-val"},
	}
	if err := h.Svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	env, err := h.Svc.Environments.Create("Prod")
	if err != nil {
		t.Fatal(err)
	}
	env.Variables = []model.KV{{Key: "shared", Value: "from-env"}}
	if err := h.Svc.Environments.Save(env); err != nil {
		t.Fatal(err)
	}
	settings := h.Svc.Settings.Get()
	settings.ActiveEnvID = env.ID
	_ = h.Svc.Settings.Save(settings)

	h.App.Active().CollectionID = col.ID
	gotVars := h.App.VarsFor(h.App.Active())
	if len(gotVars) < 4 {
		t.Fatalf("expected combined vars, got %+v", gotVars)
	}
	// Verify order: Global < Collection < Environment
	if gotVars[0].Value != "from-global" || gotVars[len(gotVars)-1].Value != "from-env" {
		t.Fatalf("unexpected precedence order: %+v", gotVars)
	}

	// Click Environments on the left rail, then click the Globals row.
	h.click(h.App.S.Shell.Environments)
	h.pump()
	h.click(h.App.S.P1.GlobalsTitle)
	h.pump()
	if !h.shows(h.App.S.P1.GlobalsPrecedence) {
		t.Fatalf("expected Globals editor to render precedence hint")
	}
}

func TestGlobalVariablesAutosaveOnLeavingEditor(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	h.click(h.App.S.Shell.Environments)
	h.click(h.App.S.P1.GlobalsTitle)
	envClickField(h, h.App.S.Common.Key)
	authMust(t, h.D.Type("baseUrl"))
	envClickField(h, h.App.S.Common.Value)
	authMust(t, h.D.Type("https://example.test"))
	h.click(h.App.S.Shell.APIs)
	rows := h.App.ensureP1().globals.List()
	if len(rows) != 1 || rows[0].Key != "baseUrl" || rows[0].Value != "https://example.test" {
		t.Fatalf("global variable was not automatically saved: %+v", rows)
	}
}

func TestP1ScriptVarWriteBackAndNetworkLogAndStats(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test-Resp", "ok")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"token":"fresh-token"}`))
	}))
	defer srv.Close()

	svc := fake.New()
	svc.Requests = request.New()
	env, _ := svc.Environments.Create("Dev")
	env.Variables = []model.KV{{Key: "token", Value: "old-token"}}
	_ = svc.Environments.Save(env)

	settings := svc.Settings.Get()
	settings.ActiveEnvID = env.ID
	settings.PersistScriptVars = true
	_ = svc.Settings.Save(settings)

	h := newHarness(t, svc)
	tab := h.App.Active()
	tab.Request.URL = srv.URL
	tab.Request.TestScript = `
		pm.environment.set("token", pm.response.json().token);
		pm.globals.set("lastCode", String(pm.response.code));
	`
	h.click(h.App.S.Request.Send)
	h.waitFor("send complete", func() bool { return !tab.Sending })

	// Verify script variable write-back persisted to environment and globals.
	updatedEnv, _ := svc.Environments.Get(env.ID)
	if len(updatedEnv.Variables) == 0 || updatedEnv.Variables[0].Value != "fresh-token" {
		t.Fatalf("env write-back failed: %+v", updatedEnv.Variables)
	}
	globalsList := h.App.ensureP1().globals.Enabled()
	if len(globalsList) != 1 || globalsList[0].Key != "lastCode" || globalsList[0].Value != "200" {
		t.Fatalf("globals write-back failed: %+v", globalsList)
	}

	// Verify Network Event Log recorded the send and renders cleanly via History rail.
	events := h.App.ensureP1().netlog.List()
	if len(events) != 1 || events[0].StatusCode != 200 {
		t.Fatalf("netlog events = %+v", events)
	}
	h.click(h.App.S.Shell.History)
	h.pump()
	h.click(h.App.S.P1.HistoryTabNetLog)
	h.pump()
	if !h.shows(h.App.S.P1.NetLogDetail) {
		t.Fatalf("expected network log detail pane to render")
	}

	// Switch to Response Stats Summary tab and verify KPIs & export buttons render.
	h.click(h.App.S.P1.HistoryTabStats)
	h.pump()
	if !h.shows(h.App.S.P1.StatsTitle) || !h.shows(h.App.S.P1.StatsExportJSON) {
		t.Fatalf("expected response stats panel to render")
	}
}

func TestScriptWriteBackKeepsSendStartEnvironment(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	first, _ := svc.Environments.Create("A")
	second, _ := svc.Environments.Create("B")
	settings := svc.Settings.Get()
	settings.ActiveEnvID, settings.PersistScriptVars = first.ID, true
	authMust(t, svc.Settings.Save(settings))
	h := newHarness(t, svc)
	tab := h.App.Active()
	tab.Request.URL = "https://example.test/"
	tab.Request.TestScript = `pm.environment.set("token", "new");`
	h.App.Send(tab)
	settings.ActiveEnvID = second.ID
	authMust(t, svc.Settings.Save(settings))
	requestRepaint(h)
	h.waitFor("script writeback", func() bool { return !tab.Sending })
	first, _ = svc.Environments.Get(first.ID)
	second, _ = svc.Environments.Get(second.ID)
	if len(first.Variables) != 1 || first.Variables[0].Value != "new" || len(second.Variables) != 0 {
		t.Fatalf("first=%v, second=%v", first.Variables, second.Variables)
	}
	tab.Request.TestScript = `pm.environment.set("token", "bad"); throw new Error("stop");`
	h.App.Send(tab)
	requestRepaint(h)
	h.waitFor("failed script", func() bool { return !tab.Sending })
	second, _ = svc.Environments.Get(second.ID)
	if len(second.Variables) != 0 || len(tab.Tests) == 0 {
		t.Fatal("failed script persisted a change or did not report failure")
	}
}

func TestP1SettingsProxyMTLSAndCookieManagerUI(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)

	// Seed a persistent cookie first.
	if err := h.App.ensureP1().cookies.Upsert(model.Cookie{
		Domain: "api.example.com",
		Path:   "/",
		Name:   "sid",
		Value:  "cookie-val",
	}); err != nil {
		t.Fatal(err)
	}

	// Click Settings on the rail, then click Requests section.
	if err := h.D.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.click(h.App.S.Settings.Title)
	h.pump()
	h.click(h.App.S.Settings.Requests)
	h.pump()
	settingsReveal(t, h, h.App.S.P1.PersistScriptVars)
	if !h.shows(h.App.S.P1.PersistScriptVars) {
		t.Fatal("expected script settings to render")
	}
	settingsReveal(t, h, h.App.S.P1.CookiesManager)
	if !h.shows(h.App.S.P1.ProxySection) {
		t.Fatal("expected proxy settings to render")
	}
	settingsReveal(t, h, h.App.S.P1.CertsAdd)
	if !h.shows(h.App.S.P1.CertsSection) {
		t.Fatal("expected certificate settings to render")
	}

	// Click Cookie Manager button to open modal and verify stored cookie is shown.
	settingsReveal(t, h, h.App.S.P1.CookiesManager)
	h.click(h.App.S.P1.CookiesManager)
	h.pump()
	if !h.shows(h.App.S.P1.CookiesManagerTitle) || !h.shows("sid") {
		t.Fatalf("expected Cookie Manager modal to display stored cookie")
	}
	h.click(h.App.S.Settings.Close)
	h.pump()

	// Switch back to APIs workbench, open Request Settings tab, verify per-request proxy override.
	h.click(h.App.S.Shell.APIs)
	h.pump()
	h.click(h.App.S.Request.Settings)
	h.pump()
	bounds := collectionLayoutHit(t, h, h.App.S.Request.Timeout).Bounds
	authMust(t, h.D.Scroll(gfx.ScrollEvent{X: bounds.X + bounds.Width/2, Y: bounds.Y + bounds.Height/2, DeltaY: 500, Precise: true}))
	if !h.shows(h.App.S.P1.RequestProxy) {
		t.Fatalf("expected per-request proxy override field to render")
	}
}

func TestMTLSAddDialogLayoutClean(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Requests)
	s := h.App.S.P1
	settingsReveal(t, h, s.CertsAdd)
	h.click(s.CertsAdd)
	h.pump()
	if !h.shows(s.CertHost) || !h.shows(s.CertPEM) || !h.shows(s.CertKeyPEM) {
		t.Fatal("mTLS add dialog did not open")
	}

	var host, port, cert, key, ca, note gfx.Hit
	for _, hit := range h.D.Snapshot().Hits {
		switch hit.Label {
		case s.CertHost:
			host = hit
		case s.CertPort:
			port = hit
		case s.CertPEM:
			cert = hit
		case s.CertKeyPEM:
			key = hit
		case s.CertCAPEM:
			ca = hit
		case s.CertNote:
			note = hit
		}
	}
	for _, field := range []gfx.Hit{host, port, cert, key, ca, note} {
		if field.ID.IsZero() {
			t.Fatalf("mTLS field %q not found", field.Label)
		}
	}
	if host.Bounds.X+host.Bounds.Width >= port.Bounds.X {
		t.Fatal("host and port fields overlap horizontally")
	}
	var closeHit gfx.Hit
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Layer == host.Layer && hit.Label == "Close dialog" {
			closeHit = hit
			break
		}
	}
	if closeHit.ID.IsZero() {
		t.Fatal("certificate dialog close button not found")
	}
	right := closeHit.Bounds.X + closeHit.Bounds.Width
	for _, field := range []gfx.Hit{host, port, cert, key, ca, note} {
		if end := field.Bounds.X + field.Bounds.Width; end > right+1 {
			t.Errorf("%q extends to x=%g beyond the dialog's content edge x=%g", field.Label, end, right)
		}
	}
	h.click(h.App.S.Settings.Cancel)
	if h.App.ensureP1().mtlsUI.addOpen {
		t.Fatal("cancel did not close the certificate dialog")
	}
}

func TestP1ProxySaveFeedbackAndIndependentCookieControls(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Language = lang
			authMust(t, svc.Settings.Save(settings))
			h := newHarness(t, svc)
			authMust(t, h.D.Resize(1280, 1600))
			h.click(h.App.S.Settings.Title)
			h.click(h.App.S.Settings.Requests)
			s := h.App.S.P1
			if !settingsShowsWrapped(h, h.App.S.Settings.RequestSaveHint) {
				t.Fatal("missing request save guidance")
			}
			settingsReveal(t, h, s.CookiesPersistent)
			if !h.shows(s.CookiesSection) {
				t.Fatal("missing cookie grouping")
			}
			settingsReveal(t, h, s.CookiesManager)
			manager := collectionLayoutHit(t, h, s.CookiesManager).Bounds
			toggle := collectionLayoutHit(t, h, s.CookiesPersistent).Bounds
			if manager.Y <= toggle.Y+toggle.Height {
				t.Fatal("cookie manager is not separated from the persistence toggle")
			}
			h.click(s.CookiesManager)
			if !h.shows(s.CookiesManagerTitle) {
				t.Fatal("cookie manager is unavailable while persistence is off")
			}
			h.click(h.App.S.Settings.Close)
			settingsReveal(t, h, h.App.S.Settings.Save)
			if !settingsShowsWrapped(h, s.ProxySaved) {
				t.Fatal("missing proxy save state")
			}
			h.typeInto(s.ProxyURL, "http://127.0.0.1:8080")
			h.click(s.CookiesPersistent)
			if !h.Svc.Settings.Get().PersistentCookies || h.Svc.Settings.Get().ProxyURL != "" || !h.shows(s.ProxyUnsaved) {
				t.Fatal("proxy draft was saved implicitly or did not show pending changes")
			}
			h.click(h.App.S.Settings.Save)
			if h.Svc.Settings.Get().ProxyURL != "http://127.0.0.1:8080" || !h.shows(s.ProxySaved) || h.shows(s.ProxyUnsaved) {
				t.Fatal("successful proxy save did not clear the pending status")
			}
			if !collectionLayoutHit(t, h, h.App.S.Settings.Save).Disabled {
				t.Fatal("save remains enabled without changes")
			}
			h.typeInto(s.NoProxy, "localhost")
			h.Svc.Settings = &settingsSaveFailure{Settings: svc.Settings.(*fake.Settings)}
			h.App.Svc.Settings = h.Svc.Settings
			h.click(h.App.S.Settings.Save)
			if h.Svc.Settings.Get().NoProxy != "" || !h.shows(s.ProxyUnsaved) || !h.shows("settings cannot be saved") {
				t.Fatal("failed save lost its draft or falsely claimed success")
			}
		})
	}
}

func TestP1NetworkLogCapturesTransportError(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	svc.Requests = &fake.Requests{
		Fn: func(ctx context.Context, req model.Request) (model.Response, error) {
			return model.Response{Duration: 3 * time.Millisecond, Timeline: []model.Phase{{Kind: model.PhaseWait, Duration: 2 * time.Millisecond}}}, context.DeadlineExceeded
		},
	}
	h := newHarness(t, svc)
	tab := h.App.Active()
	tab.Request.URL = "https://timeout.test/api"
	h.click(h.App.S.Request.Send)
	h.waitFor("failed send", func() bool { return !tab.Sending })

	events := h.App.ensureP1().netlog.List()
	if len(events) != 1 || events[0].ErrorCategory != "timeout" || events[0].Duration != 3*time.Millisecond || len(events[0].Timeline) != 1 || events[0].Timeline[0].Kind != model.PhaseWait || tab.Response != nil {
		t.Fatalf("expected timeout error event in netlog, got %+v", events)
	}
}
