package gui

import (
	"slices"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/store"
)

func TestGlobalEnvironmentAcrossTabsCollectionsAndSave(t *testing.T) {
	svc, dir := importRegressionServices(t)
	svc.Requests = fake.New().Requests
	dev := model.Environment{ID: "shared-dev", Name: "Development", Variables: []model.KV{{Key: "host", Value: "dev.example.test"}}}
	stage := model.Environment{ID: "shared-stage", Name: "Staging", Variables: []model.KV{{Key: "host", Value: "stage.example.test"}}}
	private := model.Environment{Version: model.SchemaVersion, ID: stage.ID, Name: "Private staging", Variables: []model.KV{{Key: "host", Value: "private.example.test"}}}
	authMust(t, svc.Environments.Save(dev))
	authMust(t, svc.Environments.Save(stage))
	settings := svc.Settings.Get()
	settings.PersistScriptVars = true
	fallback, err := svc.Environments.Create("Default")
	authMust(t, err)
	settings.DefaultEnvID = fallback.ID
	authMust(t, svc.Settings.Save(settings))
	first, err := svc.Collections.Create("First collection")
	authMust(t, err)
	second, err := svc.Collections.Create("Second collection")
	authMust(t, err)
	first.EnvironmentScope = &model.CollectionEnvironmentScope{ActiveID: private.ID, VisibleIDs: []string{}, Local: []model.Environment{private}}
	second.EnvironmentScope = &model.CollectionEnvironmentScope{ActiveID: dev.ID}
	first.Variables = []model.KV{{Key: "path", Value: "first"}}
	second.Variables = []model.KV{{Key: "path", Value: "second"}}
	authMust(t, svc.Collections.Save(first))
	authMust(t, svc.Collections.Save(second))
	for _, col := range []model.Collection{first, second} {
		req := model.NewRequest(col.ID + "-request")
		req.Name, req.URL = col.Name+" request", "https://{{host}}/{{path}}"
		_, err := svc.Collections.SaveRequest(col.ID, "", req)
		authMust(t, err)
	}
	h := newHarness(t, svc)
	received := envCaptureRequests(h)
	assertPicker := func(name string) {
		t.Helper()
		for _, label := range h.D.Snapshot().Labels {
			if label.Bounds.Y < TitlebarHeight && label.Value == name {
				return
			}
		}
		t.Fatalf("titlebar did not show %q", name)
	}
	assertURL := func(want string) {
		t.Helper()
		if got := envSend(h, received).URL; got != want {
			t.Fatalf("sent URL = %q, want %q", got, want)
		}
	}
	envSelect(h, dev.Name)
	h.click(first.Name + " request")
	assertPicker(dev.Name)
	assertURL("https://dev.example.test/first")
	h.click(second.Name + " request")
	assertPicker(dev.Name)
	assertURL("https://dev.example.test/second")
	firstTab := tabsBarHit(t, h, first.Name+" request").Bounds
	authMust(t, h.D.Click(firstTab.X+firstTab.Width/2, firstTab.Y+firstTab.Height/2))
	if h.App.Active().CollectionID != first.ID {
		t.Fatal("did not switch back to the first collection's tab")
	}
	assertPicker(dev.Name)
	envSelect(h, stage.Name)
	assertPicker(stage.Name)
	h.App.Active().Request.TestScript = `pm.environment.set("written", "yes");`
	assertURL("https://stage.example.test/first")
	h.click(second.Name + " request")
	assertPicker(stage.Name)
	assertURL("https://stage.example.test/second")

	h.click(h.App.S.Tabs.New)
	draft := h.App.Active()
	if draft.CollectionID != "" {
		t.Fatal("did not open an unfiled request")
	}
	assertPicker(stage.Name)
	draft.Request.Name, draft.Request.URL = "Unsaved request", "https://{{host}}/draft"
	requestRepaint(h)
	assertURL("https://stage.example.test/draft")
	h.click(h.App.S.Request.Save)
	destination := h.App.collections.saveCollection
	collectionsOption(h, h.App.S.Collections.Save)
	if destination == "" || draft.CollectionID != destination {
		t.Fatal("draft was not saved to a collection")
	}
	assertPicker(stage.Name)
	assertURL("https://stage.example.test/draft")

	reopened, err := store.Open(dir)
	authMust(t, err)
	storedFirst, _ := reopened.Collections().Get(first.ID)
	storedSecond, _ := reopened.Collections().Get(second.ID)
	if !storedFirst.EnvironmentScope.Equal(first.EnvironmentScope) || !storedSecond.EnvironmentScope.Equal(second.EnvironmentScope) {
		t.Fatal("global selection or script changed collection environment data")
	}
	storedStage, _ := reopened.Environments().Get(stage.ID)
	if reopened.Settings().Get().ActiveEnvID != stage.ID || !slices.Contains(storedStage.Variables, model.KV{Key: "written", Value: "yes"}) {
		t.Fatal("global selection or script writeback did not persist")
	}
	envSelect(h, fallback.Name)
	assertPicker(fallback.Name)
	h.click(second.Name + " request")
	assertPicker(fallback.Name)
	if svc.Settings.Get().ActiveEnvID != fallback.ID || len(h.App.Vars()) != 1 {
		t.Fatal("empty default environment did not leave only collection variables")
	}
}

func TestImportedCollectionOnlyEnvironmentAvailableInRunner(t *testing.T) {
	h := newHarness(t)
	owner, err := h.Svc.Collections.Create("Owner")
	authMust(t, err)
	other, err := h.Svc.Collections.Create("Other")
	authMust(t, err)
	private := model.Environment{ID: "owner-sandbox", Name: "Owner sandbox", Variables: []model.KV{{Key: "scope", Value: "owner-only"}}}
	owner.EnvironmentScope = &model.CollectionEnvironmentScope{ActiveID: private.ID, Local: []model.Environment{private}}
	authMust(t, h.Svc.Collections.Save(owner))
	h.App.openCollectionSettings(collectionNode{collectionID: owner.ID}, collectionSettingsGeneral)
	requestRepaint(h)
	h.click(h.App.S.Env.SelectEnvironment)
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == private.Name {
			t.Fatal("global picker offered a private environment")
		}
	}
	h.App.openCollectionRunner(other.ID)
	if slices.Contains(h.App.collections.runner.environmentIDs, private.ID) {
		t.Fatal("different collection's runner offered a private environment")
	}
	h.App.dismissCollectionRunner()
	h.App.openCollectionRunner(owner.ID)
	if !slices.Contains(h.App.collections.runner.environmentIDs, private.ID) {
		t.Fatal("owning collection's runner omitted a private environment")
	}
	h.App.dismissCollectionRunner()
}
