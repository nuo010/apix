package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fmt"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/loadtest"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

type studioAudit struct {
	t *testing.T
	h *harness
	a *App
	s *loadStudioState
	l *i18n.LoadTestPro
}

func newStudioAudit(t *testing.T, svc ...service.Services) *studioAudit {
	t.Helper()
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t, svc...)
	h.click(h.App.S.LoadTestPro.Title)
	h.pump()
	return &studioAudit{t: t, h: h, a: h.App, s: &h.App.loadStudio, l: &h.App.S.LoadTestPro}
}

func (au *studioAudit) paint() {
	au.t.Helper()
	if err := au.h.D.Paint(); err != nil {
		au.t.Fatal(err)
	}
}

func (au *studioAudit) mustShow(text, what string) {
	au.t.Helper()
	if !au.h.shows(text) {
		au.t.Fatalf("%s: label %q not painted", what, text)
	}
}

func (au *studioAudit) showsAny(texts ...string) bool {
	au.t.Helper()
	for _, text := range texts {
		if au.h.shows(text) {
			return true
		}
	}
	return false
}

func (au *studioAudit) hasControl(name string) bool {
	au.t.Helper()
	for _, hit := range au.h.D.Snapshot().Hits {
		if strings.HasPrefix(hit.Label, name) {
			return true
		}
	}
	return false
}

func (au *studioAudit) layout(what string, modal bool) {
	au.t.Helper()
	snap := au.h.D.Snapshot()
	if modal {
		snap = snapshotOnLayer(snap, defaultModalLayer)
	}
	if problems := headless.CheckLayout(snap); len(problems) > 0 {
		au.t.Fatalf("%s: %d layout problems: %+v", what, len(problems), problems[:min(3, len(problems))])
	}
}

// layoutScrolled ignores text that simply scrolls past the window edge, which is
// expected inside the scrollable setup pane; overlap and clipping still fail.
func (au *studioAudit) layoutScrolled(what string) {
	au.t.Helper()
	kept := headless.CheckLayout(au.h.D.Snapshot())[:0:0]
	for _, problem := range headless.CheckLayout(au.h.D.Snapshot()) {
		if problem.Kind == headless.LayoutOffscreen {
			continue
		}
		kept = append(kept, problem)
	}
	if len(kept) > 0 {
		au.t.Fatalf("%s: %d layout problems: %+v", what, len(kept), kept[:min(3, len(kept))])
	}
}

// labelBounds is where the first painted text containing text landed, which is how
// the wide/narrow split of the setup pane gets checked.
func (au *studioAudit) labelBounds(text string) gfx.Rect {
	au.t.Helper()
	for _, l := range au.h.D.Snapshot().Labels {
		if strings.Contains(l.Value, text) {
			return l.Bounds
		}
	}
	au.t.Fatalf("text %q not painted", text)
	return gfx.Rect{}
}

func (au *studioAudit) exactLabelBounds(text string) gfx.Rect {
	au.t.Helper()
	for _, l := range au.h.D.Snapshot().Labels {
		if l.Value == text {
			return l.Bounds
		}
	}
	au.t.Fatalf("exact text %q not painted", text)
	return gfx.Rect{}
}

func (au *studioAudit) countLabel(text string) int {
	au.t.Helper()
	n := 0
	for _, l := range au.h.D.Snapshot().Labels {
		if l.Value == text {
			n++
		}
	}
	return n
}

func (au *studioAudit) scene() *studioScene {
	au.t.Helper()
	if au.s.selected < 0 || au.s.selected >= len(au.s.doc.Scenes) {
		au.t.Fatalf("selected = %d of %d scenes", au.s.selected, len(au.s.doc.Scenes))
	}
	return &au.s.doc.Scenes[au.s.selected]
}

func (au *studioAudit) replaceField(label, value string) {
	au.t.Helper()
	au.h.click(label)
	if err := au.h.D.Key(gfx.KeyHome, 0); err != nil {
		au.t.Fatal(err)
	}
	if err := au.h.D.Key(gfx.KeyEnd, gfx.ModifierShift); err != nil {
		au.t.Fatal(err)
	}
	if err := au.h.D.Type(value); err != nil {
		au.t.Fatal(err)
	}
	au.paint()
}

// clickAtRow clicks the control named name that sits on the same line as the text row.
func (au *studioAudit) clickAtRow(name, rowText string) {
	au.t.Helper()
	var rowY float32 = -1
	snap := au.h.D.Snapshot()
	for _, hit := range snap.Hits {
		if hit.Label == rowText {
			rowY = hit.Bounds.Y
			break
		}
	}
	if rowY < 0 {
		for _, l := range snap.Labels {
			if l.Value == rowText {
				rowY = l.Bounds.Y
				break
			}
		}
	}
	if rowY < 0 {
		au.t.Fatalf("row %q not painted", rowText)
	}
	best, bestGap := gfx.Hit{}, float32(1e9)
	found := false
	for _, hit := range au.h.D.Snapshot().Hits {
		if !strings.HasPrefix(hit.Label, name) {
			continue
		}
		if gap := abs32(hit.Bounds.Y - rowY); gap < bestGap {
			best, bestGap, found = hit, gap, true
		}
	}
	if !found {
		au.t.Fatalf("no %q control on the %q row", name, rowText)
	}
	b := best.Bounds
	if err := au.h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
		au.t.Fatal(err)
	}
	au.paint()
}

func (au *studioAudit) waitRun(limit time.Duration) {
	au.t.Helper()
	deadline := time.Now().Add(limit)
	for au.s.runJob != nil {
		if time.Now().After(deadline) {
			au.t.Fatalf("run did not settle, err=%q", au.s.lastErr)
		}
		select {
		case <-au.h.D.Wakes():
		case <-time.After(10 * time.Millisecond):
		}
		au.paint()
	}
}

func (au *studioAudit) start() {
	au.t.Helper()
	au.h.click(au.l.Start)
	au.paint()
}

// entry, isolation, first-run defaults
func TestLoadStudioFirstRun(t *testing.T) {
	au := newStudioAudit(t)
	if au.a.Main != PageLoadStudio {
		t.Fatalf("Main = %v", au.a.Main)
	}
	scenes := au.s.doc.Scenes
	if len(scenes) != 1 || scenes[0].Users != 10 || scenes[0].DurSec != 60 || scenes[0].Mode != loadtest.ModeFixed {
		t.Fatalf("default scene = %+v", scenes)
	}
	for _, want := range []string{au.l.Title, au.l.Start, au.l.Stop, au.l.Save, au.l.Config, au.l.ReportTab, au.l.Export,
		au.l.StatusIdle, au.l.ThreadMode} {
		au.mustShow(want, "first paint")
	}
	for _, unwanted := range []string{au.l.APIEmpty, au.l.SceneNoAPI} {
		if au.h.shows(unwanted) {
			t.Fatalf("empty-api message %q should not be painted", unwanted)
		}
	}
	if au.h.shows(au.l.NeedAPI) {
		t.Fatal("empty-api readiness warning should stay out of the toolbar")
	}
	if !au.hasControl(au.l.NewScene) {
		t.Fatal("add-scene control missing")
	}
	// one primary action while idle; the rest stays behind menus until it is useful
	for _, resident := range []string{au.l.ExportJSON, au.l.ExportCSV, au.l.DeleteScene} {
		if au.hasControl(resident) {
			t.Fatalf("%q should not sit on the toolbar or the scene row", resident)
		}
	}
	if !au.hasControl(au.l.SceneActions) {
		t.Fatal("scene actions control missing")
	}
	au.h.click(au.l.Export)
	au.paint()
	au.mustShow(au.l.ExportJSON, "export menu")
	au.mustShow(au.l.NoReportHint, "reason the export is unavailable")
	au.s.exportMenu = false
	au.paint()
	au.h.click(au.l.Start)
	au.paint()
	if au.s.runJob != nil {
		t.Fatal("a scene without an api started a run")
	}
	if _, err := os.Stat(filepath.Join(studioHome(t), loadStudioConfigFile)); err == nil {
		t.Fatal("opening the page wrote a config file")
	}
	au.a.Main = PageLoadTest
	au.paint()
	au.mustShow(au.a.S.P3.LoadTestTitle, "legacy page still reachable")
	au.a.Main = PageLoadStudio
	au.paint()
	if au.s.view == "result" {
		t.Fatalf("view = %q", au.s.view)
	}
	// narrow window keeps the page usable
	if err := au.h.D.Resize(760, 620); err != nil {
		t.Fatal(err)
	}
	au.paint()
	au.mustShow(au.l.Start, "narrow window toolbar")
	if err := au.h.D.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	au.paint()
	au.layout("entry", false)
	// wide: the curve sits to the right of the numbers it explains
	load := au.labelBounds(au.l.ThreadMode)
	curve := au.labelBounds(au.l.CurveTitle)
	if curve.X <= load.X {
		t.Fatalf("wide layout stacked the curve: load %+v curve %+v", load, curve)
	}
	if err := au.h.D.Resize(900, 700); err != nil {
		t.Fatal(err)
	}
	au.paint()
	load = au.labelBounds(au.l.ThreadMode)
	curve = au.labelBounds(au.l.CurveTitle)
	if curve.Y <= load.Y {
		t.Fatalf("narrow layout kept the curve beside the load section: load %+v curve %+v", load, curve)
	}
	if err := au.h.D.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	au.paint()
}

func TestLoadStudioSidebarSpansToolbarHeight(t *testing.T) {
	au := newStudioAudit(t)
	sidebarTitle := au.labelBounds(au.l.Title)
	status := au.labelBounds(au.l.StatusIdle)
	if sidebarTitle.Y >= TitlebarHeight+Space6 {
		t.Fatalf("sidebar starts below the toolbar: title %+v status %+v", sidebarTitle, status)
	}
	if status.X < RailWidth+studioSidebarWidth {
		t.Fatalf("toolbar still extends above the sidebar: title %+v status %+v", sidebarTitle, status)
	}
}

func TestLoadStudioToolbarActionsAndStatus(t *testing.T) {
	au := newStudioAudit(t)
	start := au.labelBounds(au.l.Start)
	stop := au.labelBounds(au.l.Stop)
	config := au.exactLabelBounds(au.l.Config)
	save := au.labelBounds(au.l.Save)
	status := au.labelBounds(au.l.StatusIdle)
	if start.X >= stop.X || stop.X >= config.X {
		t.Fatalf("run actions are not on the left: start %+v stop %+v config %+v", start, stop, config)
	}
	if status.X <= save.X {
		t.Fatalf("status is not on the right: save %+v status %+v", save, status)
	}
}

// layout in every state, both themes, both languages
func TestLoadStudioLayoutClean(t *testing.T) {
	states := []struct {
		name  string
		run   func(au *studioAudit)
		modal bool
	}{
		{"empty", func(au *studioAudit) {}, false},
		{"api-expanded", func(au *studioAudit) {
			au.scene().APIs = []studioAPI{{Name: "one", Method: model.MethodPost, URL: "http://127.0.0.1/a",
				Params: []model.KV{{Key: "p", Value: "1"}}, Headers: []model.KV{{Key: "h", Value: "2"}},
				Body: model.Body{Mode: model.BodyJSON, Text: `{"a":1}`}, Auth: model.Auth{Type: model.AuthBearer}}}
			au.s.openAPI = 0
		}, false},
		{"ramp", func(au *studioAudit) { au.scene().Mode = loadtest.ModeRampUp }, false},
		{"spike", func(au *studioAudit) { au.scene().Mode = loadtest.ModeSpike }, false},
		{"picker", func(au *studioAudit) { au.s.pickOpen = true }, true},
		{"export-menu", func(au *studioAudit) { au.s.exportMenu = true }, false},
		{"delete-confirm", func(au *studioAudit) { au.s.confirm, au.s.confirmOpen = 0, true }, true},
		{"invalid", func(au *studioAudit) {
			sc := au.scene()
			sc.Users, sc.DurSec, sc.GraceSec = 0, 0, 0
			sc.Mode = loadtest.ModeSpike
			sc.APIs = []studioAPI{{Name: "one", Method: model.MethodGet, URL: "http://127.0.0.1/a"}}
		}, false},
		{"mixed-scenes", func(au *studioAudit) {
			au.a.addStudioScene()
			au.s.doc.Scenes[0].Name = "空场景"
			au.s.doc.Scenes[1].Name = "带接口的场景"
			au.s.doc.Scenes[1].APIs = []studioAPI{{Name: "查询", Method: model.MethodGet, URL: "http://127.0.0.1/a"}}
			au.s.selected = 1
			au.s.openAPI = 0
		}, false},
		{"finished", func(au *studioAudit) {
			au.scene().APIs = []studioAPI{{Name: "one", Method: model.MethodGet, URL: "http://127.0.0.1/a"}}
			au.scene().Users, au.scene().DurSec, au.scene().GraceSec = 2, 1, 0
			au.a.startLoadStudio()
			au.waitRun(25 * time.Second)
		}, false},
	}
	for _, theme := range []string{"light", "dark"} {
		for _, lang := range []string{"zh", "en"} {
			for _, st := range states {
				name := theme + "/" + lang + "/" + st.name
				t.Run(name, func(t *testing.T) {
					au := newStudioAudit(t)
					settings := au.a.Svc.Settings.Get()
					settings.Theme, settings.Language = theme, lang
					if err := au.a.Svc.Settings.Save(settings); err != nil {
						t.Fatal(err)
					}
					au.a.ApplySettings(settings)
					au.l = &au.a.S.LoadTestPro
					au.paint()
					au.h.click(au.l.Title)
					au.paint()
					st.run(au)
					au.paint()
					if st.modal {
						au.layout(name, true)
					} else {
						au.layoutScrolled(name)
					}
					if st.name == "finished" {
						for tab := range 4 {
							au.s.resultTab = tab
							au.paint()
							if tab == 2 {
								continue // hundreds of sample rows make the pairwise checker quadratic
							}
							au.layout(name+"/tab"+strconv.Itoa(tab), false)
						}
					}
				})
			}
		}
	}
}

// scene create / select / rename / delete / persistence
func TestLoadStudioSceneLifecycle(t *testing.T) {
	au := newStudioAudit(t)
	au.h.click(au.l.NewScene)
	au.paint()
	if len(au.s.doc.Scenes) != 2 || au.s.selected != 1 {
		t.Fatalf("after add: scenes=%d selected=%d", len(au.s.doc.Scenes), au.s.selected)
	}
	au.replaceField(au.l.SceneName, "-edit")
	if !strings.HasSuffix(au.scene().Name, "-edit") {
		t.Fatalf("rename ignored: %q", au.scene().Name)
	}
	first := au.s.doc.Scenes[0].Name
	au.h.click(first)
	au.paint()
	if au.s.selected != 0 {
		t.Fatalf("selected = %d after card click", au.s.selected)
	}
	second := au.s.doc.Scenes[1].Name
	au.h.click(second)
	au.paint()
	au.clickAtRow(au.l.SceneActions, second)
	au.h.click(au.l.DeleteScene)
	au.paint()
	if len(au.s.doc.Scenes) != 2 {
		t.Fatalf("delete ran without confirmation: %d scenes", len(au.s.doc.Scenes))
	}
	au.mustShow(au.l.ConfirmDelete, "confirmation copy")
	au.h.click(au.a.S.Common.Cancel)
	au.paint()
	if len(au.s.doc.Scenes) != 2 || au.s.confirmOpen {
		t.Fatalf("cancel left scenes=%d open=%v", len(au.s.doc.Scenes), au.s.confirmOpen)
	}
	au.clickAtRow(au.l.SceneActions, second)
	au.h.click(au.l.DeleteScene)
	au.paint()
	au.h.click(au.a.S.Common.Delete)
	au.paint()
	if len(au.s.doc.Scenes) != 1 {
		t.Fatalf("delete left %d scenes", len(au.s.doc.Scenes))
	}
	au.scene().APIs = []studioAPI{{Name: "keep", Method: model.MethodGet, URL: "http://127.0.0.1/x"}}
	au.scene().Users = 7
	au.h.click(au.l.Save)
	au.paint()
	doc, err := loadStudioConfig()
	if err != nil || len(doc.Scenes) != 1 || len(doc.Scenes[0].APIs) != 1 || doc.Scenes[0].Users != 7 {
		t.Fatalf("round-trip failed: %+v err=%v", doc, err)
	}
	au2 := &studioAudit{t: t, h: newHarness(t), a: nil, s: nil, l: au.l}
	au2.a = au2.h.App
	au2.s = &au2.h.App.loadStudio
	au2.h.click(au.l.Title)
	au2.h.pump()
	if au2.s.doc.Scenes[0].Users != 7 || au2.scene().Name != au.scene().Name {
		t.Fatalf("reload lost the plan: %+v", au2.s.doc.Scenes)
	}
	// a fresh load keeps the API rows collapsed
	if au2.s.openAPI != -1 {
		t.Fatalf("openAPI = %d on load, want collapsed", au2.s.openAPI)
	}
	au2.layout("reloaded plan", false)
	// the last scene cannot be deleted, and the menu says so
	au2.h.click(au2.l.SceneActions)
	au2.paint()
	au2.h.click(au2.l.DeleteScene)
	au2.paint()
	au2.mustShow(au2.l.KeepOneScene, "delete-last reason")
	if len(au2.s.doc.Scenes) != 1 {
		t.Fatalf("delete-last removed the only scene: %d left", len(au2.s.doc.Scenes))
	}
}

// mode buttons swap description, fields and curve caption
func TestLoadStudioModeFields(t *testing.T) {
	au := newStudioAudit(t)
	cases := []struct {
		button string
		desc   string
		want   []string
		absent []string
	}{
		{au.l.ModeFixed, au.l.ModeDescFixed, []string{au.l.Users}, []string{au.l.RampUp, au.l.StairStep, au.l.SpikeAt}},
		{au.l.ModeRamp, au.l.ModeDescRamp, []string{au.l.RampStart, au.l.RampUp, au.l.UsersTarget}, []string{au.l.StairStep, au.l.SpikeAt}},
		{au.l.ModeStairs, au.l.ModeDescStairs, []string{au.l.StairStart, au.l.StairStep, au.l.StairHold}, []string{au.l.RampUp, au.l.SpikeAt}},
		{au.l.ModeSpike, au.l.ModeDescSpike, []string{au.l.SpikeBase, au.l.SpikeAt, au.l.SpikeLast}, []string{au.l.RampUp, au.l.StairStep}},
	}
	for _, tc := range cases {
		au.h.click(tc.button)
		au.paint()
		au.mustShow(tc.desc, tc.button+" description")
		au.mustShow(au.l.CurveTitle, tc.button+" curve caption")
		au.mustShow(au.l.CurveHint, tc.button+" curve hint")
		au.mustShow(au.l.Grace, tc.button+" grace field")
		for _, label := range tc.want {
			if !au.h.shows(label) {
				t.Errorf("%s: expected field %q missing", tc.button, label)
			}
		}
		for _, label := range tc.absent {
			if au.h.shows(label) {
				t.Errorf("%s: foreign field %q shown", tc.button, label)
			}
		}
	}
	au.h.click(au.l.ModeRamp)
	au.paint()
	if n := au.countLabel(au.l.RampStart); n != 1 {
		t.Fatalf("起始人数 painted %d times in ramp mode", n)
	}
	if au.scene().Mode != loadtest.ModeRampUp {
		t.Fatalf("Mode = %v", au.scene().Mode)
	}
}

// number fields, presets, invalid input
func TestLoadStudioNumbersAndPresets(t *testing.T) {
	au := newStudioAudit(t)
	sc := au.scene()
	au.h.click(au.l.ModeFixed)
	au.paint()
	users := au.exactLabelBounds(au.l.Users)
	grace := au.exactLabelBounds(au.l.Grace)
	if users.Y != grace.Y {
		t.Fatalf("fixed-mode fields are not compact: users %+v grace %+v", users, grace)
	}
	au.replaceField(au.l.Users, "25")
	if sc.Users != 25 {
		t.Fatalf("Users = %d after typing", sc.Users)
	}
	au.replaceField(au.l.Duration, "45")
	if sc.DurSec != 45 {
		t.Fatalf("DurSec = %d after typing", sc.DurSec)
	}
	for _, tc := range []struct {
		button string
		users  int
		dur    int
	}{{au.l.PresetDaily, 5, 30}, {au.l.PresetSmall, 20, 60}, {au.l.PresetPeak, 100, 300}} {
		au.h.click(tc.button)
		au.paint()
		if sc.Users != tc.users || sc.DurSec != tc.dur {
			t.Fatalf("%s preset applied %d/%d, want %d/%d", tc.button, sc.Users, sc.DurSec, tc.users, tc.dur)
		}
		au.mustShow(strconv.Itoa(tc.users), tc.button+" refreshes users field")
		au.mustShow(strconv.Itoa(tc.dur), tc.button+" refreshes duration field")
	}
	au.replaceField(au.l.Users, "abc")
	if sc.Users != 100 {
		t.Fatalf("garbage changed Users to %d", sc.Users)
	}
	// scene rows stay name-only while the preview keeps units and API counts
	sc.APIs = []studioAPI{{Name: "ok", Method: model.MethodGet, URL: "http://127.0.0.1/ok"}}
	au.paint()
	if au.h.shows(fmt.Sprintf(au.l.SummaryFixed, 100, 300, 1)) {
		t.Fatal("scene row still paints its parameter summary")
	}
	au.mustShow(au.l.UnitUsers, "user unit")
	au.mustShow(au.l.UnitSeconds, "second unit")
	if au.countLabel(au.l.SceneNoAPI) != 0 {
		t.Fatal("a scene with an api is still marked as having none")
	}
	// invalid input blocks the run and says so before the click
	au.replaceField(au.l.Users, "0")
	if sc.Users != 0 {
		t.Fatalf("Users = %d after typing 0", sc.Users)
	}
	au.mustShow(au.l.MinUsers, "inline field error")
	au.mustShow(fmt.Sprintf(au.l.InvalidCount, 1), "toolbar readiness")
	au.mustShow(sc.Name, "the invalid scene is named")
	au.h.click(au.l.Start)
	au.paint()
	if au.s.runJob != nil {
		t.Fatal("start ignored the invalid scene")
	}
	au.a.startLoadStudio() // the headless path refuses the same way the dead button does
	if au.s.lastErr == "" || au.s.runJob != nil {
		t.Fatalf("blocked start: err=%q job=%v", au.s.lastErr, au.s.runJob)
	}
	au.paint()
	au.replaceField(au.l.Users, "100")
}

// picker tabs, collection tree, multi-select, cancel
func TestLoadStudioAPIPicker(t *testing.T) {
	svc := fake.New()
	col := model.Collection{Version: model.SchemaVersion, ID: "col-books", Name: "Books"}
	if err := svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	folder, err := svc.Collections.AddFolder(col.ID, "", "Catalog")
	if err != nil {
		t.Fatal(err)
	}
	seeded := model.NewRequest("req-list")
	seeded.Name, seeded.Method, seeded.URL = "list books", model.MethodGet, "http://127.0.0.1/books"
	seeded.Params = []model.KV{{Key: "page", Value: "2"}}
	if _, err := svc.Collections.SaveRequest(col.ID, folder.ID, seeded); err != nil {
		t.Fatal(err)
	}
	bare := model.NewRequest("req-bare")
	bare.Name, bare.Method = "no url", model.MethodGet
	if _, err := svc.Collections.SaveRequest(col.ID, "", bare); err != nil {
		t.Fatal(err)
	}
	if err := svc.History.Add(model.HistoryEntry{ID: "h1", Request: model.Request{Name: "GET /ping", Method: model.MethodGet, URL: "http://127.0.0.1/ping"}}); err != nil {
		t.Fatal(err)
	}
	au := newStudioAudit(t, svc)

	au.h.click(au.l.AddAPI)
	au.paint()
	au.mustShow(au.l.PickTitle, "modal title")
	au.mustShow("Books", "collection root")
	au.mustShow("Catalog", "collection folder")
	au.mustShow("list books", "nested request")
	for _, removed := range []string{au.l.PickHistory, au.l.PickManual} {
		if au.hasControl(removed) {
			t.Fatalf("removed picker source %q is still available", removed)
		}
	}
	if au.h.shows("GET /ping") {
		t.Fatal("history request leaked into the collection tree")
	}
	for name, wantDepth := range map[string]int{"Books": 0, "Catalog": 1, "list books": 2, "no url": 1} {
		found := false
		for _, n := range au.s.pickNodes {
			if n.name == name {
				found = true
				if n.depth != wantDepth {
					t.Errorf("%s depth = %d, want %d", name, n.depth, wantDepth)
				}
			}
		}
		if !found {
			t.Errorf("tree node %q missing", name)
		}
	}
	au.layout("picker/collection", true)
	if !au.s.pickOpen {
		t.Fatal("modal did not open")
	}
	au.mustShow(au.l.PickSelected+": 0", "counter with nothing selected")
	au.h.click("list books")
	au.paint()
	au.mustShow(au.l.PickSelected+": 1", "counter after one row")

	folderRow := -1
	for i, n := range au.s.pickNodes {
		if n.key == "collection/"+col.ID+"/"+folder.ID {
			folderRow = i
		}
	}
	if folderRow < 0 {
		t.Fatal("folder row missing")
	}
	disclosure := au.s.pickTree.DisclosureID(folderRow)
	var disclosureBounds gfx.Rect
	for _, hit := range au.h.D.Snapshot().Hits {
		if hit.ID == disclosure {
			disclosureBounds = hit.Bounds
		}
	}
	if disclosureBounds.Width == 0 {
		t.Fatal("folder disclosure missing")
	}
	clickDisclosure := func() {
		if err := au.h.D.Click(disclosureBounds.X+disclosureBounds.Width/2, disclosureBounds.Y+disclosureBounds.Height/2); err != nil {
			au.t.Fatal(err)
		}
		au.paint()
	}
	clickDisclosure()
	if au.h.shows("list books") {
		t.Fatal("collapsed folder still paints its request")
	}
	au.mustShow(au.l.PickSelected+": 1", "collapsed request stays selected")
	au.h.click("no url")
	au.paint()
	au.mustShow(au.l.PickSelected+": 2", "counter after two rows")
	clickDisclosure()
	au.mustShow("list books", "expanded request")
	au.h.click(au.l.PickAdd + " 2")
	au.paint()
	if au.s.pickOpen {
		t.Fatal("add left the modal open")
	}
	if got := len(au.scene().APIs); got != 2 {
		t.Fatalf("picked %d apis", got)
	}

	au.h.click(au.l.AddAPI)
	au.paint()
	au.h.click(au.l.PickCancel)
	au.paint()
	if au.s.pickOpen {
		t.Fatal("cancel left the modal open")
	}
	if len(au.scene().APIs) != 2 {
		t.Fatalf("cancel changed the scene: %+v", au.scene().APIs)
	}

	au.h.click(au.l.AddAPI)
	au.paint()
	au.h.click(au.l.PickCurrent)
	au.paint()
	if !au.showsAny(au.l.PickEmpty, "GET") {
		t.Error("current-tab tab shows neither a request nor the empty hint")
	}
	au.s.pickOpen = false
	au.paint()

	// the unsendable row survives into the scene, then is dropped at start
	au.scene().APIs = []studioAPI{{Name: "no url", Method: model.MethodGet}}
	au.scene().DurSec = 1
	au.start()
	if au.s.runJob != nil {
		t.Fatal("run started with only a URL-less api")
	}
}

// api row expand / collapse, editing, reorder, delete
func TestLoadStudioAPIRowEditing(t *testing.T) {
	au := newStudioAudit(t)
	sc := au.scene()
	sc.APIs = []studioAPI{
		{Name: "first", Method: model.MethodGet, URL: "http://127.0.0.1/one"},
		{Name: "second", Method: model.MethodPost, URL: "http://127.0.0.1/two"},
	}
	au.s.openAPI = -1
	au.paint()
	if au.h.shows(au.l.ReqURL) {
		t.Fatal("detail painted while collapsed")
	}
	au.h.click("GET first")
	au.paint()
	au.mustShow(au.l.ReqURL, "expanded detail")
	au.mustShow(au.l.APIExpandedHint, "expanded hint")
	au.mustShow(au.l.ReqParams, "detail params")
	au.mustShow(au.l.ReqHeaders, "detail headers")
	au.mustShow(au.l.ReqBody, "detail body")
	au.mustShow(au.l.ReqAuth, "detail auth")
	au.replaceField(au.l.ReqWait, "250")
	if sc.APIs[0].WaitMs != 250 {
		t.Fatalf("WaitMs = %d", sc.APIs[0].WaitMs)
	}
	au.h.click("GET first")
	au.paint()
	if au.s.openAPI != -1 {
		t.Fatalf("openAPI = %d after the second click", au.s.openAPI)
	}
	au.s.openAPI = 1
	au.paint()
	au.clickAtRow(au.l.MoveUp, "POST second")
	if sc.APIs[0].Name != "second" || au.s.openAPI != 0 {
		t.Fatalf("reorder = %+v open=%d", sc.APIs, au.s.openAPI)
	}
	au.clickAtRow(au.l.RemoveAPI, "POST second")
	if len(sc.APIs) != 1 || sc.APIs[0].Name != "first" {
		t.Fatalf("delete left %+v", sc.APIs)
	}
	au.s.openAPI = 0
	au.paint()
	au.replaceField(au.l.ReqName, "renamed")
	if sc.APIs[0].Name != "renamed" {
		t.Fatalf("Name = %q", sc.APIs[0].Name)
	}
	au.mustShow("renamed", "row title follows the rename")
	if !au.hasControl("GET renamed") {
		t.Fatal("row hit label did not follow the rename")
	}
	au.layoutScrolled("api-expanded")
}

// long names and urls are cut inside their own box instead of pushing neighbours,
// and the un-cut value stays reachable.
func TestLoadStudioLongText(t *testing.T) {
	au := newStudioAudit(t)
	sc := au.scene()
	sc.Name = "场景名称特别长的时候侧栏要截断而不是把摘要挤出去一直长下去"
	longURL := "http://127.0.0.1:8080" + strings.Repeat("/api/v1/resource", 12)
	sc.APIs = []studioAPI{{Name: "接口名称也很长的一个", Method: model.MethodGet, URL: longURL}}
	au.s.openAPI = 0
	au.paint()

	nameCell, urlCell := gfx.Rect{}, gfx.Rect{}
	for _, l := range au.h.D.Snapshot().Labels {
		switch {
		case strings.HasPrefix(l.Value, "场景名称特别长") && l.Bounds.X < RailWidth+studioSidebarWidth:
			nameCell = l.Bounds
		case strings.HasPrefix(l.Value, "http://127.0.0.1:8080/api") && l.Bounds.Y < au.labelBounds(au.l.ThreadMode).Y:
			urlCell = l.Bounds
		}
	}
	if nameCell.Width == 0 || urlCell.Width == 0 {
		t.Fatalf("long text cells missing: name %+v url %+v", nameCell, urlCell)
	}
	if nameCell.X < RailWidth || nameCell.X+nameCell.Width > RailWidth+studioSidebarWidth {
		t.Fatalf("scene name reaches out of the sidebar: %+v", nameCell)
	}
	if editorRight := float32(1280) - studioPreviewWidth; urlCell.X+urlCell.Width > editorRight {
		t.Fatalf("url reaches out of the editor column: %+v past %v", urlCell, editorRight)
	}
	// the editor keeps the whole value, so the cut is only visual
	au.mustShow(sc.Name, "scene name field holds the full text")
	au.mustShow(longURL, "url field holds the full text")
	for _, problem := range headless.CheckLayout(au.h.D.Snapshot()) {
		if problem.Kind == headless.LayoutClipped || problem.Kind == headless.LayoutOffscreen {
			continue // the truncation and the scroll pane are what this test asks for
		}
		t.Errorf("long text broke the layout: %+v", problem)
	}

	// an added empty scene is announced as skipped, while the configured one still
	// counts toward the run
	au.a.addStudioScene()
	au.paint()
	au.mustShow(fmt.Sprintf(au.l.SkipCount, 1), "empty scene announced as skipped")
	au.mustShow(fmt.Sprintf(au.l.RunCount, 1), "configured scene still participates")
	au.h.click(au.l.Start)
	au.paint()
	if au.s.runJob == nil {
		t.Fatalf("a mixed plan refused to start: %q", au.s.lastErr)
	}
	au.a.stopLoadStudio()
	au.waitRun(25 * time.Second)
}

// run lifecycle, KPIs, exports, view switching
func TestLoadStudioRunLifecycle(t *testing.T) {
	au := newStudioAudit(t)
	au.start()
	if au.s.runJob != nil {
		t.Fatal("run started without an api")
	}

	sc := au.scene()
	sc.Mode = loadtest.ModeFixed
	sc.Users, sc.DurSec, sc.GraceSec = 3, 1, 0
	sc.APIs = []studioAPI{{Name: "ok", Method: model.MethodGet, URL: "http://127.0.0.1/ok"}}
	au.paint()
	au.start()
	if au.s.runJob == nil {
		t.Fatalf("run not started: %q", au.s.lastErr)
	}
	au.mustShow(au.l.StatusRunning, "running status")
	au.mustShow(au.l.Progress, "progress row")
	au.mustShow(au.l.TabTrend, "result tabs")
	au.mustShow(au.l.TotalRequests, "kpi cards")
	au.waitRun(25 * time.Second)
	if au.s.report == nil {
		t.Fatalf("no report, err=%q", au.s.lastErr)
	}
	if au.s.lastErr != "" {
		t.Fatalf("unexpected run error: %q", au.s.lastErr)
	}
	if !au.showsAny(au.l.StatusDone, au.l.StatusStopped) {
		t.Error("final status missing")
	}
	for _, kpi := range []string{au.l.TotalRequests, au.l.Success, au.l.OnlineNow, au.l.PeakUsers, au.l.TPS, au.l.AvgMs, au.l.P95Ms, au.l.Failed, au.l.ErrorRate} {
		au.mustShow(kpi, "kpi cards")
	}
	for _, section := range []string{au.l.RunStatus, au.l.StartAt, au.l.OnlineUsers, au.l.Traffic, au.l.ModeLine} {
		au.mustShow(section, "run status card")
	}
	if au.s.report.Metrics.TotalRequests == 0 {
		t.Fatalf("no requests: %+v", au.s.report.Metrics)
	}
	for tab, label := range []string{au.l.TabTrend, au.l.TabReport, au.l.TabResults, au.l.TabSummary} {
		au.s.resultTab = tab
		au.paint()
		au.mustShow(label, "result tab "+label)
	}
	au.s.resultTab = 3
	au.paint()
	for _, summary := range []string{au.l.SummaryTotal, au.l.SummaryDuration, au.l.SummaryPeak, au.l.SummaryLatency, au.l.SummaryThroughput, au.l.SummaryLog} {
		au.mustShow(summary, "summary card")
	}
	au.s.resultTab = 1
	au.paint()
	for _, col := range []string{au.l.ColAPI, au.l.ColCount, au.l.ColFail, au.l.ColAvg, au.l.ColMax} {
		au.mustShow(col, "report table")
	}
	au.s.resultTab = 2
	au.paint()
	for _, col := range []string{au.l.ColTime, au.l.ColVU, au.l.ColCode, au.l.ColNote} {
		au.mustShow(col, "results table")
	}
	au.s.resultTab = 0
	au.paint()

	for _, tc := range []struct{ item, format string }{{au.l.ExportJSON, "json"}, {au.l.ExportCSV, "csv"}} {
		au.s.exportMenu = false
		au.paint()
		au.h.click(au.l.Export)
		au.paint()
		au.h.click(tc.item)
		au.paint()
		path := filepath.Join(studioHome(t), "loadstudio-report."+tc.format)
		data, err := os.ReadFile(path)
		if err != nil || len(data) == 0 {
			t.Fatalf("%s: %v (%d bytes)", tc.item, err, len(data))
		}
		if tc.format == "json" && !json.Valid(data) {
			t.Fatalf("json export is not valid JSON: %.120s", data)
		}
		if tc.format == "csv" && !strings.Contains(string(data), "ok") {
			t.Fatalf("csv export missing the api row: %.200s", data)
		}
		au.mustShow(au.l.Exported, tc.item+" toast")
	}

	au.h.click(au.l.Config)
	au.paint()
	if au.s.view != "setup" || au.s.report == nil {
		t.Fatalf("配置 view = %q report=%v", au.s.view, au.s.report != nil)
	}
	au.start()
	if au.s.view != "result" {
		t.Fatalf("restart view = %q", au.s.view)
	}
	au.waitRun(25 * time.Second)
	if au.s.report == nil {
		t.Fatal("second run lost its report")
	}
}

// stop mid-run keeps a partial report
func TestLoadStudioStopMidRun(t *testing.T) {
	au := newStudioAudit(t)
	sc := au.scene()
	sc.Mode = loadtest.ModeStairs
	sc.Users, sc.DurSec, sc.GraceSec = 4, 120, 0
	sc.StairStart, sc.StairStep, sc.StairHold = 1, 1, 2
	sc.APIs = []studioAPI{{Name: "slow", Method: model.MethodGet, URL: "http://127.0.0.1/slow", WaitMs: 50}}
	au.start()
	au.h.click(au.l.Stop)
	au.paint()
	au.waitRun(25 * time.Second)
	if au.s.report == nil {
		t.Fatalf("stop produced no report, err=%q", au.s.lastErr)
	}
	if !au.s.report.Stopped {
		t.Errorf("Stopped = false after a manual stop")
	}
	if au.s.runJob != nil {
		t.Fatal("run job still set after stop")
	}
	au.mustShow(au.l.StatusStopped, "stopped status")
}

// the plan really drives HTTP traffic through the live sender
func TestLoadStudioRealTraffic(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if r.Header.Get("X-Mode") != "studio" {
			t.Errorf("header not sent: %q", r.Header.Get("X-Mode"))
		}
		if n%5 == 0 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true,"n":` + strconv.FormatInt(n, 10) + `}`))
	}))
	defer srv.Close()

	svc := fake.New()
	svc.Requests = request.New()
	au := newStudioAudit(t, svc)
	sc := au.scene()
	sc.Mode = loadtest.ModeFixed
	// a small think time keeps the connection count sane for a machine running
	// other package tests at the same moment.
	sc.Users, sc.DurSec, sc.GraceSec = 2, 2, 1
	sc.APIs = []studioAPI{{Name: "live", Method: model.MethodGet, URL: srv.URL, WaitMs: 20,
		Headers: []model.KV{{Key: "X-Mode", Value: "studio"}}}}
	au.a.startLoadStudio()
	au.waitRun(30 * time.Second)
	rep := au.s.report
	if rep == nil {
		t.Fatalf("no report: %q", au.s.lastErr)
	}
	m := rep.Metrics
	if m.TotalRequests == 0 {
		t.Fatal("studio run sent nothing")
	}
	if m.SuccessCount+m.ErrorCount != m.TotalRequests {
		t.Fatalf("metrics do not add up: %+v", m)
	}
	if m.TotalRequests < hits.Load() {
		t.Fatalf("report under-counts: server %d, report %d", hits.Load(), m.TotalRequests)
	}
	var noStatus int
	for _, sm := range rep.ResultTree {
		if sm.StatusCode == 0 {
			noStatus++
		}
	}
	t.Logf("server hits=%d report total=%d samples=%d no-status=%d success=%d error=%d",
		hits.Load(), m.TotalRequests, len(rep.ResultTree), noStatus, m.SuccessCount, m.ErrorCount)
	// samples with no status never reached the handler: they are connection failures.
	if hits.Load() < 20 {
		t.Fatalf("server saw only %d requests", hits.Load())
	}
	if m.TotalRequests-hits.Load() != int64(noStatus) {
		t.Fatalf("server saw %d, report %d, no-status samples %d", hits.Load(), m.TotalRequests, noStatus)
	}
	if m.SuccessCount == 0 || m.ErrorCount == 0 {
		t.Fatalf("mixed outcomes not counted: %+v", m)
	}
	if m.TPS <= 0 || m.AvgMs <= 0 || m.P95Ms < m.AvgMs {
		t.Fatalf("odd metrics: %+v", m)
	}
	if m.PeakVUs < 2 {
		t.Fatalf("peak users = %d", m.PeakVUs)
	}
	if len(rep.Trend) < 2 {
		t.Fatalf("trend not sampled: %d points", len(rep.Trend))
	}
	if len(rep.APIs) != 1 || rep.APIs[0].Total != m.TotalRequests {
		t.Fatalf("per-api report = %+v", rep.APIs)
	}
	if len(rep.ResultTree) == 0 {
		t.Fatal("no samples recorded")
	}
	if m.TotalBytes <= 0 {
		t.Fatalf("traffic not counted: %+v", m)
	}
	au.s.resultTab = 1
	au.paint()
	au.mustShow("live", "report rows")
	au.s.resultTab = 2
	au.paint()
	au.mustShow(strconv.FormatInt(m.TotalRequests, 10), "results table count")
	au.layoutScrolled("real-traffic report")
}

func studioHome(t *testing.T) string {
	t.Helper()
	dir, err := storage.Dir()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// the sample table is capped and stays cheap to repaint
func TestLoadStudioResultsPaintCap(t *testing.T) {
	au := newStudioAudit(t)
	tree := make([]loadtest.SampleResult, 0, 5000)
	for i := range 5000 {
		tree = append(tree, loadtest.SampleResult{
			Timestamp: time.Unix(1700000000+int64(i), 0).UTC(), VUID: i % 20, StepName: "api " + strconv.Itoa(i),
			Method: "GET", URL: "http://127.0.0.1/x", StatusCode: http.StatusOK, LatencyMs: float64(i % 90), Bytes: 120,
		})
	}
	au.s.report = &loadtest.Report{
		Metrics:    loadtest.Metrics{TotalRequests: 5000, SuccessCount: 4800, ErrorCount: 200, TPS: 250, AvgMs: 12, P95Ms: 40, PeakVUs: 20, DurationMs: 20000},
		ResultTree: tree, StartedAt: time.Now(),
	}
	au.s.view = "result"
	au.s.resultTab = 2
	start := time.Now()
	au.paint()
	cost := time.Since(start)
	rows := 0
	for _, l := range au.h.D.Snapshot().Labels {
		if strings.HasPrefix(l.Value, "api ") {
			rows++
		}
	}
	if rows == 0 || rows > studioResultsPaintCap {
		t.Fatalf("painted %d sample rows, cap is %d", rows, studioResultsPaintCap)
	}
	au.mustShow(au.l.ResultsShown, "cap caption")
	if cost > 400*time.Millisecond {
		t.Fatalf("painting the capped table took %v", cost)
	}
	t.Logf("rows=%d first-frame paint=%v", rows, cost)
	// repaint cost once the widget tree is warm
	start = time.Now()
	for range 10 {
		au.paint()
	}
	t.Logf("10 warm repaints=%v", time.Since(start))
}
