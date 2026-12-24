package gui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/store"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func workspaceStore(t *testing.T) *store.Store {
	t.Helper()
	dir, err := storage.Dir()
	authMust(t, err)
	disk, err := store.Open(dir)
	authMust(t, err)
	if errs := disk.LoadErrors(); len(errs) > 0 {
		t.Fatalf("store load errors: %v", errs)
	}
	return disk
}

func startCollectionWorkspace(t *testing.T) *harness {
	t.Helper()
	disk := workspaceStore(t)
	svc := fake.New()
	svc.Collections, svc.Environments = disk.Collections(), disk.Environments()
	svc.Settings, svc.History = disk.Settings(), disk.History()
	svc.Requests.(*fake.Requests).Fn = func(context.Context, model.Request) (model.Response, error) {
		t.Error("collection workspace sent a request")
		return model.Response{}, nil
	}
	a := New(svc)
	authMust(t, a.InitializeCollectionWorkspace())
	config := a.Config()
	config.Width, config.Height = 960, 600
	driver, err := app.NewDriver(config, nil)
	authMust(t, err)
	t.Cleanup(driver.Close)
	h := &harness{t: t, App: a, Svc: svc, D: driver}
	studioResize(t, h, config.Width, config.Height)
	return h
}

func workspaceInSidebar(h *harness, bounds gfx.Rect) bool {
	return bounds.X >= RailWidth && bounds.X < RailWidth+h.App.sideSplit.Pos && bounds.Y >= TitlebarHeight
}

func workspaceSidebarShows(h *harness, text string) bool {
	var painted strings.Builder
	for _, label := range h.D.Snapshot().Labels {
		if workspaceInSidebar(h, label.Bounds) {
			painted.WriteString(strings.Join(strings.Fields(label.Value), ""))
		}
	}
	return strings.Contains(painted.String(), strings.Join(strings.Fields(text), ""))
}

func workspaceHasSidebarHit(h *harness, label string) bool {
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label && !hit.Container && workspaceInSidebar(h, hit.Bounds) {
			return true
		}
	}
	return false
}

func workspaceAssertFocus(h *harness, name string) {
	h.t.Helper()
	if !workspaceHasSidebarHit(h, name) {
		h.t.Fatalf("request tree is missing %q", name)
	}
}

func workspaceFixtureRequest(t *testing.T, disk *store.Store, collection, name string) (model.Collection, model.Request) {
	t.Helper()
	col, err := disk.Collections().Create(collection)
	authMust(t, err)
	request := model.NewRequest(storage.NewID())
	request.Name, request.URL = name, "https://example.invalid/"+request.ID
	request, err = disk.Collections().SaveRequest(col.ID, "", request)
	authMust(t, err)
	return col, request
}

func TestCollectionWorkspaceFreshInstallAndRestart(t *testing.T) {
	for _, locale := range []struct{ language, collection, environment string }{{"zh", "我的请求", "默认环境"}, {"en", "My requests", "Default environment"}} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(locale.language+"/"+theme, func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv(storage.EnvHome, dir)
				want := model.DefaultSettings()
				want.Language, want.Theme = locale.language, theme
				if want != model.DefaultSettings() {
					authMust(t, workspaceStore(t).Settings().Save(want))
				}
				h := startCollectionWorkspace(t)
				cols := h.Svc.Collections.List()
				if len(cols) != 1 || cols[0].ID == "" || cols[0].Name != locale.collection || len(cols[0].Items) != 0 {
					t.Fatalf("first launch collections = %+v, want one empty %q", cols, locale.collection)
				}
				if h.App.Dark() != (theme == "dark") || h.App.Section != SectionAPIs || h.App.Main != PageWorkbench {
					t.Fatal("first launch did not show the workbench in the chosen theme")
				}
				workspaceAssertFocus(h, locale.collection)
				if tab := h.App.Active(); len(h.App.Tabs()) != 1 || tab.CollectionID != "" || tab.Dirty || tab.Request.Method != model.MethodGet {
					t.Fatalf("seeding changed the blank startup tab: %+v", tab)
				}
				assertTabsEditorURL(t, h, "")
				envs := h.Svc.Environments.List()
				if len(envs) != 1 || envs[0].ID == "" || envs[0].Name != locale.environment || len(envs[0].Variables) != 0 {
					t.Fatalf("first launch environments = %+v, want one empty %q", envs, locale.environment)
				}
				want.CollectionWorkspaceInitialized = true
				want.DefaultEnvID, want.ActiveEnvID = envs[0].ID, envs[0].ID
				if got := h.Svc.Settings.Get(); got != want || len(h.Svc.History.List()) != 0 {
					t.Fatalf("seeding changed unrelated settings or history: %+v", got)
				}
				beforeRestart := researchDisk(t, dir)
				h.D.Close()
				h = startCollectionWorkspace(t)
				if !reflect.DeepEqual(h.Svc.Collections.List(), cols) || !reflect.DeepEqual(researchDisk(t, dir), beforeRestart) {
					t.Fatalf("restart changed the seeded store: %+v", h.Svc.Collections.List())
				}
				workspaceAssertFocus(h, locale.collection)
			})
		}
	}
}

func TestCollectionWorkspaceRestoresDefaultWithoutChangingValidSelection(t *testing.T) {
	for _, defaultID := range []string{"", "missing", "default"} {
		for _, activeID := range []string{"", "missing", "dev"} {
			t.Run(defaultID+"/"+activeID, func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv(storage.EnvHome, dir)
				disk := workspaceStore(t)
				fallback := model.Environment{Version: model.SchemaVersion, ID: "default", Name: "默认环境", Variables: []model.KV{{Key: "host", Value: "default.example.test"}}}
				authMust(t, disk.Environments().Save(fallback))
				authMust(t, disk.Environments().Save(model.Environment{Version: model.SchemaVersion, ID: "dev", Name: "Development"}))
				settings := disk.Settings().Get()
				settings.CollectionWorkspaceInitialized = true
				settings.DefaultEnvID, settings.ActiveEnvID = defaultID, activeID
				authMust(t, disk.Settings().Save(settings))
				h := startCollectionWorkspace(t)
				wantActive := activeID
				if activeID != "dev" {
					wantActive = fallback.ID
				}
				got := h.Svc.Settings.Get()
				if got.DefaultEnvID != fallback.ID || got.ActiveEnvID != wantActive || len(h.Svc.Environments.List()) != 2 {
					t.Fatalf("default selection or existing environments changed: %+v", got)
				}
				if stored, _ := h.Svc.Environments.Get(fallback.ID); !reflect.DeepEqual(stored, fallback) {
					t.Fatal("default environment variables changed")
				}
				beforeRestart := researchDisk(t, dir)
				h.D.Close()
				h = startCollectionWorkspace(t)
				if h.Svc.Settings.Get() != got || !reflect.DeepEqual(researchDisk(t, dir), beforeRestart) {
					t.Fatal("restart changed the environment selection or stored data")
				}
			})
		}
	}
}

func TestCollectionWorkspaceMigratesLegacyStore(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(storage.EnvHome, dir)
	disk := workspaceStore(t)
	col, request := workspaceFixtureRequest(t, disk, "Legacy API", "Existing request")
	env, err := disk.Environments().Create("Staging")
	authMust(t, err)
	authMust(t, disk.History().Add(model.HistoryEntry{Request: request, StatusCode: 200}))
	legacy := `{"version":1,"theme":"dark","language":"en","activeEnvId":"` + env.ID + `","onboardingCompleted":true,"historyLimit":17,"requestTimeoutSec":12,"noFollowRedirects":true,"insecureTls":true}`
	authMust(t, os.WriteFile(filepath.Join(dir, "settings.json"), []byte(legacy), 0o600))
	before := researchDisk(t, dir)

	h := startCollectionWorkspace(t)
	workspaceAssertFocus(h, col.Name)
	if !workspaceHasSidebarHit(h, request.Name) {
		t.Fatal("existing request disappeared from the workspace")
	}
	want := model.Settings{
		Version: model.SchemaVersion, Theme: "dark", Language: "en", ActiveEnvID: env.ID,
		OnboardingCompleted: true, HistoryLimit: 17, RequestTimeoutSec: 12, NoFollowRedirects: true, InsecureTLS: true,
		CollectionWorkspaceInitialized: true, DefaultEnvID: h.Svc.Settings.Get().DefaultEnvID,
	}
	if fallback, ok := h.Svc.Environments.Get(want.DefaultEnvID); !ok || fallback.Name != h.App.S.Env.DefaultName {
		t.Fatal("legacy workspace did not gain a default environment")
	}
	if got := h.Svc.Settings.Get(); got != want {
		t.Fatalf("migrated settings = %+v, want %+v", got, want)
	}
	after := researchDisk(t, dir)
	before["settings.json"] = after["settings.json"]
	defaultFile := filepath.Join("environments", want.DefaultEnvID+".json")
	before[defaultFile] = after[defaultFile]
	if !reflect.DeepEqual(after, before) {
		t.Fatal("migration modified existing data beyond settings and the default environment")
	}
	h.D.Close()
	h = startCollectionWorkspace(t)
	if h.Svc.Settings.Get() != want || !reflect.DeepEqual(researchDisk(t, dir), after) {
		t.Fatal("reopening migrated data did not preserve settings and files")
	}
}

func TestCollectionWorkspaceGlobalSearchAndSaveInCurrentNamespace(t *testing.T) {
	t.Setenv(storage.EnvHome, t.TempDir())
	disk := workspaceStore(t)
	first, _ := workspaceFixtureRequest(t, disk, "Commerce", "List accounts")
	second, remote := workspaceFixtureRequest(t, disk, "Inventory", "Find stock")
	folder, err := disk.Collections().AddFolder(second.ID, "", "Incoming")
	authMust(t, err)
	h := startCollectionWorkspace(t)
	workspaceAssertFocus(h, first.Name)
	if !workspaceHasSidebarHit(h, remote.Name) {
		t.Fatal("saved request should be visible without switching")
	}
	searchOpen(t, h)
	searchType(t, h, remote.Name)
	if !searchHasHit(h, remote.Name) {
		t.Fatal("global search hid a request in another collection")
	}
	searchKey(t, h, gfx.KeyEnter)
	workspaceAssertFocus(h, second.Name)
	if tab := h.App.Active(); tab.CollectionID != second.ID || tab.Request.ID != remote.ID {
		t.Fatal("global search did not open the other collection's request")
	}
	workspaceAssertFocus(h, second.Name)
	h.App.collections.selected = collectionNode{collectionID: second.ID, id: folder.ID, branch: true}
	draft := h.App.NewTab()
	const draftURL = "https://example.invalid/new-stock"
	requestType(h, h.App.S.Request.URL, draftURL, false)
	h.click(h.App.S.Request.Save)
	text := h.App.S.Collections
	collectionsReplace(h, text.Name, "Create stock")
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Layer > 0 && (hit.Label == text.Collection || hit.Role == gfx.RoleCheckbox) {
			t.Fatalf("save dialog offered a namespace control: %q", hit.Label)
		}
	}
	collectionsOption(h, folder.Name)
	collectionsOption(h, text.Save)
	h.pump()
	if draft.Dirty || draft.CollectionID != second.ID || h.App.Active() != draft {
		t.Fatal("saving into the other collection did not update the active draft")
	}
	workspaceAssertFocus(h, second.Name)
	if !workspaceHasSidebarHit(h, "Create stock") {
		t.Fatal("saved request did not appear in the destination tree")
	}
	requestID := draft.Request.ID
	h.D.Close()
	reopened := workspaceStore(t)
	source, _ := reopened.Collections().Get(first.ID)
	target, _ := reopened.Collections().Get(second.ID)
	if model.FindItem(source.Items, requestID) != nil {
		t.Fatal("save also persisted the request in the originally focused collection")
	}
	parent := model.FindItem(target.Items, folder.ID)
	if parent == nil || len(parent.Items) != 1 || parent.Items[0].ID != requestID || parent.Items[0].Request == nil || parent.Items[0].Request.URL != draftURL {
		t.Fatalf("reopened destination folder did not contain the saved request: %+v", parent)
	}
}

func TestCollectionWorkspaceDeletionFallsBackAndStaysEmpty(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(storage.EnvHome, dir)
	h := startCollectionWorkspace(t)
	seedName := h.App.S.Collections.WorkspaceDefaultName
	first := collectionsCreate(h, "Archive")
	workspaceAssertFocus(h, first.Name)
	collectionsCreate(h, "Billing")
	workspaceAssertFocus(h, "Billing")
	remove := func(name string) {
		collectionsContext(h, name, h.App.S.Collections.Delete)
		collectionsOption(h, h.App.S.Collections.Delete)
		h.pump()
		if workspaceHasSidebarHit(h, name) {
			t.Fatalf("deleted collection %q is still in the tree", name)
		}
	}
	remove("Billing")
	workspaceAssertFocus(h, first.Name)
	h.D.Close()
	h = startCollectionWorkspace(t)
	workspaceAssertFocus(h, first.Name)
	remove(first.Name)
	workspaceAssertFocus(h, seedName)
	remove(seedName)
	assertEmpty := func() {
		text := h.App.S.Collections
		if len(h.Svc.Collections.List()) != 0 || !workspaceSidebarShows(h, text.WorkspaceEmpty) ||
			!workspaceHasSidebarHit(h, text.Add) {
			t.Fatalf("empty workspace did not show create and import actions: %v", h.hitLabels())
		}
	}
	assertEmpty()
	afterDeletion := researchDisk(t, dir)
	h.D.Close()
	h = startCollectionWorkspace(t)
	assertEmpty()
	if !reflect.DeepEqual(researchDisk(t, dir), afterDeletion) {
		t.Fatal("restart recreated the last deleted collection or changed the empty store")
	}
}
