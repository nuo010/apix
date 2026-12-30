package gui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/gfx"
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

func sessionToggleTreeNode(t *testing.T, h *harness, collectionID, itemID string) {
	t.Helper()
	for i, node := range h.App.collections.visible {
		if node.collectionID != collectionID || node.id != itemID {
			continue
		}
		for _, hit := range h.D.Snapshot().Hits {
			if hit.ID == h.App.collections.tree.DisclosureID(i) {
				b := hit.Bounds
				authMust(t, h.D.Click(b.X+b.Width/2, b.Y+b.Height/2))
				requestRepaint(h)
				return
			}
		}
	}
	t.Fatal("tree disclosure not found")
}

func TestSessionRestoresNestedTreeStateWithoutTabs(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	col, err := svc.Collections.Create("Tree")
	authMust(t, err)
	parent, err := svc.Collections.AddFolder(col.ID, "", "Parent")
	authMust(t, err)
	child, err := svc.Collections.AddFolder(col.ID, parent.ID, "Child")
	authMust(t, err)
	r := model.NewRequest("nested")
	r.Name = "Nested request"
	_, err = svc.Collections.SaveRequest(col.ID, child.ID, r)
	authMust(t, err)
	h := newHarness(t, svc)
	h.App.EnableSessionRestore()
	sessionToggleTreeNode(t, h, col.ID, child.ID)
	sessionToggleTreeNode(t, h, col.ID, "")
	path, err := sessionFilePath()
	authMust(t, err)
	var saved sessionFile
	authMust(t, storage.ReadJSON(path, &saved))
	if len(saved.Tabs) != 0 || !slices.Equal(saved.ClosedTree, []string{col.ID + "/", col.ID + "/" + child.ID}) {
		t.Fatal("tree state without request tabs was not persisted")
	}
	cold := New(svc)
	cold.EnableSessionRestore()
	cold.refreshCollections()
	if len(cold.collections.visible) != 1 || !cold.collections.closed[col.ID+"/"] || !cold.collections.closed[col.ID+"/"+child.ID] {
		t.Fatal("first tree initialization discarded restored branches")
	}
	reopened := newHarness(t, svc)
	reopened.App.EnableSessionRestore()
	requestRepaint(reopened)
	if len(reopened.App.collections.visible) != 1 {
		t.Fatal("relaunch automatically expanded the collection")
	}
	sessionToggleTreeNode(t, reopened, col.ID, "")
	if !collectionsTreeHasItem(reopened, parent.ID) || collectionsTreeHasItem(reopened, child.ID) {
		t.Fatal("opening root also expanded a nested folder")
	}
	sessionToggleTreeNode(t, reopened, col.ID, parent.ID)
	if !collectionsTreeHasItem(reopened, child.ID) || collectionsTreeHasItem(reopened, r.ID) {
		t.Fatal("opening parent also expanded its child folder")
	}
	sessionToggleTreeNode(t, reopened, col.ID, child.ID)
	if !collectionsTreeHasItem(reopened, r.ID) {
		t.Fatal("nested request cannot be shown after reopening folder")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("fully expanded tree with no tabs retained a redundant session")
	}
}

func TestSessionTreeFilterDoesNotOverwriteCollapsedState(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	col, req := seedSavedRequest(t, svc, "Filter match", "https://example.test")
	h := newHarness(t, svc)
	h.App.EnableSessionRestore()
	h.App.OpenRequest(req, col.ID)
	requestRepaint(h)
	sessionToggleTreeNode(t, h, col.ID, "")
	h.typeInto(h.App.S.Collections.WorkspaceFilter, "Filter match")
	requestRepaint(h)
	if !collectionsTreeHasItem(h, req.ID) {
		t.Fatal("search did not reveal the request in a collapsed collection")
	}
	reopened := newHarness(t, svc)
	reopened.App.EnableSessionRestore()
	requestRepaint(reopened)
	if collectionsTreeHasItem(reopened, req.ID) || reopened.App.Active().Request.ID != req.ID {
		t.Fatal("search or active tab automatically expanded the restored collection")
	}
}

func TestSessionPrunesDeletedTreeBranches(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	col, err := svc.Collections.Create("Tree")
	authMust(t, err)
	folder, err := svc.Collections.AddFolder(col.ID, "", "Removed")
	authMust(t, err)
	h := newHarness(t, svc)
	h.App.EnableSessionRestore()
	sessionToggleTreeNode(t, h, col.ID, folder.ID)
	col, _ = svc.Collections.Get(col.ID)
	col.Items = nil
	authMust(t, svc.Collections.Save(col))
	requestRepaint(h)
	requestRepaint(h)
	if _, exists := h.App.collections.closed[col.ID+"/"+folder.ID]; exists || len(h.App.sessionSnapshot().ClosedTree) != 0 {
		t.Fatal("deleted branch remains in the saved tree state")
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

// TestSessionPersistsWorkspaceGeometry keeps the sidebar width and the window
// frame across launches; both reset to defaults without it.
func TestSessionPersistsWorkspaceGeometry(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	h := newHarness(t, svc)
	h.App.EnableSessionRestore()
	h.App.sideSplit.Pos = sidebarMinWidth + 20
	h.App.windowSize = gfx.Size{Width: 1100, Height: 760}
	h.App.persistSession()
	path, err := sessionFilePath()
	authMust(t, err)
	var saved sessionFile
	authMust(t, storage.ReadJSON(path, &saved))
	if saved.Sidebar != h.App.sideSplit.Pos || saved.WindowSize.Width != 1100 || saved.WindowSize.Height != 760 {
		t.Fatalf("workspace geometry was not persisted: %+v", saved)
	}
	cold := New(svc)
	cold.EnableSessionRestore()
	if cold.sideSplit.Pos != saved.Sidebar {
		t.Fatalf("sidebar width did not restore: got %v want %v", cold.sideSplit.Pos, saved.Sidebar)
	}
	if cfg := cold.Config(); cfg.Width != 1100 || cfg.Height != 760 {
		t.Fatalf("window size did not seed from the saved frame: %+v", cfg)
	}
}

// TestSessionRemembersGeometryOnTrayHide covers the macOS default: the close
// button hides the window instead of closing it, so the frame has to be taken
// while the close is requested or the next launch forgets the resize.
func TestSessionRemembersGeometryOnTrayHide(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	h := newHarness(t, svc)
	h.App.EnableSessionRestore()
	h.App.ConfigureSystemTray(&trayTestWindow{}, func(bool) bool { return true })
	h.App.handleCloseRequest(func() { t.Fatal("stay-in-tray setting closed the window") })
	if w := h.App.windowSize; w.Width != 1200 || w.Height != 800 {
		t.Fatalf("close request did not record the live frame: %+v", w)
	}
	path, err := sessionFilePath()
	authMust(t, err)
	var saved sessionFile
	authMust(t, storage.ReadJSON(path, &saved))
	if saved.WindowSize.Width != 1200 || saved.WindowSize.Height != 800 {
		t.Fatalf("geometry was not persisted when the window hid: %+v", saved)
	}
}

// TestSessionIgnoresUndersizedWindow guards a session written by a modified or
// older build: the shell falls back to the default frame instead of a window it
// cannot lay out.
func TestSessionIgnoresUndersizedWindow(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	dir, err := storage.Dir()
	authMust(t, err)
	session := sessionFile{
		Version:    sessionVersion,
		Active:     -1,
		WindowSize: gfx.Size{Width: 400, Height: 300},
		Sidebar:    sidebarMinWidth - 40,
	}
	authMust(t, storage.WriteJSON(filepath.Join(dir, "session.json"), session))
	cold := New(svc)
	cold.EnableSessionRestore()
	if cold.sideSplit.Pos != SidebarWidth {
		t.Fatalf("out-of-range sidebar width was restored: %v", cold.sideSplit.Pos)
	}
	if cfg := cold.Config(); cfg.Width != int(defaultWindowWidth) || cfg.Height != int(defaultWindowHeight) {
		t.Fatalf("out-of-range window size was restored: %+v", cfg)
	}
}
