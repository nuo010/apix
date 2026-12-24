package gui

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
)

// importChooseLocation picks a destination folder from the tree. Top-level
// collections show at their own name and nested folders at their leaf name; the
// "作为新文件夹" sentinel stays at the top of the tree.
func importChooseLocation(h *harness, name string) {
	h.t.Helper()
	h.pump()
	collectionsOption(h, name)
	h.pump()
}

func TestImportDialogShape(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Language = string(lang)
			if err := svc.Settings.Save(settings); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Collections.Create("Import target"); err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, svc)
			openImportForTest(h)
			text := h.App.S.Import
			// The simplified dialog exposes only a destination dropdown and a file
			// picker; every content is auto-detected, so there are no source cards.
			if h.App.importer.source != importAuto {
				t.Fatal("import dialog should rely on automatic detection")
			}
			// The destination control is a tree of existing folders only; its rows are
			// interactive hits named after each folder. There is no "new folder" row.
			for _, label := range []string{"Import target", text.SelectFile, text.LoadFile, text.Review, text.Cancel} {
				importSmokeHit(t, h, label)
			}
			if !h.shows(text.Location) {
				t.Fatal("the destination tree lost its location caption")
			}
			for _, label := range []string{text.PathHandling, text.AddBasePath, text.AddHost, text.PasteContent, text.Details, text.Input, text.Sources, text.AutoSource, text.NativeSource, text.SwaggerSource, text.SwaggerURLSource} {
				for _, hit := range h.hitLabels() {
					if hit == label {
						t.Fatalf("removed control %q is still visible", label)
					}
				}
			}
			if !h.shows(text.AutoHelp) {
				t.Fatal("automatic detection help is missing from the file panel")
			}
		})
	}
}

func TestImportAppendChoosesCollection(t *testing.T) {
	svc := fake.New()
	first, err := svc.Collections.Create("Import destination A")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Collections.Create("Import destination B")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	openImportForTest(h)
	importChooseLocation(h, second.Name)
	if h.App.importer.collectionID != second.ID || !h.App.importer.appendToCollection {
		t.Fatal("destination dropdown did not select the second collection")
	}
	importTypeInto(h, smokeCleanCollection)
	reviewImportForTest(h)
	h.click(h.App.S.Import.Submit)
	one, _ := svc.Collections.Get(first.ID)
	two, _ := svc.Collections.Get(second.ID)
	if len(one.Items) != 0 || len(two.Items) != 1 || h.App.importer.open {
		t.Fatal("import did not append exclusively to the chosen collection")
	}
}

func TestImportAppendChoosesNestedFolder(t *testing.T) {
	svc := fake.New()
	col, err := svc.Collections.Create("Root folder")
	if err != nil {
		t.Fatal(err)
	}
	inner := model.NewRequest("existing-leaf")
	inner.Name, inner.URL = "Existing", "https://example.test/existing"
	nested := model.Item{ID: "nested-folder", Type: model.ItemFolder, Name: "Nested folder",
		Items: []model.Item{{ID: inner.ID, Type: model.ItemRequest, Name: inner.Name, Request: &inner}}}
	col.Items = []model.Item{nested}
	if err := svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	openImportForTest(h)
	// The tree lists the nested folder by its leaf name; selecting it must record both
	// the owning collection and the folder id so the append lands below it.
	importChooseLocation(h, "Nested folder")
	if h.App.importer.collectionID != col.ID || h.App.importer.folderID != "nested-folder" || !h.App.importer.appendToCollection {
		t.Fatalf("nested folder was not selected: coll=%q folder=%q append=%t", h.App.importer.collectionID, h.App.importer.folderID, h.App.importer.appendToCollection)
	}
	importTypeInto(h, `{"info":{"name":"Appended"},"item":[{"name":"Leaf","request":{"url":"https://example.test/leaf"}}]}`)
	reviewImportForTest(h)
	h.click(h.App.S.Import.Submit)
	stored, _ := svc.Collections.Get(col.ID)
	if h.App.importer.open || len(stored.Items) != 1 || stored.Items[0].ID != "nested-folder" || len(stored.Items[0].Items) != 2 {
		t.Fatalf("append did not nest under the chosen folder: %#v", stored.Items)
	}
	placed := stored.Items[0].Items[1]
	if placed.Type != model.ItemFolder || placed.Name != "Appended" || len(placed.Items) != 1 || placed.Items[0].Name != "Leaf" {
		t.Fatalf("imported content misplaced: %#v", placed)
	}
}

func TestImportAppendDefaultsToActiveCollection(t *testing.T) {
	svc := fake.New()
	col, err := svc.Collections.Create("Active folder")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	// The workbench tab is bound to an existing collection, so the dropdown should
	// preselect that destination rather than silently opening a new folder.
	h.App.Active().CollectionID = col.ID
	h.pump()
	openImportForTest(h)
	if h.App.importer.collectionID != col.ID || !h.App.importer.appendToCollection {
		t.Fatalf("destination did not default to the active collection: id=%q append=%t", h.App.importer.collectionID, h.App.importer.appendToCollection)
	}
}

func TestImportAppendCollectionPreservesScopesAndIdentity(t *testing.T) {
	for _, sharedAuth := range []bool{false, true} {
		t.Run(fmt.Sprint(sharedAuth), func(t *testing.T) {
			svc, dir := importRegressionServices(t)
			col, err := svc.Collections.Create("Destination")
			if err != nil {
				t.Fatal(err)
			}
			col.Auth = model.Auth{Type: model.AuthBearer, Token: "destination-token"}
			col.Variables = []model.KV{{Key: "host", Value: "example.test"}}
			req := model.NewRequest("existing")
			req.Name, req.URL = "Keep", "https://example.test/keep"
			col.Items = []model.Item{{ID: req.ID, Type: model.ItemRequest, Name: req.Name, Request: &req}}
			if err := svc.Collections.Save(col); err != nil {
				t.Fatal(err)
			}
			before := importRegressionDisk(t, dir)
			h := newHarness(t, svc)
			openImportForTest(h)
			importChooseLocation(h, col.Name)
			auth := ""
			if sharedAuth {
				auth = `"auth":{"type":"bearer","bearer":[{"key":"token","value":"imported-token"}]},`
			}
			input := `{"info":{"name":"Imported folder"},` + auth + `"variable":[{"key":"host","value":"example.test"},{"key":"new","value":"retained"}],"item":[{"name":"Nested","item":[{"name":"Imported","request":{"url":"https://{{host}}/new"}}]}]}`
			importTypeInto(h, input)
			reviewImportForTest(h)
			if h.App.importer.preview == nil || !reflect.DeepEqual(importRegressionDisk(t, dir), before) || !h.shows(fmt.Sprintf(h.App.S.Import.AppendDestination, col.Name)) {
				t.Fatal("append review wrote files or failed to explain its destination")
			}
			sourceID := h.App.importer.preview.Collection.Items[0].Items[0].ID
			h.click(h.App.S.Import.Submit)
			stored, ok := svc.Collections.Get(col.ID)
			if !ok || h.App.importer.open || len(svc.Collections.List()) != 1 || len(stored.Items) != 2 || !reflect.DeepEqual(stored.Items[0], col.Items[0]) || stored.Auth != col.Auth || len(stored.Variables) != 3 {
				t.Fatal("append replaced existing content, lost variables, or created a second collection")
			}
			folder := stored.Items[1]
			imported := folder.Items[0].Items[0]
			if folder.Type != model.ItemFolder || folder.Name != "Imported folder" || imported.ID == sourceID || imported.Request.ID != imported.ID || imported.Request.Auth.Type != model.AuthInherit {
				t.Fatal("append lost folder structure, inheritance, or fresh identities")
			}
			if sharedAuth && (folder.Auth.Type != model.AuthBearer || folder.Auth.Token != "imported-token") || !sharedAuth && folder.Auth.Type != model.AuthNone {
				t.Fatal("destination credentials changed the imported collection's auth scope")
			}
		})
	}
}

func TestImportAppendRechecksDestinationBeforeSaving(t *testing.T) {
	for _, change := range []string{"variable", "delete"} {
		t.Run(change, func(t *testing.T) {
			svc := fake.New()
			col, err := svc.Collections.Create("Destination")
			if err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, svc)
			openImportForTest(h)
			importChooseLocation(h, col.Name)
			input := `{"info":{"name":"Append"},"variable":[{"key":"host","value":"imported"}],"item":[]}`
			importTypeInto(h, input)
			reviewImportForTest(h)
			preview := h.App.importer.preview
			if preview == nil {
				t.Fatal(h.App.importer.err)
			}
			want := h.App.S.Import.VariableConflict
			if change == "delete" {
				if err := svc.Collections.Delete(col.ID); err != nil {
					t.Fatal(err)
				}
				want = h.App.S.Import.MissingDestination
			} else {
				col.Variables = []model.KV{{Key: "host", Value: "changed"}}
				if err := svc.Collections.Save(col); err != nil {
					t.Fatal(err)
				}
			}
			before := svc.Collections.List()
			h.click(h.App.S.Import.Submit)
			if !h.App.importer.open || h.App.importer.preview != preview || h.App.importer.err != want || !reflect.DeepEqual(svc.Collections.List(), before) {
				t.Fatal("stale destination was overwritten or review was discarded")
			}
		})
	}
}

type failedAppendCollections struct{ service.CollectionService }

func (s failedAppendCollections) Save(model.Collection) error { return errors.New("disk full") }

func TestImportAppendFailureAndVariableConflict(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(fmt.Sprint(conflict), func(t *testing.T) {
			svc := fake.New()
			col, err := svc.Collections.Create("Destination")
			if err != nil {
				t.Fatal(err)
			}
			col.Items = []model.Item{{ID: "keep", Type: model.ItemFolder, Name: "Keep"}}
			if conflict {
				col.Variables = []model.KV{{Key: "host", Value: "destination"}}
			}
			if err := svc.Collections.Save(col); err != nil {
				t.Fatal(err)
			}
			input := `{"info":{"name":"Append"},"variable":[{"key":"host","value":"imported"}],"item":[]}`
			if conflict {
				// With no "new folder" option, the only escape from a variable conflict
				// is a different existing folder; appending there must succeed.
				clean, err := svc.Collections.Create("Clean destination")
				if err != nil {
					t.Fatal(err)
				}
				h := newHarness(t, svc)
				openImportForTest(h)
				importChooseLocation(h, col.Name)
				importTypeInto(h, input)
				reviewImportForTest(h)
				if h.App.importer.preview != nil || h.App.importer.err != h.App.S.Import.VariableConflict {
					t.Fatal("conflicting variables reached confirmation")
				}
				importChooseLocation(h, clean.Name)
				reviewImportForTest(h)
				if h.App.importer.preview == nil || h.App.importer.err != "" {
					t.Fatalf("clean destination still blocked: %q", h.App.importer.err)
				}
				h.click(h.App.S.Import.Submit)
				stored, _ := svc.Collections.Get(clean.ID)
				if len(svc.Collections.List()) != 2 || h.App.importer.open || len(stored.Items) != 1 || stored.Items[0].Name != "Append" {
					t.Fatal("switching to a clean folder did not import there")
				}
				return
			}
			svc.Collections = failedAppendCollections{svc.Collections}
			before := svc.Collections.List()
			h := newHarness(t, svc)
			openImportForTest(h)
			importChooseLocation(h, col.Name)
			importTypeInto(h, input)
			reviewImportForTest(h)
			h.click(h.App.S.Import.Submit)
			if !h.App.importer.open || h.App.importer.preview == nil || h.App.importer.err != h.App.S.Import.SaveError || !reflect.DeepEqual(before, svc.Collections.List()) {
				t.Fatal("failed append changed cached content or discarded review")
			}
			svc.Collections = svc.Collections.(failedAppendCollections).CollectionService
			h.App.Svc.Collections = svc.Collections
			h.click(h.App.S.Import.Submit)
			stored, _ := svc.Collections.Get(col.ID)
			if h.App.importer.open || len(stored.Items) != 2 || len(stored.Variables) != 1 {
				t.Fatal("append retry did not save exactly once")
			}
		})
	}
}

func TestImportAppendCurlAndEnvironment(t *testing.T) {
	for _, environment := range []bool{false, true} {
		t.Run(fmt.Sprint(environment), func(t *testing.T) {
			svc := fake.New()
			col, err := svc.Collections.Create("Destination")
			if err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, svc)
			openImportForTest(h)
			importChooseLocation(h, col.Name)
			input := "curl https://example.test/saved"
			if environment {
				input = `{"version":1,"name":"Environment","variables":[]}`
			}
			importTypeInto(h, input)
			reviewImportForTest(h)
			if environment && (h.App.importer.preview == nil || h.App.importer.err != "") {
				t.Fatalf("environment import must be allowed with a folder selected: %q", h.App.importer.err)
			}
			h.click(h.App.S.Import.Submit)
			stored, _ := svc.Collections.Get(col.ID)
			if h.App.importer.open || environment && (len(stored.Items) != 0 || len(svc.Environments.List()) != 1) || !environment && (len(stored.Items) != 1 || h.App.Active().CollectionID != col.ID || h.App.Active().Request.URL != "https://example.test/saved") {
				t.Fatal("import did not use the chosen destination")
			}
		})
	}
}

func TestImportManualLayout(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		for _, theme := range []string{"light", "dark"} {
			for _, size := range [][2]int{{960, 600}, {1280, 720}, {1280, 800}, {1440, 900}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", lang, theme, size[0], size[1]), func(t *testing.T) {
					svc := fake.New()
					settings := svc.Settings.Get()
					settings.Language, settings.Theme = string(lang), theme
					if err := svc.Settings.Save(settings); err != nil {
						t.Fatal(err)
					}
					if _, err := svc.Collections.Create("Destination"); err != nil {
						t.Fatal(err)
					}
					h := newHarness(t, svc)
					if err := h.D.Resize(size[0], size[1]); err != nil {
						t.Fatal(err)
					}
					openImportForTest(h)
					importSmokeLayout(t, h)
					importTypeInto(h, "invalid content")
					reviewImportForTest(h)
					importSmokeLayout(t, h)
					for _, label := range []string{"Destination", h.App.S.Import.LoadFile, h.App.S.Import.Review, h.App.S.Import.Cancel} {
						hit := importSmokeHit(t, h, label)
						if hit.Bounds.Height < h.App.theme.Metrics.ControlHeight-Space2 || hit.Bounds.Y+hit.Bounds.Height > float32(size[1]) {
							t.Fatalf("control is unreachable: %s: %#v", label, hit.Bounds)
						}
					}
				})
			}
		}
	}
}
