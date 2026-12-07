package gui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
)

func seedSavedRequest(t *testing.T, svc service.Services, name, url string) (model.Collection, model.Request) {
	t.Helper()
	col, err := svc.Collections.Create("Demo")
	if err != nil {
		t.Fatal(err)
	}
	req := model.NewRequest(name)
	req.Name, req.URL = name, url
	col.Items = append(col.Items, model.Item{Type: model.ItemRequest, ID: req.ID, Name: req.Name, Request: &req})
	if err := svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	return col, req
}

func TestSessionRestoresSavedAndDraftTabs(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	col, saved := seedSavedRequest(t, svc, "One", "https://one.test/api")

	h := newHarness(t, svc)
	h.App.EnableSessionRestore()
	h.App.OpenRequest(saved, col.ID)
	draft := h.App.NewTab()
	draft.Request.URL = "https://user:pass@draft.test/x"
	draft.Request.Auth = model.Auth{Type: model.AuthBearer, Token: "draft-secret"}
	draft.Request.Headers = []model.KV{{Key: "Authorization", Value: "Bearer draft-secret"}, {Key: "X-Keep", Value: "yes"}}
	draft.Dirty = true
	h.App.active = 0
	requestRepaint(h)

	path, err := sessionFilePath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("session not written: %v", err)
	}
	if !strings.Contains(string(data), "draft-secret") || !strings.Contains(string(data), "user:pass") {
		t.Fatalf("session dropped draft credentials: %s", data)
	}

	restored := New(svc)
	restored.EnableSessionRestore()
	tabs := restored.Tabs()
	if len(tabs) != 2 || restored.active != 0 {
		t.Fatalf("tabs = %d active = %d, want 2/0", len(tabs), restored.active)
	}
	if tabs[0].Request.ID != saved.ID || tabs[0].Request.URL != saved.URL || tabs[0].CollectionID != col.ID || tabs[0].Dirty {
		t.Fatalf("saved tab = %#v", tabs[0])
	}
	if !tabs[1].Dirty || tabs[1].Request.Auth.Type != model.AuthBearer || tabs[1].Request.Auth.Token != "draft-secret" ||
		tabs[1].Request.URL != "https://user:pass@draft.test/x" || len(tabs[1].Request.Headers) != 2 ||
		tabs[1].Request.Headers[0].Value != "Bearer draft-secret" {
		t.Fatalf("draft tab lost credentials: %#v", tabs[1].Request)
	}
}

func TestSessionRestoresLastResponseForEachOpenTab(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APIX_HOME", dir)
	svc := fake.New()
	col, saved := seedSavedRequest(t, svc, "Saved", "https://saved.test/")
	draftURL := "https://draft.test/"
	responses := map[string]model.Response{
		saved.URL: {StatusCode: 200, Status: "200 OK", Proto: "HTTP/2.0", Body: []byte(strings.Repeat("完整正文", 4096)),
			Headers: []model.KV{{Key: "X-Test", Value: "saved"}}, Redirects: []model.RedirectHop{{StatusCode: 302}}},
		draftURL: {StatusCode: 400, Status: "400 Bad Request", Body: []byte{0, 255, 128}},
	}
	var sends atomic.Int32
	svc.Requests.(*fake.Requests).Fn = func(_ context.Context, req model.Request) (model.Response, error) {
		sends.Add(1)
		return responses[req.URL], nil
	}
	h := newHarness(t, svc)
	h.App.EnableSessionRestore()
	h.App.OpenRequest(saved, col.ID)
	first := h.App.Active()
	second := h.App.NewTab()
	second.Request.URL, second.Dirty = draftURL, true
	for _, tab := range []*Tab{first, second} {
		tab.Request.Options.CaptureHistory = model.ToggleOff
		h.App.active = h.App.requestTabIndex(tab.ID)
		requestRepaint(h)
		h.click(h.App.S.Request.Send)
		h.waitFor("response for "+tab.Request.URL, func() bool { return tab.Response != nil })
	}
	if len(svc.History.List()) != 0 {
		t.Fatal("test unexpectedly relied on history")
	}
	firstID := h.App.session.responses[first.ID].fileID
	first.Response = nil
	h.App.persistSession()

	reopened := newHarness(t, svc)
	reopened.App.EnableSessionRestore()
	requestRepaint(reopened)
	tabs := reopened.App.Tabs()
	if len(tabs) != 2 || reopened.App.Active() != tabs[1] {
		t.Fatal("did not restore both tabs and the active tab")
	}
	for _, tab := range tabs {
		want := responses[tab.Request.URL]
		if tab.Response == nil || !reflect.DeepEqual(*tab.Response, want) {
			t.Fatalf("response for %s was not restored in full", tab.Request.URL)
		}
	}
	if sends.Load() != 2 {
		t.Fatal("relaunch sent a request")
	}
	reopened.App.CloseTab(0)
	reopened.App.persistSession()
	if _, err := os.Stat(sessionResponsePath(filepath.Join(dir, "session.json"), firstID)); !os.IsNotExist(err) {
		t.Fatalf("closed tab's response file remains: %v", err)
	}
}

func TestSessionSkipsDeletedSavedRequest(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	col, saved := seedSavedRequest(t, svc, "Gone", "https://gone.test")

	h := newHarness(t, svc)
	h.App.EnableSessionRestore()
	h.App.OpenRequest(saved, col.ID)
	requestRepaint(h)

	col.Items = nil
	if err := svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	restored := New(svc)
	restored.EnableSessionRestore()
	if tabs := restored.Tabs(); len(tabs) != 1 || tabs[0].Request.URL != "" || tabs[0].Dirty {
		t.Fatalf("deleted tab was restored: %#v", tabs)
	}
}

func TestSessionDropsPristineBlankTab(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APIX_HOME", dir)
	h := newHarness(t, fake.New())
	h.App.EnableSessionRestore()
	requestRepaint(h)
	if _, err := os.Stat(filepath.Join(dir, "session.json")); !os.IsNotExist(err) {
		t.Fatalf("blank startup tab was persisted: %v", err)
	}
}
