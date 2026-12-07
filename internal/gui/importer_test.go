package gui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func openImportForTest(h *harness) {
	h.t.Helper()
	h.click(h.App.S.Collections.Add)
	collectionsOption(h, h.App.S.Import.Title)
}

func TestImportOpensFromAddCollectionMenu(t *testing.T) {
	svc := fake.New()
	if _, err := svc.Collections.Create("Workspace"); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	labels := h.App.S.Import
	for _, hit := range h.hitLabels() {
		if hit == labels.Title {
			t.Fatal("import action is visible before opening the add menu")
		}
	}
	openImportForTest(h)
	if h.App.collections.addOpen || !h.App.importer.open || !h.shows(labels.ManualTitle) {
		t.Fatal("choosing Import should close the add menu and show the import dialog")
	}
	h.click(labels.Cancel)
	if h.App.importer.open || h.App.collections.addOpen {
		t.Fatal("cancel should return to the workspace with the add menu closed")
	}
}

func TestImportCurlOpensRequest(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Language = string(lang)
			if err := svc.Settings.Save(settings); err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, svc)
			openImportForTest(h)
			importTypeInto(h, `curl 'https://example.test/users?q=active' -H 'Authorization: Bearer {{token}}' -d '{"name":"你好"}'`)
			reviewImportForTest(h)
			h.click(h.App.S.Import.Submit)
			r := h.App.Active().Request
			if r.URL != "https://example.test/users?q=active" || r.Method != model.MethodPost || r.Body.Mode != model.BodyJSON || r.Body.Text != `{"name":"你好"}` || len(r.Params) != 1 || r.Params[0] != (model.KV{Key: "q", Value: "active"}) || len(r.Headers) != 1 || r.Headers[0].Key != "Authorization" {
				t.Fatalf("imported request = %#v", r)
			}
			if h.App.importer.open || h.App.Active().CollectionID != "" {
				t.Fatal("curl import should close and open an unsaved request")
			}
		})
	}
}

func TestImportPostmanAddsCollection(t *testing.T) {
	h := newHarness(t)
	openImportForTest(h)
	importTypeInto(h, `{"info":{"name":"Imported API"},"item":[{"name":"Ping","request":{"method":"GET","url":"https://example.test/ping"}}]}`)
	reviewImportForTest(h)
	h.click(h.App.S.Import.Submit)
	cols := h.Svc.Collections.List()
	if len(cols) != 1 || cols[0].Name != "Imported API" || len(cols[0].Items) != 1 || cols[0].Items[0].Request.URL != "https://example.test/ping" {
		t.Fatalf("collections = %#v", cols)
	}
	h.pump()
	if h.App.importer.open || !h.shows(h.App.S.Import.Success) {
		t.Fatal("collection import should close and show success")
	}
}

func TestImportInvalidInputStaysOpen(t *testing.T) {
	for _, tc := range []struct {
		name, input string
	}{
		{"unknown", "not an import"}, {"curl", "curl --request POST"},
		{"postman", `{"info":{"name":"Broken"},"item":42}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			openImportForTest(h)
			importTypeInto(h, tc.input)
			reviewImportForTest(h)
			h.pump()
			if !h.App.importer.open || h.App.importer.err == "" || !h.shows(string([]rune(strings.Split(h.App.importer.err, "\n")[0])[:8])) || h.App.importer.input != tc.input {
				t.Fatal("invalid import must keep input and display an inline error")
			}
			if len(h.Svc.Collections.List()) != 0 || h.App.Active().Request.URL != "" {
				t.Fatal("invalid input changed app data")
			}
			h.click(h.App.S.Import.Cancel)
			if h.App.importer.open {
				t.Fatal("cancel did not close dialog")
			}
		})
	}
}

func TestImportJSONFile(t *testing.T) {
	h := newHarness(t)
	path := filepath.Join(t.TempDir(), "collection.json")
	data := `{"info":{"name":"From file"},"item":[]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.D.QueueOpenFiles([]string{path}, nil); err != nil {
		t.Fatal(err)
	}
	openImportForTest(h)
	h.click(h.App.S.Import.LoadFile)
	h.waitFor("file contents", func() bool { return h.App.importer.input == data })
	request, ok := h.D.LastOpenFilesRequest()
	if !ok || request.AllowMultiple || len(request.Filters) != 3 || request.Filters[0].Pattern != "*.json" || request.Filters[1].Pattern != "*.har" || request.Filters[2].Pattern != "*" {
		t.Fatalf("file picker options = %#v", request)
	}
	reviewImportForTest(h)
	h.click(h.App.S.Import.Submit)
	if cols := h.Svc.Collections.List(); len(cols) != 1 || cols[0].Name != "From file" {
		t.Fatalf("file was not imported: %#v", cols)
	}
}

func TestImportDroppedJSONRequiresReviewAndConfirmation(t *testing.T) {
	h := newImportDropHarness(t)
	text := h.App.S.Import
	path := filepath.Join(t.TempDir(), "dropped.json")
	data := `{"info":{"name":"Dropped API"},"item":[]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if !h.shows(text.UploadHint) {
		t.Fatal("file panel does not advertise drag and drop")
	}
	panel := importSmokeHit(t, h, text.LoadFile).Bounds
	event := gfx.FileDropEvent{Phase: gfx.FileDropOver, X: panel.X + Space2, Y: panel.Y + Space2}
	if !sendImportDrop(t, h, event) || !h.App.importer.fileDropOver {
		t.Fatal("drag over the file panel was not accepted and highlighted")
	}
	if sendImportDrop(t, h, gfx.FileDropEvent{Phase: gfx.FileDropLeave}) || h.App.importer.fileDropOver {
		t.Fatal("leaving the panel did not clear the drag highlight")
	}
	event.Phase, event.Paths = gfx.FileDropDrop, []string{path}
	if !sendImportDrop(t, h, event) {
		t.Fatal("file panel did not accept the drop")
	}
	h.waitFor("dropped file name", func() bool { return h.shows(filepath.Base(path)) })
	if h.App.importer.input != data || h.App.importer.preview != nil || len(h.Svc.Collections.List()) != 0 {
		t.Fatal("drop did not load the file for review without importing it")
	}
	if _, opened := h.D.LastOpenFilesRequest(); opened {
		t.Fatal("drop opened the native file picker")
	}
	reviewImportForTest(h)
	if h.App.importer.preview == nil || sendImportDrop(t, h, event) || len(h.Svc.Collections.List()) != 0 {
		t.Fatal("review must preserve the loaded file and reject further drops")
	}
	h.click(text.Submit)
	if cols := h.Svc.Collections.List(); len(cols) != 1 || cols[0].Name != "Dropped API" {
		t.Fatalf("dropped file was not imported: %#v", cols)
	}
	if sendImportDrop(t, h, event) {
		t.Fatal("drop was accepted after the dialog closed")
	}
}

func TestImportDropRejectsOtherTargetsAndKeepsInputOnError(t *testing.T) {
	h := newImportDropHarness(t)
	text := h.App.S.Import
	importTypeInto(h, "keep me")
	path := filepath.Join(t.TempDir(), "missing.json")
	event := gfx.FileDropEvent{Phase: gfx.FileDropDrop, Paths: []string{path}}
	for _, label := range []string{text.Input, text.SchemaURL} {
		if label == text.SchemaURL {
			h.click(text.SwaggerURLSource)
		}
		bounds := importSmokeHit(t, h, label).Bounds
		event.X, event.Y = bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2
		if sendImportDrop(t, h, event) {
			t.Fatalf("drop was accepted over %q", label)
		}
	}
	h.click(text.AutoSource)
	h.click(text.SelectFile)
	panel := importSmokeHit(t, h, text.LoadFile).Bounds
	event.X, event.Y = panel.X+panel.Width/2, panel.Y+panel.Height/2
	event.Paths = []string{path, filepath.Join(filepath.Dir(path), "another.json")}
	if !sendImportDrop(t, h, event) || !h.shows(text.SingleFileOnly) || h.App.importer.loading {
		t.Fatal("dropping multiple files did not show the one-file limit")
	}
	panel = importSmokeHit(t, h, text.LoadFile).Bounds
	event.X, event.Y = panel.X+panel.Width/2, panel.Y+panel.Height/2
	event.Paths = []string{path}
	if !sendImportDrop(t, h, event) {
		t.Fatal("retrying with one file was not accepted")
	}
	h.waitFor("file read error", func() bool { return h.shows(text.FileError) })
	if h.App.importer.input != "keep me" || len(h.Svc.Collections.List()) != 0 {
		t.Fatal("drop error discarded existing content or saved data")
	}
}

func newImportDropHarness(t *testing.T) *harness {
	t.Helper()
	svc := fake.New()
	a := New(svc)
	driver, err := app.NewDriver(a.Config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	h := &harness{t: t, App: a, Svc: svc, D: driver}
	openImportForTest(h)
	return h
}

func sendImportDrop(t *testing.T, h *harness, event gfx.FileDropEvent) bool {
	t.Helper()
	accepted, err := h.D.Drop(event)
	if err != nil {
		t.Fatal(err)
	}
	return accepted
}

func TestImportFileErrorsAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		paths []string
		err   error
	}{
		{"cancel", nil, app.ErrCanceled},
		{"picker failure", nil, errors.New("picker unavailable")},
		{"missing file", []string{filepath.Join(t.TempDir(), "missing.json")}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			openImportForTest(h)
			importTypeInto(h, "keep me")
			if err := h.D.QueueOpenFiles(tc.paths, tc.err); err != nil {
				t.Fatal(err)
			}
			h.click(h.App.S.Import.LoadFile)
			if tc.name != "cancel" {
				h.waitFor("file error", func() bool { return h.App.importer.err != "" })
				h.pump()
				if !h.shows(h.App.S.Import.FileError) {
					t.Fatal("file error not displayed")
				}
			} else if h.App.importer.err != "" {
				t.Fatal("cancellation displayed an error")
			}
			if !h.App.importer.open || h.App.importer.input != "keep me" {
				t.Fatal("file failure discarded input or closed dialog")
			}
		})
	}
}

type failedImportCollections struct{ service.CollectionService }

func (s failedImportCollections) Import(model.Collection) (model.Collection, error) {
	return model.Collection{}, errors.New("disk full")
}

func TestImportCollectionSaveFailureStaysOpen(t *testing.T) {
	svc := fake.New()
	svc.Collections = failedImportCollections{svc.Collections}
	h := newHarness(t, svc)
	openImportForTest(h)
	importTypeInto(h, `{"info":{"name":"Fail"},"item":[]}`)
	reviewImportForTest(h)
	h.click(h.App.S.Import.Submit)
	h.pump()
	if !h.App.importer.open || !h.shows(h.App.S.Import.SaveError) || len(h.Svc.Collections.List()) != 0 {
		t.Fatal("save failure should remain open and display error")
	}
}

func BenchmarkImportDialogPaint(b *testing.B) {
	for _, open := range []bool{false, true} {
		name := "closed"
		if open {
			name = "open"
		}
		b.Run(name, func(b *testing.B) {
			a := New(fake.New())
			a.importer.open = open
			page := ui.NewPage(ui.PageConfig{View: a.Page, Theme: &a.theme})
			config := ui.Configure(page, app.Config{Width: 1280, Height: 800})
			d, err := app.NewDriver(config, nil)
			if err != nil {
				b.Fatal(err)
			}
			defer d.Close()
			for range 5 {
				config.Invalidator.Invalidate()
				if err := d.Pump(); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				config.Invalidator.Invalidate()
				if err := d.Pump(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func importTypeInto(h *harness, input string) {
	h.t.Helper()
	if !h.App.importer.paste {
		h.click(h.App.S.Import.PasteContent)
	}
	h.click(h.App.S.Import.Input)
	if err := h.D.Key(gfx.KeyEnd, 0); err != nil {
		h.t.Fatal(err)
	}
	if err := h.D.Type(input); err != nil {
		h.t.Fatal(err)
	}
}

// reviewImportForTest follows the deliberate asynchronous input -> review step.
func reviewImportForTest(h *harness) {
	h.t.Helper()
	h.click(h.App.S.Import.Review)
	h.waitFor("import review", func() bool {
		return !h.App.importer.parsing && (h.App.importer.preview != nil || h.App.importer.err != "")
	})
	h.pump()
}
