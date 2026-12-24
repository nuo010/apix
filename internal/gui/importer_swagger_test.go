package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/importer"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/store"
)

const guiSwagger = `{"swagger":"2.0","info":{"title":"宠物 API"},"host":"api.example.test","basePath":"/v1","schemes":["https"],"paths":{"/pets/{id}":{"get":{"summary":"宠物详情","parameters":[{"name":"id","in":"path","required":true,"type":"integer","default":42}]}}}}`

// Swagger/OpenAPI documents reach the same review as every other format through
// automatic detection; the path is kept as the bare operation path now that the
// basePath/host switches are gone from the dialog.
func TestSwaggerFileImportViaAutoDetectAndAppend(t *testing.T) {
	svc, dir := importRegressionServices(t)
	h := newHarness(t, svc)
	col, err := h.Svc.Collections.Create("Destination")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "swagger.json")
	if err := os.WriteFile(path, []byte(guiSwagger), 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.D.QueueOpenFiles([]string{path}, nil); err != nil {
		t.Fatal(err)
	}
	openImportForTest(h)
	text := h.App.S.Import
	importChooseLocation(h, col.Name)
	h.click(text.LoadFile)
	h.waitFor("Swagger file", func() bool { return !h.App.importer.loading && h.App.importer.input == guiSwagger })
	reviewImportForTest(h)
	preview := h.App.importer.preview
	if preview == nil {
		t.Fatal(h.App.importer.err)
	}
	if preview.Kind != importer.KindSwagger || preview.Collection.Items[0].Request.URL != "/pets/{{id}}" {
		t.Fatalf("auto-detected Swagger = %#v", preview)
	}
	existing, _ := h.Svc.Collections.Get(col.ID)
	if len(existing.Items) != 0 || !importSmokeHit(t, h, text.Submit).Disabled {
		t.Fatal("review wrote data or bypassed warning acknowledgement")
	}
	h.click(text.Back)
	if h.App.importer.acknowledged {
		t.Fatal("review acceptance retained")
	}
	reviewImportForTest(h)
	h.click(text.Acknowledge)
	h.click(text.Submit)
	existing, _ = h.Svc.Collections.Get(col.ID)
	if h.App.importer.open || len(h.Svc.Collections.List()) != 1 || len(existing.Items) != 1 || existing.Items[0].Name != "宠物 API" || existing.Items[0].Items[0].Request.URL != "/pets/{{id}}" || len(existing.Variables) != 1 {
		t.Fatalf("Swagger did not append in its own folder: %#v", existing)
	}
	reloaded, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := reloaded.Collections().Get(col.ID)
	if !ok || !reflect.DeepEqual(stored, existing) || len(reloaded.LoadErrors()) != 0 {
		t.Fatal("Swagger import did not survive reload")
	}
}

func TestSwaggerImportBilingualThemesAndLayout(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		for _, theme := range []string{"light", "dark"} {
			for _, size := range [][2]int{{960, 600}, {1280, 800}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", lang, theme, size[0], size[1]), func(t *testing.T) {
					svc := fake.New()
					settings := svc.Settings.Get()
					settings.Language = string(lang)
					settings.Theme = theme
					if err := svc.Settings.Save(settings); err != nil {
						t.Fatal(err)
					}
					h := newHarness(t, svc)
					if err := h.D.Resize(size[0], size[1]); err != nil {
						t.Fatal(err)
					}
					openImportForTest(h)
					text := h.App.S.Import
					importSmokeLayout(t, h)
					for _, label := range []string{text.SelectFile, text.LoadFile, text.Review, text.Cancel} {
						hit := importSmokeHit(t, h, label)
						if hit.Bounds.Y+hit.Bounds.Height > float32(size[1]) {
							t.Fatalf("unreachable %s", label)
						}
					}
					importTypeInto(h, guiSwagger)
					reviewImportForTest(h)
					importSmokeLayout(t, h)
					if h.App.importer.preview == nil {
						t.Fatal(h.App.importer.err)
					}
					h.click(text.Acknowledge)
					h.click(text.Submit)
					if len(svc.Collections.List()) != 1 {
						t.Fatal("bilingual import failed")
					}
				})
			}
		}
	}
}
