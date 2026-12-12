package gui

import (
	"slices"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/store"
)

func TestCollectionEnvironmentSelectionAndVisibilityPersist(t *testing.T) {
	svc, dir := importRegressionServices(t)
	global := model.Environment{ID: "shared-dev", Name: "Development", Variables: []model.KV{{Key: "host", Value: "dev.example.test"}}}
	other := model.Environment{ID: "shared-stage", Name: "Staging", Variables: []model.KV{{Key: "host", Value: "stage.example.test"}}}
	authMust(t, svc.Environments.Save(global))
	authMust(t, svc.Environments.Save(other))
	settings := svc.Settings.Get()
	settings.Language, settings.ActiveEnvID = "en", global.ID
	authMust(t, svc.Settings.Save(settings))
	first, err := svc.Collections.Create("First workspace")
	authMust(t, err)
	second, err := svc.Collections.Create("Second workspace")
	authMust(t, err)
	h := newHarness(t, svc)
	firstRequest := model.NewRequest("first")
	firstRequest.URL = "https://{{host}}/first"
	secondRequest := model.NewRequest("second")
	secondRequest.URL = "https://{{host}}/second"
	h.App.OpenRequest(firstRequest, first.ID)
	firstTab := h.App.Active()
	requestRepaint(h)
	if h.App.env.activeID != "" {
		t.Fatal("new collection inherited the unfiled selection")
	}
	envSelect(h, global.Name)
	h.App.OpenRequest(secondRequest, second.ID)
	requestRepaint(h)
	envSelect(h, other.Name)
	updated, _ := svc.Environments.Get(global.ID)
	updated.Variables[0].Value = "new-dev.example.test"
	authMust(t, svc.Environments.Save(updated))
	firstCol, _ := svc.Collections.Get(first.ID)
	if env, ok := h.App.activeEnvironment(firstCol); !ok || env.Name != global.Name {
		t.Fatalf("background collection did not use its own shared selection: %+v", env)
	}
	secondCol, _ := svc.Collections.Get(second.ID)
	if env, ok := h.App.activeEnvironment(secondCol); !ok || env.Name != other.Name {
		t.Fatalf("second collection used a different selection: %+v", env)
	}
	if got := h.App.VarsFor(firstTab); len(got) != 1 || got[0].Value != "new-dev.example.test" {
		t.Fatalf("background collection did not see the shared edit: %+v", got)
	}
	updatedFirst, _ := svc.Collections.Get(first.ID)
	updatedFirst.EnvironmentScope.VisibleIDs = []string{}
	updatedFirst.EnvironmentScope.ActiveID = ""
	authMust(t, svc.Collections.Save(updatedFirst))
	h.App.active = h.App.requestTabIndex(firstTab.ID)
	requestRepaint(h)
	h.click(h.App.S.Env.SelectEnvironment)
	if h.App.env.activeID != "" {
		t.Fatal("hidden environment was still active")
	}
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Layer > 0 && (hit.Label == global.Name || hit.Label == other.Name) {
			t.Fatalf("hidden environment %q was offered by the picker", hit.Label)
		}
	}
	if svc.Settings.Get() != settings || len(h.App.VarsFor(firstTab)) != 0 {
		t.Fatal("hiding a collection environment affected unrelated settings or request variables")
	}
	reopened, err := store.Open(dir)
	authMust(t, err)
	savedFirst, _ := reopened.Collections().Get(first.ID)
	savedSecond, _ := reopened.Collections().Get(second.ID)
	if savedFirst.EnvironmentScope.VisibleIDs == nil || len(savedFirst.EnvironmentScope.VisibleIDs) != 0 || savedFirst.EnvironmentScope.ActiveID != "" || savedSecond.EnvironmentScope.ActiveID != other.ID {
		t.Fatalf("unexpected environment state after reload: first=%+v second=%+v", savedFirst.EnvironmentScope, savedSecond.EnvironmentScope)
	}
}

func TestImportedCollectionOnlyEnvironmentPickerAndRunner(t *testing.T) {
	h := newHarness(t)
	owner, err := h.Svc.Collections.Create("Owner")
	authMust(t, err)
	other, err := h.Svc.Collections.Create("Other")
	authMust(t, err)
	private := model.Environment{ID: "owner-sandbox", Name: "Owner sandbox", Variables: []model.KV{{Key: "scope", Value: "owner-only"}}}
	owner.EnvironmentScope = &model.CollectionEnvironmentScope{Local: []model.Environment{private}}
	authMust(t, h.Svc.Collections.Save(owner))
	h.App.openCollectionSettings(collectionNode{collectionID: owner.ID}, collectionSettingsGeneral)
	requestRepaint(h)
	h.click(h.App.S.Env.SelectEnvironment)
	collectionsOption(h, private.Name)
	if got := h.App.Vars(); len(got) != 1 || got[0].Value != "owner-only" {
		t.Fatalf("private environment was not applied: %+v", got)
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
