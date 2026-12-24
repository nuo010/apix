package gui

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/mockserver"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
)

func TestMockServerPageEmptyCreateConflictLogsAndStop(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	enableAllExperimentalRail(t, h)
	h.click(h.App.S.MockServer.Title)
	h.pump()
	if h.App.Main != PageMockServer {
		t.Fatal("did not open the mock page")
	}
	if !h.shows(h.App.S.MockServer.EmptyTitle) {
		t.Fatal("empty state title was not shown")
	}
	if len(h.App.mockserver.servers) != 0 {
		t.Fatalf("expected no servers, got %d", len(h.App.mockserver.servers))
	}

	h.click(h.App.S.MockServer.NewServer)
	h.pump()
	if len(h.App.mockserver.servers) != 1 || h.App.mockserver.selectedID == "" {
		t.Fatalf("create did not select a server: %+v", h.App.mockserver.servers)
	}
	if h.shows(h.App.S.MockServer.EmptyTitle) {
		t.Fatal("empty state stayed after create")
	}

	h.click(h.App.S.MockServer.AddRoute)
	h.pump()
	if !h.shows("GET") || !h.shows("/ping") || !h.shows("200") || !h.shows(h.App.S.MockServer.ModeStatic) || !h.shows(h.App.S.MockServer.SourceManual) {
		t.Fatal("route table is missing method, path, status, mode, or source")
	}

	h.App.mockserver.portText = "nope"
	h.click(h.App.S.MockServer.Start)
	h.pump()
	if _, running := h.App.mockserver.mgr.Running(h.App.mockserver.selectedID); running {
		t.Fatal("invalid port started the server")
	}

	h.App.mockserver.portText = "0"
	h.click(h.App.S.MockServer.Start)
	h.pump()
	addr, running := h.App.mockserver.mgr.Running(h.App.mockserver.selectedID)
	if !running || addr == "" {
		t.Fatal("server did not start")
	}
	t.Cleanup(h.App.mockserver.mgr.StopAll)

	client := &http.Client{Timeout: time.Second}
	resp, err := client.Get("http://" + addr + "/ping")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || strings.TrimSpace(string(body)) != `{"ok":true}` {
		t.Fatalf("live /ping status=%d body=%s", resp.StatusCode, body)
	}
	miss, err := client.Get("http://" + addr + "/missing")
	if err != nil {
		t.Fatal(err)
	}
	miss.Body.Close()
	if miss.StatusCode != http.StatusNotFound {
		t.Fatalf("live miss status=%d", miss.StatusCode)
	}

	h.click(h.App.S.MockServer.TabLogs)
	h.pump()
	if !h.shows("/ping") || !h.shows("200") || !h.shows("/missing") || !h.shows("404") || !h.shows(h.App.S.MockServer.HitYes) {
		t.Fatal("running log table did not show the calls")
	}
	h.click(h.App.S.MockServer.ClearLogs)
	h.pump()
	if !h.shows(h.App.S.MockServer.NoLogs) {
		t.Fatal("clear did not empty the log table")
	}

	h.click(h.App.S.MockServer.Stop)
	h.pump()
	if _, still := h.App.mockserver.mgr.Running(h.App.mockserver.selectedID); still {
		t.Fatal("stop left the server running")
	}
	if _, err := client.Get("http://" + addr + "/ping"); err == nil {
		t.Fatal("stopped address still accepted a connection")
	}

	h.click(h.App.S.MockServer.Routes)
	h.pump()
	h.click(h.App.S.MockServer.AddRoute)
	h.pump()
	if !h.shows(h.App.S.MockServer.Conflict) {
		t.Fatal("two GET /ping routes did not show a conflict")
	}

	h.click(h.App.S.MockServer.Delete)
	h.pump()
	if len(h.App.mockserver.servers) == 0 {
		t.Fatal("delete removed the server without asking")
	}
	h.click(h.App.S.Common.Delete)
	h.pump()
	if len(h.App.mockserver.servers) != 0 || !h.shows(h.App.S.MockServer.EmptyTitle) {
		t.Fatalf("delete did not return to the empty state, servers=%d", len(h.App.mockserver.servers))
	}
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == h.App.S.MockServer.Delete {
			t.Fatal("delete stayed available with no servers")
		}
	}
}

func TestMockServerCollectionRouteRefreshesPath(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	h := newHarness(t)
	enableAllExperimentalRail(t, h)
	req := model.NewRequest("req-linked")
	req.Name = "Linked"
	req.Method = model.MethodGet
	req.URL = "{{base}}/old"
	if err := h.Svc.Collections.Save(model.Collection{
		Version: model.SchemaVersion,
		ID:      "col-linked",
		Name:    "Linked",
		Items:   []model.Item{{ID: req.ID, Name: req.Name, Type: model.ItemRequest, Request: &req}},
	}); err != nil {
		t.Fatal(err)
	}

	h.click(h.App.S.MockServer.Title)
	h.click(h.App.S.MockServer.NewServer)
	h.pump()
	h.App.mockserver.draft.CollectionIDs = []string{"col-linked"}
	h.App.mockserver.draft.Routes = []mockserver.Route{{
		ID: "manual", Name: "Manual", Method: "POST", Path: "/keep",
		Examples: []mockserver.ResponseExample{{Name: "OK", StatusCode: 201, Default: true}},
	}}
	h.click(h.App.S.MockServer.Refresh)
	h.pump()
	if !h.shows("/old") || !h.shows(h.App.S.MockServer.SourceCollection) || !h.shows("/keep") || !h.shows(h.App.S.MockServer.SourceManual) {
		t.Fatalf("collection and manual routes were not both shown: %+v", h.App.mockserver.draft.Routes)
	}

	req.URL = "{{base}}/fresh"
	if err := h.Svc.Collections.Save(model.Collection{
		Version: model.SchemaVersion,
		ID:      "col-linked",
		Name:    "Linked",
		Items:   []model.Item{{ID: req.ID, Name: req.Name, Type: model.ItemRequest, Request: &req}},
	}); err != nil {
		t.Fatal(err)
	}
	h.click(h.App.S.MockServer.Refresh)
	h.pump()
	if !h.shows("/fresh") || !h.shows("/keep") {
		t.Fatal("refresh did not update the collection path or dropped the manual route")
	}
	if h.shows("/old") {
		t.Fatal("old collection path was left behind")
	}
}
