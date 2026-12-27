package gui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/service/store"
)

func TestGlobalParametersEditorAndRequestOptOut(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APIX_HOME", dir)
	disk, err := store.Open(dir)
	authMust(t, err)
	svc := service.Services{Requests: request.New(), Collections: disk.Collections(), Environments: disk.Environments(), Settings: disk.Settings(), History: disk.History()}
	h := newHarness(t, svc)
	s, labels := &h.App.S.GlobalParameters, &h.App.S.Request
	h.click(s.Title)
	if h.App.Main != PageGlobalParameters || !h.shows(s.Description) {
		t.Fatal("global parameters page was not opened")
	}
	fill := func(label, value string) {
		envClickField(h, label)
		authMust(t, h.D.Type(value))
		h.pump()
	}
	fill(h.App.S.Common.Key, "shared")
	fill(h.App.S.Common.Value, "global")
	h.click(labels.BulkEdit)
	requestType(h, labels.BulkContent, "shared: changed", true)
	if got := svc.Settings.Get().GlobalParameters; got == nil || len(got.Params) != 1 || got.Params[0].Value != "global" {
		t.Fatalf("unapplied bulk edit altered saved parameters: %+v", got)
	}
	h.click(labels.BulkApply)
	h.click(labels.Headers)
	fill(h.App.S.Common.Key, "X-Global")
	fill(h.App.S.Common.Value, "present")
	h.click(labels.Body)
	h.click(labels.BodyMode)
	h.click("JSON")
	fill(labels.BodyText, `{"own":"global","source":"shared"}`)
	if slices.Contains(h.hitLabels(), labels.Save) {
		t.Fatal("global parameters still has a save button")
	}
	reopened, err := store.Open(dir)
	authMust(t, err)
	want := &model.GlobalParameters{
		Params:  []model.KV{{Key: "shared", Value: "changed"}},
		Headers: []model.KV{{Key: "X-Global", Value: "present"}},
		Body:    model.Body{Mode: model.BodyJSON, Text: `{"own":"global","source":"shared"}`},
	}
	if got := reopened.Settings().Get().GlobalParameters; !got.Equal(want) {
		t.Fatalf("reopened defaults = %+v", got)
	}

	seen := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen <- r.URL.RawQuery + "|" + r.Header.Get("X-Global") + "|" + string(b)
	}))
	defer srv.Close()
	col, err := svc.Collections.Create("Global defaults test")
	authMust(t, err)
	req := model.NewRequest("")
	req.Name, req.URL, req.Method = "Echo", srv.URL+"?shared=own", model.MethodPost
	req.Body = model.Body{Mode: model.BodyJSON, Text: `{"own":"request"}`}
	req, err = svc.Collections.SaveRequest(col.ID, "", req)
	authMust(t, err)
	h.click(h.App.S.Shell.APIs)
	h.App.OpenRequest(req, col.ID)
	h.pump()
	tab := h.App.Active()
	send := func(want string) {
		t.Helper()
		h.click(labels.Send)
		h.waitFor("HTTP response", func() bool { return !tab.Sending })
		if tab.Response == nil || tab.Err != "" {
			t.Fatalf("send failed: %q (%q)", tab.Err, tab.ErrDetail)
		}
		select {
		case got := <-seen:
			if got != want {
				t.Fatalf("received %q, want %q", got, want)
			}
		default:
			t.Fatal("no request reached the server")
		}
	}
	send(`shared=own|present|{"own":"request","source":"shared"}`)
	h.click(labels.Headers)
	h.pump()
	if !h.shows(s.InheritedHelp) {
		t.Fatal("inherited global header row is not shown in the request table")
	}
	h.click(labels.Settings)
	h.click(s.DisableInheritance)
	if !tab.Request.DisableGlobalParameters || !tab.Dirty {
		t.Fatal("request did not opt out")
	}
	h.click(labels.Headers)
	h.pump()
	if h.shows(s.InheritedHelp) {
		t.Fatal("inherited rows are still shown after opting out")
	}
	h.click(labels.Settings)
	h.click(labels.Save)
	reopened, err = store.Open(dir)
	authMust(t, err)
	col, _ = reopened.Collections().Get(col.ID)
	if item := model.FindItem(col.Items, req.ID); item == nil || !item.Request.DisableGlobalParameters || len(item.Request.Headers) != 0 || item.Request.Body.Text != req.Body.Text {
		t.Fatalf("saved request was not preserved: %+v", item)
	}
	send(`shared=own||{"own":"request"}`)
}

func TestGlobalParametersGhostRowToggle(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APIX_HOME", dir)
	disk, err := store.Open(dir)
	authMust(t, err)
	svc := service.Services{Requests: request.New(), Collections: disk.Collections(), Environments: disk.Environments(), Settings: disk.Settings(), History: disk.History()}
	h := newHarness(t, svc)
	s, labels, common := &h.App.S.GlobalParameters, &h.App.S.Request, &h.App.S.Common
	h.click(s.Title)
	fill := func(label, value string) {
		envClickField(h, label)
		authMust(t, h.D.Type(value))
		h.pump()
	}
	fill(common.Key, "shared")
	fill(common.Value, "global")
	h.click(labels.Headers)
	fill(common.Key, "X-Global")
	fill(common.Value, "present")

	col, err := svc.Collections.Create("Ghost rows")
	authMust(t, err)
	req := model.NewRequest("")
	req.Name, req.URL, req.Method = "Echo", "https://api.invalid/x", model.MethodGet
	req, err = svc.Collections.SaveRequest(col.ID, "", req)
	authMust(t, err)
	h.App.OpenRequest(req, col.ID)
	h.pump()
	tab := h.App.Active()
	ed := h.App.requestTab(tab)

	// Before any opt-out the inherited rows appear checked.
	params, headers, _ := h.App.globalInheritedRows(tab)
	if len(params) != 1 || params[0].Key != "shared" || params[0].Disabled {
		t.Fatalf("inherited params = %+v", params)
	}
	if len(headers) != 1 || headers[0].Key != "X-Global" || headers[0].Disabled {
		t.Fatalf("inherited headers = %+v", headers)
	}
	// Unchecking a header ghost row records the omission but keeps it visible.
	ed.headers.onGhostToggle("X-Global", false)
	if !tab.Dirty || !tab.Request.OmitsHeader("X-Global") {
		t.Fatalf("header omission not recorded: %+v", tab.Request.OmittedHeaders)
	}
	if _, headers, _ = h.App.globalInheritedRows(tab); len(headers) != 1 || !headers[0].Disabled {
		t.Fatalf("omitted header should stay visible unchecked: %+v", headers)
	}
	ed.params.onGhostToggle("shared", false)
	if !tab.Request.OmitsParam("shared") {
		t.Fatal("param omission not recorded")
	}
	// Re-checking clears the omission.
	ed.headers.onGhostToggle("X-Global", true)
	if tab.Request.OmitsHeader("X-Global") {
		t.Fatal("re-enabling did not clear the header omission")
	}
}
