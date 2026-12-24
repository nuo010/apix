package gui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func historyEntry(id, url string, method model.Method, at time.Time) model.HistoryEntry {
	req := model.NewRequest("request-" + id)
	req.URL, req.Method = url, method
	return model.HistoryEntry{ID: id, Request: req, At: at, StatusCode: 200}
}

func historyHasRow(h *harness, url string) bool {
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role == gfx.RoleOption && strings.Contains(hit.Label, url) {
			return true
		}
	}
	return false
}

// historyOpenPage shows the History page. The titlebar PR adds the visible
// navigation item; until then the tests select the page directly.
func historyOpenPage(h *harness) {
	h.t.Helper()
	h.App.Main = PageHistory
	historyRepaint(h)
}

func historyRepaint(h *harness) {
	h.t.Helper()
	if err := h.D.Resize(1280, 800); err != nil {
		h.t.Fatal(err)
	}
}

func historyShowsEmpty(h *harness) bool {
	// Paragraphs are painted line by line at the current width.
	return h.shows(strings.FieldsFunc(h.App.S.History.Empty, func(r rune) bool { return r == '.' || r == '。' })[0])
}

// Action labels repeat across rows, the detail panel and context menu. Match
// their role and use the last button to address the selected entry's detail.
func historyClickAction(h *harness, label string, role gfx.Role) {
	h.t.Helper()
	hits := h.D.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		hit := hits[i]
		if hit.Label == label && hit.Role == role {
			b := hit.Bounds
			if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				h.t.Fatal(err)
			}
			return
		}
	}
	h.t.Fatalf("no %s action %q", role, label)
}

func historyContext(t *testing.T, h *harness, label string) {
	t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label {
			b := hit.Bounds
			if err := h.D.ClickButton(b.X+b.Width/2, b.Y+b.Height/2, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no history row %q", label)
}

func TestHistorySendAppearsAndOpenReturnsToWorkbench(t *testing.T) {
	h := newHarness(t)
	req := model.NewRequest("sent")
	req.Method, req.URL = model.MethodPost, "https://example.test/history-send"
	req.Headers = []model.KV{{Key: "X-Test", Value: "original"}}
	req.Body = model.Body{Mode: model.BodyJSON, Text: `{"hello":"history"}`}
	h.App.Active().Request = req
	h.pump()
	h.click(h.App.S.Request.Send)
	h.waitFor("send recorded", func() bool { return len(h.Svc.History.List()) == 1 })
	historyOpenPage(h)
	if !historyHasRow(h, req.URL) || !h.shows("200") || !h.shows(h.App.S.History.Today) {
		t.Fatal("completed send, status or day missing from History")
	}
	original := h.App.Active()
	original.Request.Body.Text = "current draft"
	h.pump()
	h.click("POST " + req.URL)
	if h.App.Main != PageHistory || !h.shows("X-Test") || !h.shows("original") || !h.shows(req.Body.Text) {
		t.Fatal("selecting a row did not show its request details")
	}
	h.App.openHistory(h.Svc.History.List()[0], false)
	if h.App.Main != PageWorkbench {
		t.Fatal("Open did not return to workbench")
	}
	opened := h.App.Active().Request
	if opened.ID == req.ID || original.Request.Body.Text != "current draft" {
		t.Fatal("history open did not keep the current draft independent")
	}
	opened.ID = req.ID
	if !reflect.DeepEqual(opened, req) {
		t.Fatalf("opened request = %#v, want %#v", opened, req)
	}
	h.App.Active().Request.Headers[0].Value = "edited"
	if h.Svc.History.List()[0].Request.Headers[0].Value != "original" {
		t.Fatal("editing opened request changed history")
	}
}

func TestHistorySearchFiltersURLAndMethod(t *testing.T) {
	for _, tc := range []struct {
		query, want, absent string
	}{
		{"ALPHA", "https://example.test/alpha", "https://example.test/beta"},
		{"pOs", "https://example.test/beta", "https://example.test/alpha"},
		{"not-present", "", "https://example.test/alpha"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			h := newHarness(t)
			for _, entry := range []model.HistoryEntry{
				historyEntry("alpha", "https://example.test/alpha", model.MethodGet, time.Now()),
				historyEntry("beta", "https://example.test/beta", model.MethodPost, time.Now()),
			} {
				if err := h.Svc.History.Add(entry); err != nil {
					t.Fatal(err)
				}
			}
			historyOpenPage(h)
			h.typeInto(h.App.S.History.Search, tc.query)
			if historyHasRow(h, tc.absent) || tc.want != "" && !historyHasRow(h, tc.want) {
				t.Fatalf("search %q has wrong rows: %q", tc.query, h.hitLabels())
			}
			if tc.want == "" && !h.shows(h.App.S.History.NoMatches) {
				t.Fatal("no-matches state missing")
			}
			if err := h.D.Key(gfx.KeyHome, 0); err != nil {
				t.Fatal(err)
			}
			if err := h.D.Key(gfx.KeyEnd, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			if err := h.D.Key(gfx.KeyBackspace, 0); err != nil {
				t.Fatal(err)
			}
			if !historyHasRow(h, tc.absent) {
				t.Fatal("clearing search did not restore rows")
			}
		})
	}
}

func TestHistoryContextDeleteAndExternalDelete(t *testing.T) {
	h := newHarness(t)
	entry := historyEntry("context", "https://example.test/context", model.MethodDelete, time.Now())
	if err := h.Svc.History.Add(entry); err != nil {
		t.Fatal(err)
	}
	historyOpenPage(h)
	label := "DELETE " + entry.Request.URL
	historyContext(t, h, label)
	historyClickAction(h, h.App.S.History.Delete, gfx.RoleMenuItem)
	if len(h.Svc.History.List()) != 0 || historyHasRow(h, entry.Request.URL) || !historyShowsEmpty(h) {
		t.Fatalf("context Delete did not empty history: entries=%d, hits=%q, labels=%v", len(h.Svc.History.List()), h.hitLabels(), h.D.Snapshot().Labels)
	}
	if err := h.Svc.History.Add(entry); err != nil {
		t.Fatal(err)
	}
	historyRepaint(h)
	if !historyHasRow(h, entry.Request.URL) {
		t.Fatal("external Add did not refresh history")
	}
	if err := h.Svc.History.Delete(entry.ID); err != nil {
		t.Fatal(err)
	}
	historyRepaint(h)
	if historyHasRow(h, entry.Request.URL) || !historyShowsEmpty(h) {
		t.Fatal("external Delete did not refresh history")
	}
}

func TestHistoryClearRequiresConfirmation(t *testing.T) {
	h := newHarness(t)
	for i := range 3 {
		if err := h.Svc.History.Add(historyEntry(fmt.Sprint(i), fmt.Sprintf("https://example.test/%d", i), model.MethodGet, time.Now())); err != nil {
			t.Fatal(err)
		}
	}
	historyOpenPage(h)
	h.click(h.App.S.History.Clear)
	if !h.shows(h.App.S.History.ConfirmTitle) || len(h.Svc.History.List()) != 3 {
		t.Fatal("Clear must ask before deleting")
	}
	h.click(h.App.S.History.Cancel)
	if len(h.Svc.History.List()) != 3 || h.App.history.confirmClear {
		t.Fatal("Cancel deleted history or left dialog open")
	}
	// Clearing from a search with no matches still clears the whole history.
	h.typeInto(h.App.S.History.Search, "no-match")
	h.click(h.App.S.History.Clear)
	h.click(h.App.S.History.ConfirmClear)
	if len(h.Svc.History.List()) != 0 || !historyShowsEmpty(h) || h.App.history.confirmClear {
		t.Fatalf("confirmed Clear did not empty history and close dialog: entries=%d, open=%v, labels=%v", len(h.Svc.History.List()), h.App.history.confirmClear, h.D.Snapshot().Labels)
	}
}

func TestHistoryEmptyStateInBothLanguages(t *testing.T) {
	for _, lang := range i18n.Langs {
		t.Run(string(lang), func(t *testing.T) {
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Language = string(lang)
			if err := svc.Settings.Save(settings); err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, svc)
			historyOpenPage(h)
			if !historyShowsEmpty(h) || h.shows(h.App.S.History.NoMatches) {
				t.Fatalf("empty History has wrong message: %v", h.D.Snapshot().Labels)
			}
		})
	}
}

func TestHistoryGroupsDatesAndShowsTransportError(t *testing.T) {
	h := newHarness(t)
	now := time.Now()
	old := now.AddDate(0, 0, -3)
	for _, entry := range []model.HistoryEntry{
		historyEntry("old", "https://example.test/old", model.MethodGet, old),
		historyEntry("yesterday", "https://example.test/yesterday", model.MethodGet, now.AddDate(0, 0, -1)),
	} {
		if err := h.Svc.History.Add(entry); err != nil {
			t.Fatal(err)
		}
	}
	h.Svc.Requests.(*fake.Requests).Fn = func(context.Context, model.Request) (model.Response, error) {
		return model.Response{}, errors.New("connection refused")
	}
	h.App.Active().Request.URL = "https://example.test/failed"
	h.click(h.App.S.Request.Send)
	h.waitFor("failed send recorded", func() bool { return len(h.Svc.History.List()) == 3 })
	historyOpenPage(h)
	for _, text := range []string{h.App.S.History.Today, h.App.S.History.Yesterday, old.Format(h.App.S.History.DateFormat), h.App.S.History.Error} {
		if !h.shows(text) {
			t.Fatalf("history is missing %q", text)
		}
	}
}

func TestHistoryGroupCollapseAndEnterOpens(t *testing.T) {
	h := newHarness(t)
	first := historyEntry("first", "https://example.test/first", model.MethodGet, time.Now().AddDate(0, 0, -1))
	second := historyEntry("second", "https://example.test/second", model.MethodPost, time.Now())
	for _, entry := range []model.HistoryEntry{first, second} {
		if err := h.Svc.History.Add(entry); err != nil {
			t.Fatal(err)
		}
	}
	historyOpenPage(h)
	h.click(h.App.S.History.Today)
	if historyHasRow(h, second.Request.URL) || !historyHasRow(h, first.Request.URL) {
		t.Fatal("collapsing a day group did not hide only its own entries")
	}
	h.click(h.App.S.History.Today)
	if !historyHasRow(h, second.Request.URL) {
		t.Fatal("expanding a day group did not restore its entries")
	}
	h.click("POST " + second.Request.URL)
	if err := h.D.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if h.App.Active().Request.URL != second.Request.URL {
		t.Fatalf("Enter did not open the selected entry: request=%s", h.App.Active().Request.URL)
	}
}

func TestHistoryRefreshesWhenCappedListGetsNewEntry(t *testing.T) {
	svc := fake.New()
	svc.History.(*fake.History).Limit = 1
	h := newHarness(t, svc)
	old := historyEntry("old", "https://example.test/old", model.MethodGet, time.Now())
	newest := historyEntry("new", "https://example.test/new", model.MethodPost, time.Now())
	if err := svc.History.Add(old); err != nil {
		t.Fatal(err)
	}
	historyOpenPage(h)
	if err := svc.History.Add(newest); err != nil {
		t.Fatal(err)
	}
	historyRepaint(h)
	if historyHasRow(h, old.Request.URL) || !historyHasRow(h, newest.Request.URL) {
		t.Fatal("same-length history did not refresh for newest ID")
	}
}

func TestHistoryLongListCanOpenOldestRequest(t *testing.T) {
	h := newHarness(t)
	for i := range 200 {
		if err := h.Svc.History.Add(historyEntry(fmt.Sprint(i), fmt.Sprintf("https://example.test/long/%d", i), model.MethodGet, time.Now())); err != nil {
			t.Fatal(err)
		}
	}
	historyOpenPage(h)
	if !historyHasRow(h, "https://example.test/long/199") || historyHasRow(h, "https://example.test/long/0") {
		t.Fatal("long history should initially show the newest requests")
	}
	h.click("GET https://example.test/long/199")
	if err := h.D.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if h.App.Active().Request.URL != "https://example.test/long/0" {
		t.Fatalf("oldest request could not be opened: url=%s selected=%d", h.App.Active().Request.URL, h.App.history.list.Selected())
	}
}

func BenchmarkHistoryRepaint(b *testing.B) {
	svc := fake.New()
	for i := range 200 {
		if err := svc.History.Add(historyEntry(fmt.Sprint(i), fmt.Sprintf("https://example.test/history/%d", i), model.MethodGet, time.Now())); err != nil {
			b.Fatal(err)
		}
	}
	a := New(svc)
	a.Main = PageHistory
	page := ui.NewPage(ui.PageConfig{View: a.Page, Theme: &a.theme})
	d, err := app.NewDriver(ui.Configure(page, app.Config{Width: 1280, Height: 800}), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	for range 8 {
		if err := d.Resize(1280, 800); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := d.Resize(1280, 800); err != nil {
			b.Fatal(err)
		}
	}
}

func TestHistoryFiltersMethodStatusAndSearchTogether(t *testing.T) {
	h := newHarness(t)
	entries := []model.HistoryEntry{
		historyEntry("get-ok", "https://example.test/get-ok", model.MethodGet, time.Now()),
		historyEntry("post-ok", "https://example.test/post-ok", model.MethodPost, time.Now()),
		historyEntry("post-redirect", "https://example.test/post-redirect", model.MethodPost, time.Now()),
		historyEntry("post-client", "https://example.test/post-client", model.MethodPost, time.Now()),
		historyEntry("post-server", "https://example.test/post-server", model.MethodPost, time.Now()),
		historyEntry("post-error", "https://example.test/post-error", model.MethodPost, time.Now()),
		historyEntry("head", "https://example.test/head", model.MethodHead, time.Now()),
	}
	entries[2].StatusCode = 302
	entries[3].StatusCode = 404
	entries[4].StatusCode = 503
	entries[5].StatusCode, entries[5].Error = 0, "connection refused"
	for _, entry := range entries {
		if err := h.Svc.History.Add(entry); err != nil {
			t.Fatal(err)
		}
	}
	historyOpenPage(h)
	text := h.App.S.History
	h.click(text.AllMethods)
	historyClickAction(h, "POST", gfx.RoleMenuItem)
	if historyHasRow(h, entries[0].Request.URL) || historyHasRow(h, entries[6].Request.URL) {
		t.Fatal("method menu did not filter rows")
	}
	statusLabel := text.AllStatuses
	for _, tc := range []struct {
		label string
		index int
	}{{text.Success, 1}, {text.Redirect, 2}, {text.ClientError, 3}, {text.ServerError, 4}, {text.Error, 5}} {
		h.click(statusLabel)
		historyClickAction(h, tc.label, gfx.RoleMenuItem)
		statusLabel = tc.label
		for i, entry := range entries {
			if historyHasRow(h, entry.Request.URL) != (i == tc.index) {
				t.Fatalf("status %q shows wrong rows: %q", tc.label, h.hitLabels())
			}
		}
	}
	h.typeInto(text.Search, "not-present")
	if !h.shows(text.NoMatches) {
		t.Fatal("search did not combine with menus")
	}
	h.click(text.ClearSearch)
	if !historyHasRow(h, entries[5].Request.URL) {
		t.Fatal("clear search lost menu filters")
	}
	h.click(statusLabel)
	historyClickAction(h, text.AllStatuses, gfx.RoleMenuItem)
	historyClickAction(h, "POST", gfx.RoleButton)
	historyClickAction(h, text.Other, gfx.RoleMenuItem)
	if !historyHasRow(h, entries[6].Request.URL) || historyHasRow(h, entries[1].Request.URL) {
		t.Fatal("Other did not isolate uncommon methods")
	}
	historyClickAction(h, text.Other, gfx.RoleButton)
	historyClickAction(h, text.AllMethods, gfx.RoleMenuItem)
	if !historyHasRow(h, entries[0].Request.URL) || !historyHasRow(h, entries[1].Request.URL) {
		t.Fatal("All methods did not restore rows")
	}
}

func TestHistoryResendRecordsAnotherEntry(t *testing.T) {
	h := newHarness(t)
	entry := historyEntry("resend", "https://example.test/resend", model.MethodPatch, time.Now())
	entry.Request.Headers = []model.KV{{Key: "X-Resend", Value: "original"}}
	entry.Request.Body = model.Body{Mode: model.BodyJSON, Text: `{"resend":true}`}
	if err := h.Svc.History.Add(entry); err != nil {
		t.Fatal(err)
	}
	sent := make(chan model.Request, 1)
	h.Svc.Requests.(*fake.Requests).Fn = func(_ context.Context, request model.Request) (model.Response, error) {
		sent <- request
		return model.Response{StatusCode: 201, Duration: 25 * time.Millisecond}, nil
	}
	historyOpenPage(h)
	h.click("PATCH " + entry.Request.URL)
	historyClickAction(h, h.App.S.History.Resend, gfx.RoleButton)
	h.waitFor("re-send recorded", func() bool { return len(h.Svc.History.List()) == 2 })
	if h.App.Main != PageWorkbench {
		t.Fatal("Re-send did not open workbench")
	}
	select {
	case request := <-sent:
		if request.URL != entry.Request.URL || request.Method != entry.Request.Method || !reflect.DeepEqual(request.Headers, entry.Request.Headers) || request.Body.Text != entry.Request.Body.Text || request.Body.Mode != entry.Request.Body.Mode {
			t.Fatalf("re-sent wrong request: %#v", request)
		}
	default:
		t.Fatal("fake request service was not called")
	}
	if latest := h.Svc.History.List()[0]; latest.ID == entry.ID || latest.StatusCode != 201 || latest.Duration != 25*time.Millisecond {
		t.Fatalf("wrong new history entry: %#v", latest)
	}
}

func TestHistorySelectedRowCopyAndDelete(t *testing.T) {
	h := newHarness(t)
	entry := historyEntry("copy", "https://example.test/copy?full=yes", model.MethodGet, time.Now())
	if err := h.Svc.History.Add(entry); err != nil {
		t.Fatal(err)
	}
	historyOpenPage(h)
	h.click("GET " + entry.Request.URL)
	h.click(h.App.S.History.CopyURL)
	if h.D.Clipboard() != entry.Request.URL {
		t.Fatalf("copied URL = %q", h.D.Clipboard())
	}
	h.click(h.App.S.History.Delete)
	if len(h.Svc.History.List()) != 0 || !h.shows(h.App.S.History.SelectEntry) || !historyShowsEmpty(h) {
		t.Fatal("deleting selected row left stale history or details")
	}
}

func TestHistoryDetailsBothLanguagesThemesAndNarrowLayout(t *testing.T) {
	for _, lang := range i18n.Langs {
		for _, theme := range []string{"light", "dark"} {
			for _, width := range []int{1280, 960} {
				t.Run(fmt.Sprintf("%s/%s/%d", lang, theme, width), func(t *testing.T) {
					svc := fake.New()
					settings := svc.Settings.Get()
					settings.Language, settings.Theme = string(lang), theme
					if err := svc.Settings.Save(settings); err != nil {
						t.Fatal(err)
					}
					entry := historyEntry("detail", "https://example.test/details", model.MethodPut, time.Now())
					entry.Duration = 125 * time.Millisecond
					entry.Error, entry.StatusCode = "connection refused", 0
					entry.Request.Headers = []model.KV{{Key: "X-Detail", Value: "shown"}, {Key: "X-Disabled", Value: "hidden", Disabled: true}}
					entry.Request.Body = model.Body{Mode: model.BodyRaw, Text: "request preview"}
					if err := svc.History.Add(entry); err != nil {
						t.Fatal(err)
					}
					h := newHarness(t, svc)
					h.App.Main = PageHistory
					if err := h.D.Resize(width, 800); err != nil {
						t.Fatal(err)
					}
					h.click("PUT " + entry.Request.URL)
					for _, label := range []string{h.App.S.History.TabRequest, h.App.S.History.Resend, "connection refused", "125.0ms"} {
						if !h.shows(label) {
							t.Fatalf("detail missing %q", label)
						}
					}
					if h.shows("X-Disabled") {
						t.Fatal("disabled request header shown as sent")
					}
					if width == 1280 && (!h.shows("X-Detail") || !h.shows("shown") || !h.shows("request preview")) {
						t.Fatal("request details missing")
					}
					// Layout checks cover this feature's full page; ignore the shell's rail
					// because its icon labels intentionally use a narrower fixed width.
					for _, problem := range headless.CheckLayout(h.D.Snapshot()) {
						if problem.Bounds.X >= RailWidth && problem.Bounds.Y > TitlebarHeight {
							t.Errorf("history layout: %+v", problem)
						}
					}
				})
			}
		}
	}
}

func TestHistorySearchCaseAndWholeWord(t *testing.T) {
	h := newHarness(t)
	for _, entry := range []model.HistoryEntry{
		historyEntry("alpha", "https://example.test/alpha", model.MethodGet, time.Now()),
		historyEntry("beta", "https://example.test/beta", model.MethodPost, time.Now()),
	} {
		if err := h.Svc.History.Add(entry); err != nil {
			t.Fatal(err)
		}
	}
	historyOpenPage(h)
	text := h.App.S.History
	h.typeInto(text.Search, "ALPHA")
	if !historyHasRow(h, "https://example.test/alpha") {
		t.Fatal("case-insensitive search did not match")
	}
	h.click(text.CaseSensitive)
	if historyHasRow(h, "https://example.test/alpha") || !h.shows(text.NoMatches) {
		t.Fatal("case-sensitive search still matched lower-case URL")
	}
	h.click(text.CaseSensitive)
	h.click(text.ClearSearch)
	h.typeInto(text.Search, "alph")
	if !historyHasRow(h, "https://example.test/alpha") {
		t.Fatal("substring search did not match")
	}
	h.click(text.WholeWord)
	if historyHasRow(h, "https://example.test/alpha") || !h.shows(text.NoMatches) {
		t.Fatal("whole-word search matched a partial word")
	}
	h.click(text.ClearSearch)
	h.typeInto(text.Search, "alpha")
	if !historyHasRow(h, "https://example.test/alpha") || historyHasRow(h, "https://example.test/beta") {
		t.Fatal("whole-word search did not match the complete path word")
	}
}

func TestHistoryDetailResponseAndTimelineTabs(t *testing.T) {
	h := newHarness(t)
	h.Svc.Requests.(*fake.Requests).Fn = func(_ context.Context, req model.Request) (model.Response, error) {
		return model.Response{
			StatusCode: 200, Status: "200 OK", Proto: "HTTP/1.1",
			Headers:  []model.KV{{Key: "Content-Type", Value: "application/json"}, {Key: "Set-Cookie", Value: "sid=secret"}},
			Body:     []byte(`{"ok":true}`),
			Size:     11,
			Duration: 40 * time.Millisecond,
			Timeline: []model.Phase{{Kind: model.PhaseDNS, Duration: 5 * time.Millisecond}, {Kind: model.PhaseWait, Start: 5 * time.Millisecond, Duration: 30 * time.Millisecond}},
		}, nil
	}
	req := model.NewRequest("snapshot")
	req.URL = "https://example.test/snapshot"
	h.App.Active().Request = req
	h.click(h.App.S.Request.Send)
	h.waitFor("send recorded", func() bool { return len(h.Svc.History.List()) == 1 })
	entry := h.Svc.History.List()[0]
	if entry.Response == nil {
		t.Fatal("send did not store a response snapshot")
	}
	historyOpenPage(h)
	h.click("GET " + req.URL)
	text := h.App.S.History
	historyClickExact(h, text.TabResponse)
	for _, want := range []string{"200 OK", "Content-Type", "application/json", `{"ok":true}`} {
		if !h.shows(want) {
			t.Fatalf("response tab missing %q", want)
		}
	}
	if h.shows("sid=secret") {
		t.Fatal("response tab leaked the session cookie")
	}
	historyClickExact(h, text.TabTimeline)
	for _, want := range []string{h.App.S.Response.PhaseDNS, h.App.S.Response.PhaseWait, "30.0ms", "40.0ms"} {
		if !h.shows(want) {
			t.Fatalf("timeline tab missing %q", want)
		}
	}
	if !h.shows(fmt.Sprintf(h.App.S.Response.PhaseTotal, "40.0ms")) {
		t.Fatal("history timeline does not share the response waterfall axis")
	}
	historyClickExact(h, text.TabEvents)
	for _, want := range []string{text.EventSent, text.EventReceived, text.EventComplete, h.App.S.Response.PhaseDNS} {
		if !h.shows(want) {
			t.Fatalf("events tab missing %q", want)
		}
	}
	historyClickExact(h, text.TabRequest)
	if !h.shows(text.NoBody) {
		t.Fatal("request tab lost the request body summary")
	}
	if err := h.Svc.History.Add(historyEntry("old", "https://example.test/old", model.MethodGet, time.Now())); err != nil {
		t.Fatal(err)
	}
	historyRepaint(h)
	h.click("GET https://example.test/old")
	historyClickExact(h, text.TabResponse)
	if !h.shows(text.NoSnapshot) {
		t.Fatal("entry without a snapshot did not explain the missing response")
	}
	historyClickExact(h, text.TabEvents)
	if !h.shows(text.EventSent) || !h.shows(text.EventComplete) {
		t.Fatal("entry without a snapshot lost its lifecycle events")
	}
}

func TestHistoryRequestTabShowsFullBody(t *testing.T) {
	h := newHarness(t)
	long := strings.Repeat("abcdefghij", 80) // 800 bytes, beyond the old 512 preview
	req := model.NewRequest("full-body")
	req.URL = "https://example.test/full"
	req.Method = model.MethodPost
	req.Body = model.Body{Mode: model.BodyJSON, Text: long + "\nEND_MARKER"}
	if err := h.Svc.History.Add(model.HistoryEntry{ID: "full", Request: req, At: time.Now(), StatusCode: 200}); err != nil {
		t.Fatal(err)
	}
	historyOpenPage(h)
	h.click("POST https://example.test/full")
	text := h.App.S.History
	historyClickExact(h, text.TabRequest)
	if !h.shows("END_MARKER") {
		t.Fatal("request tab truncated the request body before its end")
	}
}

// historyClickExact presses the last hit named exactly label, so a detail tab
// is not confused with a longer page tab sharing its prefix.
func historyClickExact(h *harness, label string) {
	h.t.Helper()
	hits := h.D.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		if hits[i].Label == label {
			b := hits[i].Bounds
			if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				h.t.Fatal(err)
			}
			return
		}
	}
	h.t.Fatalf("no control named exactly %q", label)
}

func TestHistoryDetailExplainsOmittedCredentialsAndPreTransportFailure(t *testing.T) {
	h := newHarness(t)
	entry := historyEntry("secure", "https://example.test/secure", model.MethodGet, time.Now())
	entry.Error = "dial tcp: connection refused"
	entry.CredentialsOmitted = true
	if err := h.Svc.History.Add(entry); err != nil {
		t.Fatal(err)
	}
	historyOpenPage(h)
	h.click("GET " + entry.Request.URL)
	if !h.shows(h.App.S.History.CredentialsOmitted) {
		t.Fatal("detail view does not explain omitted credentials")
	}
	h.click(h.App.S.History.TabTimeline)
	if !h.shows(h.App.S.History.TimelineFailed) {
		t.Fatal("failed entry timeline does not explain the missing phases")
	}
}

func TestHistoryResponseShowsSavedRedirectChain(t *testing.T) {
	h := newHarness(t)
	entry := historyEntry("redirect", "https://example.test/old", model.MethodGet, time.Now())
	entry.Response = &model.HistoryResponse{Redirects: []model.RedirectHop{
		{Method: model.MethodGet, NextMethod: model.MethodGet, StatusCode: 302, Target: "https://example.test/new", Followed: true, Reason: model.RedirectFollowed},
	}}
	if err := h.Svc.History.Add(entry); err != nil {
		t.Fatal(err)
	}
	historyOpenPage(h)
	h.click("GET " + entry.Request.URL)
	// Exact match: a floating "响应统计汇总" radio shares the "响应" prefix.
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == h.App.S.History.TabResponse && hit.Role == gfx.RoleRadio {
			b := hit.Bounds
			if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if !h.shows(i18n.ResponseRedirectsFor(h.App.S.Lang).Title) || !h.shows("https://example.test/new") {
		t.Fatal("history response tab does not show the saved redirect chain")
	}
}

func TestHistoryKeepsActualSentRequestAndShowsIt(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.Method = model.MethodGet
	tab.Request.URL = "https://example.test/{{path}}"
	tab.Request.Headers = []model.KV{{Key: "Authorization", Value: "Bearer secret-token"}, {Key: "X-Trace", Value: "keep"}}
	tab.Request.PreScript = `pm.variables.set("path", "users");`
	h.pump()
	h.click(h.App.S.Request.Send)
	h.waitFor("send recorded", func() bool { return len(h.Svc.History.List()) == 1 })
	entry := h.Svc.History.List()[0]
	if entry.Request.URL != "https://example.test/{{path}}" {
		t.Fatalf("history draft URL changed: %q", entry.Request.URL)
	}
	if entry.SentRequest == nil || entry.SentRequest.URL != "https://example.test/users" {
		t.Fatalf("history did not keep the expanded sent request: %#v", entry.SentRequest)
	}
	if !entry.CredentialsOmitted || entry.SentRequest.Auth.Type != model.AuthNone {
		t.Fatalf("sent request credentials were not redacted: %#v", entry.SentRequest)
	}
	for _, header := range entry.SentRequest.Headers {
		if header.Key == "Authorization" {
			t.Fatal("sent request kept a credential header")
		}
	}
	if !h.App.history.matches(entry) {
		t.Fatal("history search did not look at the sent URL")
	}
	h.App.history.search = "users"
	if !h.App.history.matches(entry) {
		t.Fatal("searching the expanded URL did not match")
	}
	h.App.history.search = ""
	historyOpenPage(h)
	listLabel := false
	for _, hit := range h.D.Snapshot().Hits {
		if strings.HasPrefix(hit.Label, "GET https://example.test/users") {
			listLabel = true
			break
		}
	}
	if !listLabel {
		t.Fatal("history list did not show the expanded sent request")
	}
	h.click("GET https://example.test/users")
	historyClickExact(h, h.App.S.History.TabRequest)
	// The list row itself shows the full sent URL, so only the draft view matters here.
	if !h.shows("{{path}}") {
		t.Fatal("request tab did not start with the saved draft")
	}
	historyClickExact(h, h.App.S.History.SourceSent)
	if !h.shows("https://example.test/users") || !h.shows("keep") {
		t.Fatal("as-sent view does not show the expanded request")
	}
	historyClickExact(h, h.App.S.History.SourceDraft)
	if !h.shows("{{path}}") {
		t.Fatal("draft view did not switch back")
	}
}

func TestRequestCaptureHistoryOffSkipsHistoryButKeepsResponse(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.Method, tab.Request.URL = model.MethodGet, "https://example.test/private"
	tab.Request.Options.CaptureHistory = model.ToggleOff
	h.pump()
	h.click(h.App.S.Request.Send)
	h.waitFor("response", func() bool { return !tab.Sending && tab.Response != nil })
	if len(h.Svc.History.List()) != 0 {
		t.Fatal("capture-disabled send entered history")
	}
}

func TestHistoryOmitsIdenticalSentSnapshot(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.Method, tab.Request.URL = model.MethodGet, "https://example.test/plain"
	h.pump()
	h.click(h.App.S.Request.Send)
	h.waitFor("send recorded", func() bool { return len(h.Svc.History.List()) == 1 })
	if sent := h.Svc.History.List()[0].SentRequest; sent != nil {
		t.Fatalf("identical draft and sent request stored twice: %#v", sent)
	}
}

func TestHistoryDetailSourceResetsWhenSelectionChanges(t *testing.T) {
	h := newHarness(t)
	makeEntry := func(id, draft, sent string) model.HistoryEntry {
		return model.HistoryEntry{
			ID: id, At: time.Now(), Request: model.Request{Method: model.MethodGet, URL: draft},
			SentRequest: &model.Request{Method: model.MethodGet, URL: sent},
			StatusCode:  200,
		}
	}
	if err := h.Svc.History.Add(makeEntry("one", "https://example.test/{{p}}", "https://example.test/one")); err != nil {
		t.Fatal(err)
	}
	if err := h.Svc.History.Add(makeEntry("two", "https://example.test/{{p}}", "https://example.test/two")); err != nil {
		t.Fatal(err)
	}
	historyOpenPage(h)
	h.click("GET https://example.test/one")
	historyClickExact(h, h.App.S.History.SourceSent)
	if h.App.history.detailSource != 1 {
		t.Fatal("as-sent selection was not stored")
	}
	h.click("GET https://example.test/two")
	if h.App.history.detailSource != 0 {
		t.Fatalf("source selection leaked across entries: %d", h.App.history.detailSource)
	}
}

func historyPaintedBounds(h *harness, value string) gfx.Rect {
	h.t.Helper()
	for _, label := range h.D.Snapshot().Labels {
		if label.Value == value {
			return label.Bounds
		}
	}
	h.t.Fatalf("text %q was not painted in full", value)
	return gfx.Rect{}
}

func historyHitBounds(h *harness, label string, role gfx.Role) gfx.Rect {
	h.t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label && hit.Role == role {
			return hit.Bounds
		}
	}
	h.t.Fatalf("missing %s %q", role, label)
	return gfx.Rect{}
}

func TestHistoryResponsiveSummaryAndNavigation(t *testing.T) {
	for _, lang := range i18n.Langs {
		for _, theme := range []string{"light", "dark"} {
			for _, size := range [][2]int{{960, 600}, {1280, 800}, {1600, 900}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", lang, theme, size[0], size[1]), func(t *testing.T) {
					svc := fake.New()
					settings := svc.Settings.Get()
					settings.Language, settings.Theme = string(lang), theme
					if err := svc.Settings.Save(settings); err != nil {
						t.Fatal(err)
					}
					entry := historyEntry("responsive", "https://example.test/{{path}}", model.MethodGet, time.Now())
					entry.Duration = 125 * time.Millisecond
					sent := entry.Request.Clone()
					sent.URL = "https://example.test/users"
					entry.SentRequest = &sent
					if err := svc.History.Add(entry); err != nil {
						t.Fatal(err)
					}
					h := newHarness(t, svc)
					h.App.Main = PageHistory
					if err := h.D.Resize(size[0], size[1]); err != nil {
						t.Fatal(err)
					}
					h.click("GET " + sent.URL)
					text := h.App.S.History
					if h.App.history.split.Pos != 20*Space4 {
						t.Fatalf("default history width = %g", h.App.history.split.Pos)
					}
					target := historyPaintedBounds(h, text.Target)
					body := historyPaintedBounds(h, text.BodyStat)
					params := historyPaintedBounds(h, text.ParamsStat)
					result := historyPaintedBounds(h, text.Result)
					if size[0] == 960 {
						if target.Y != body.Y || params.Y != result.Y || params.Y <= target.Y || target.X != params.X {
							t.Fatalf("summary is not 2x2: %v %v %v %v", target, body, params, result)
						}
					} else if target.Y != body.Y || target.Y != params.Y || target.Y != result.Y {
						t.Fatal("wide summary did not use one row")
					}
					for _, value := range []string{"example.test", text.NoBody, fmt.Sprintf(text.ParamsFormat, 0, 0), "200 · 125.0ms"} {
						b := historyPaintedBounds(h, value)
						if b.Width <= 0 || b.X+b.Width > float32(size[0]) || b.Y+b.Height > float32(size[1]) {
							t.Fatalf("summary %q outside window: %v", value, b)
						}
					}
					date := historyPaintedBounds(h, entry.At.Local().Format(text.DateFormat+" "+text.TimeFormat))
					tab := historyHitBounds(h, text.TabRequest, gfx.RoleRadio)
					if size[0] == 960 && date.Y+date.Height > tab.Y {
						t.Fatal("narrow date and tabs share a crowded row")
					}
					// Paragraphs paint each line separately; layout checks alone miss ellipsis.
					var painted strings.Builder
					for _, label := range h.D.Snapshot().Labels {
						painted.WriteString(strings.Join(strings.Fields(label.Value), ""))
					}
					if !strings.Contains(painted.String(), strings.Join(strings.Fields(text.SourceSentHelp), "")) {
						t.Fatal("source explanation was truncated or not fully visible")
					}
					for _, problem := range headless.CheckLayout(h.D.Snapshot()) {
						if problem.Bounds.X >= RailWidth && problem.Bounds.Y > TitlebarHeight {
							t.Errorf("history layout: %+v", problem)
						}
					}
				})
			}
		}
	}
}

func TestHistorySplitterDragKeyboardAndWindowResize(t *testing.T) {
	h := newHarness(t)
	entry := historyEntry("resize", "https://example.test/resize", model.MethodGet, time.Now())
	entry.Duration = 125 * time.Millisecond
	if err := h.Svc.History.Add(entry); err != nil {
		t.Fatal(err)
	}
	historyOpenPage(h)
	h.click("GET " + entry.Request.URL)
	text := h.App.S.History
	bar := historyHitBounds(h, text.ResizePanes, gfx.RoleSlider)
	x, y := bar.X+bar.Width/2, bar.Y+bar.Height/2
	before := h.App.history.split.Pos
	if err := h.D.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Move(x+200, y); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Release(x+200, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if h.App.history.split.Pos <= before {
		t.Fatal("drag did not widen history list")
	}
	if historyPaintedBounds(h, text.ParamsStat).Y <= historyPaintedBounds(h, text.Target).Y {
		t.Fatal("drag did not reflow summary to 2x2")
	}
	// Shrinking a window with a wide list preserves the detail minimum immediately.
	if err := h.D.Resize(960, 600); err != nil {
		t.Fatal(err)
	}
	bar = historyHitBounds(h, text.ResizePanes, gfx.RoleSlider)
	if room := float32(960) - Space4 - (bar.X + bar.Width); room < 24*Space4 {
		t.Fatalf("detail pane squeezed to %g px", room)
	}
	historyPaintedBounds(h, "200 · 125.0ms")
	h.click(text.ResizePanes)
	if err := h.D.Key(gfx.KeyHome, 0); err != nil {
		t.Fatal(err)
	}
	if h.App.history.split.Pos != 18*Space4 {
		t.Fatal("focused splitter Home did not reach list minimum")
	}
	if err := h.D.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if h.App.history.split.Pos != 19*Space4 {
		t.Fatal("focused splitter arrow key did not resize")
	}
}

func TestHistoryDetailCopyFollowsSourceButListCopiesSent(t *testing.T) {
	for _, lang := range i18n.Langs {
		t.Run(string(lang), func(t *testing.T) {
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Language = string(lang)
			if err := svc.Settings.Save(settings); err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, svc)
			entry := historyEntry("copy-source", "https://example.test/{{path}}", model.MethodGet, time.Now())
			sent := entry.Request.Clone()
			sent.URL = "https://example.test/resolved"
			entry.SentRequest = &sent
			if err := svc.History.Add(entry); err != nil {
				t.Fatal(err)
			}
			historyOpenPage(h)
			h.click("GET " + sent.URL)
			text := h.App.S.History
			for _, choice := range []struct{ source, url string }{{text.SourceDraft, entry.Request.URL}, {text.SourceSent, sent.URL}, {text.SourceDraft, entry.Request.URL}} {
				historyClickExact(h, choice.source)
				historyClickAction(h, text.CopyURL, gfx.RoleButton)
				if h.D.Clipboard() != choice.url {
					t.Fatalf("%s copied %q, want %q", choice.source, h.D.Clipboard(), choice.url)
				}
			}
			historyContext(t, h, "GET "+sent.URL)
			historyClickAction(h, text.CopyURL, gfx.RoleMenuItem)
			if h.D.Clipboard() != sent.URL {
				t.Fatal("list context copy stopped using actual sent URL")
			}
		})
	}
}

func TestHistoryLongSummaryRetainsTooltip(t *testing.T) {
	h := newHarness(t)
	host := strings.Repeat("long-", 16) + "example.test"
	entry := historyEntry("tooltip", "https://"+host+"/users", model.MethodGet, time.Now())
	if err := h.Svc.History.Add(entry); err != nil {
		t.Fatal(err)
	}
	historyOpenPage(h)
	if err := h.D.Resize(960, 600); err != nil {
		t.Fatal(err)
	}
	h.click("GET " + entry.Request.URL)
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == host {
			b := hit.Bounds
			if err := h.D.Move(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			if err := h.D.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			var tooltip strings.Builder
			for _, label := range h.D.Snapshot().Labels {
				if label.Layer == ui.TooltipLayer {
					tooltip.WriteString(label.Value)
				}
			}
			if tooltip.String() != host {
				t.Fatalf("long summary tooltip = %q, want %q", tooltip.String(), host)
			}
			return
		}
	}
	t.Fatal("long summary cannot be hovered")
}

func TestHistoryEntryWithoutSentSnapshotFallsBackToDraft(t *testing.T) {
	h := newHarness(t)
	if err := h.Svc.History.Add(model.HistoryEntry{
		ID: "legacy", At: time.Now(), StatusCode: 200,
		Request: model.Request{Method: model.MethodGet, URL: "https://example.test/legacy"},
	}); err != nil {
		t.Fatal(err)
	}
	historyOpenPage(h)
	h.click("GET https://example.test/legacy")
	historyClickExact(h, h.App.S.History.TabRequest)
	if !h.shows("https://example.test/legacy") {
		t.Fatal("legacy entry details did not fall back to the stored draft")
	}
	if h.shows(h.App.S.History.SourceSent) {
		t.Fatal("legacy entry offered an as-sent toggle without a snapshot")
	}
}
