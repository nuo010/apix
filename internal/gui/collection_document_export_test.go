package gui

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/responseexample"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/shareexport"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
)

func documentExportFixture(t *testing.T) (*harness, model.Collection) {
	t.Helper()
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	col, err := svc.Collections.Create("Accounts API")
	authMust(t, err)
	col.Notes = "Account operations"
	col.Auth = model.Auth{Type: model.AuthBearer, Token: "private-doc-token"}
	col.Headers = []model.KV{{Key: "X-Client", Value: "apix", Description: "Client name"}}
	col.Variables = []model.KV{{Key: "base", Value: "https://private-base.test"}}
	request := model.NewRequest("create-account")
	request.Name, request.URL, request.Method = "Create account", "{{base}}/accounts", model.MethodPost
	request.Auth.Type = model.AuthInherit
	request.Notes = "Create an account for testing."
	request.Body = model.Body{Mode: model.BodyJSON, Text: `{"name":"Example","password":"private-doc-password"}`}
	request.Params = []model.KV{{Key: "notify", Value: "true", Description: "Send a notification"}}
	other := model.NewRequest("outside")
	other.Name, other.URL = "Outside request", "{{base}}/outside"
	col.Items = []model.Item{
		{ID: "accounts", Name: "Accounts", Type: model.ItemFolder, Notes: "Account management", Items: []model.Item{
			{ID: request.ID, Name: request.Name, Type: model.ItemRequest, Request: &request},
		}},
		{ID: other.ID, Name: other.Name, Type: model.ItemRequest, Request: &other},
		{ID: "empty", Name: "Empty folder", Type: model.ItemFolder},
	}
	authMust(t, svc.Collections.Save(col))
	authMust(t, responseexample.Save(responseexample.Key{CollectionID: col.ID, RequestID: request.ID}, responseexample.Sample{
		Method: model.MethodPost, Path: "/accounts", Status: 201, ContentType: "application/json", Body: `{"id":42,"token":"private-response-token"}`,
	}))
	return newHarness(t, svc), col
}

func awaitDocumentPreview(h *harness) *collectionDocumentExportState {
	h.t.Helper()
	state := &settingsDraft(h).documentExport
	h.waitFor("document build finished", func() bool { return state.open && state.job == nil })
	if state.problem != "" || len(state.preview.Data) == 0 {
		h.t.Fatalf("document preview failed: %s", state.problem)
	}
	return state
}

func TestCollectionDocumentExportPreviewsAndSavesAllFormats(t *testing.T) {
	for _, folder := range []bool{false, true} {
		t.Run(map[bool]string{false: "collection", true: "folder"}[folder], func(t *testing.T) {
			h, col := documentExportFixture(t)
			var sends atomic.Int32
			h.Svc.Requests.(*fake.Requests).Fn = func(context.Context, model.Request) (model.Response, error) {
				sends.Add(1)
				return model.Response{}, nil
			}
			labels := i18n.DocumentExportFor(h.App.S.Lang)
			name := col.Name
			if folder {
				name = "Accounts"
			}
			collectionsContext(h, name, h.App.S.Collections.Settings)
			collectionsReplace(h, h.App.S.Collections.Name, "Unsaved document name")
			for _, format := range collectionDocumentFormats {
				h.click(labels.Title)
				state := awaitDocumentPreview(h)
				if state.format != shareexport.DocumentHTML || !h.shows(labels.Preview) {
					t.Fatal("missing default HTML preview")
				}
				if format != shareexport.DocumentHTML {
					h.click(labels.Confirm)
					h.click(labels.Format)
					h.click(documentFormatLabel(labels, format))
					state = awaitDocumentPreview(h)
					if state.confirmed || state.format != format {
						t.Fatal("format change did not reset confirmation")
					}
				}
				want := 2
				if folder {
					want = 1
				}
				if state.preview.Requests != want || state.preview.Examples != 1 {
					t.Fatalf("unexpected counts: %+v", state.preview)
				}
				preview := bytes.Clone(state.preview.Data)
				content := preview
				if format == shareexport.DocumentWord {
					reader, err := zip.NewReader(bytes.NewReader(preview), int64(len(preview)))
					authMust(t, err)
					file, err := reader.Open("word/document.xml")
					authMust(t, err)
					content, err = io.ReadAll(file)
					authMust(t, err)
					authMust(t, file.Close())
					if !h.shows(labels.WordPreview) || state.preview.Text == "" || strings.HasPrefix(state.fileView.snapshot.Value, "PK") {
						t.Fatal("Word preview displayed binary data")
					}
					for _, label := range []string{labels.Revisions, labels.Introduction, labels.Purpose, labels.RequestParameters, labels.ResponseParameters} {
						if !strings.Contains(state.preview.Text, label) {
							t.Fatalf("Word preview missing template section %q", label)
						}
					}
				}
				for _, secret := range []string{"private-doc-token", "private-doc-password", "private-response-token", "private-base.test", "Unsaved document name"} {
					if bytes.Contains(content, []byte(secret)) {
						t.Fatalf("document exposed secret or draft %q", secret)
					}
				}
				for _, text := range []string{"Create account", "Account management", "Send a notification", "201", "X-Client"} {
					if !bytes.Contains(content, []byte(text)) {
						t.Fatalf("document missing %q", text)
					}
				}
				if folder && bytes.Contains(content, []byte("Outside request")) {
					t.Fatal("folder export included sibling requests")
				}
				path := filepath.Join(t.TempDir(), format.Filename())
				authMust(t, h.D.QueueSaveFile(path, nil))
				h.click(labels.Save)
				if _, err := os.Stat(path); !os.IsNotExist(err) || state.job != nil {
					t.Fatal("unreviewed document was saved")
				}
				h.click(labels.Confirm)
				h.click(labels.Save)
				h.waitFor("document saved", func() bool { return !state.open })
				data, err := os.ReadFile(path)
				authMust(t, err)
				if !bytes.Equal(data, preview) {
					t.Fatal("saved bytes differ from reviewed preview")
				}
			}
			stored, _ := h.Svc.Collections.Get(col.ID)
			if !reflect.DeepEqual(stored, col) || !h.App.Active().Dirty || sends.Load() != 0 || len(h.Svc.History.List()) != 0 {
				t.Fatal("documentation export changed stored data, drafts or executed a request")
			}
		})
	}
}

func TestCollectionDocumentExportCancelAndSaveFailure(t *testing.T) {
	h, col := documentExportFixture(t)
	labels := i18n.DocumentExportFor(h.App.S.Lang)
	collectionsContext(h, col.Name, h.App.S.Collections.Settings)
	h.click(labels.Title)
	state := awaitDocumentPreview(h)
	h.click(h.App.S.Collections.Cancel)
	if state.open || len(state.preview.Data) > 0 {
		t.Fatal("cancel retained document state")
	}
	h.click(labels.Title)
	state = awaitDocumentPreview(h)
	preview := bytes.Clone(state.preview.Data)
	h.click(labels.Confirm)
	authMust(t, h.D.QueueSaveFile("", app.ErrCanceled))
	h.click(labels.Save)
	if !state.open || state.job != nil || !bytes.Equal(state.preview.Data, preview) || state.problem != "" {
		t.Fatal("cancelled picker discarded reviewed document")
	}
	authMust(t, h.D.QueueSaveFile("", errors.New("private picker details")))
	h.click(labels.Save)
	if state.problem != labels.SaveFailed || h.shows("private picker details") {
		t.Fatal("picker failure was not localized")
	}
	blocked := filepath.Join(t.TempDir(), "existing-file")
	authMust(t, os.WriteFile(blocked, []byte("original"), 0600))
	authMust(t, h.D.QueueSaveFile(filepath.Join(blocked, "api-docs.html"), nil))
	h.click(labels.Save)
	h.waitFor("document save failure", func() bool { return state.job == nil && state.problem == labels.SaveFailed })
	if !state.open || !bytes.Equal(state.preview.Data, preview) {
		t.Fatal("failed save did not preserve review")
	}
	path := filepath.Join(t.TempDir(), "retry.html")
	authMust(t, h.D.QueueSaveFile(path, nil))
	h.click(labels.Save)
	h.waitFor("document retry saved", func() bool { return !state.open })
	data, err := os.ReadFile(path)
	authMust(t, err)
	if !bytes.Equal(data, preview) {
		t.Fatal("retry changed reviewed document")
	}
	original, err := os.ReadFile(blocked)
	authMust(t, err)
	stored, _ := h.Svc.Collections.Get(col.ID)
	if string(original) != "original" || !reflect.DeepEqual(stored, col) {
		t.Fatal("failed save changed existing data")
	}
}

func TestCollectionDocumentExportEmptyMissingAndInvalidExample(t *testing.T) {
	h, col := documentExportFixture(t)
	labels := i18n.DocumentExportFor(h.App.S.Lang)
	collectionsContext(h, "Empty folder", h.App.S.Collections.FolderSettings)
	h.click(labels.Title)
	state := &settingsDraft(h).documentExport
	h.waitFor("empty documentation", func() bool { return state.job == nil && state.problem != "" })
	if state.problem != labels.Empty || len(state.preview.Data) != 0 {
		t.Fatal("empty folder produced a document")
	}
	h.click(h.App.S.Collections.Cancel)
	authMust(t, h.Svc.Collections.DeleteItem(col.ID, "empty"))
	h.App.buildCollectionDocumentExport(h.App.Active(), shareexport.DocumentHTML)
	if state.problem != h.App.S.Collections.SettingsMissing || state.job != nil {
		t.Fatal("removed folder was exported")
	}
	state.open = false
	collectionsContext(h, col.Name, h.App.S.Collections.Settings)
	dir, err := storage.Dir()
	authMust(t, err)
	files, err := filepath.Glob(filepath.Join(dir, "examples", "*.json"))
	authMust(t, err)
	if len(files) != 1 {
		t.Fatal("missing test response example")
	}
	authMust(t, os.WriteFile(files[0], []byte("invalid private example"), 0600))
	h.click(labels.Title)
	state = &settingsDraft(h).documentExport
	h.waitFor("example error", func() bool { return state.job == nil && state.problem != "" })
	if state.problem != labels.ExampleFailed || len(state.preview.Data) != 0 || strings.Contains(state.problem, "private") {
		t.Fatal("invalid example was silently omitted or exposed")
	}
}

func TestCollectionDocumentExportResponsive(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, theme := range []string{"light", "dark"} {
			for _, size := range [][2]int{{960, 600}, {1440, 900}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", lang, theme, size[0], size[1]), func(t *testing.T) {
					h, col := documentExportFixture(t)
					settings := h.Svc.Settings.Get()
					settings.Language, settings.Theme = lang, theme
					h.App.ApplySettings(settings)
					h.App.openCollectionSettings(collectionNode{collectionID: col.ID}, collectionSettingsGeneral)
					authMust(t, h.D.Resize(size[0], size[1]))
					authMust(t, h.D.Resize(size[0], size[1]))
					labels := i18n.DocumentExportFor(h.App.S.Lang)
					for _, format := range collectionDocumentFormats {
						h.App.buildCollectionDocumentExport(h.App.Active(), format)
						authMust(t, h.D.Resize(size[0], size[1]))
						awaitDocumentPreview(h)
						for _, label := range []string{labels.Format, labels.Confirm, labels.Save, h.App.S.Collections.Cancel} {
							b := collectionLayoutHit(t, h, label).Bounds
							if b.X < 0 || b.Y < 0 || b.X+b.Width > float32(size[0])+1 || b.Y+b.Height > float32(size[1])+1 || b.Height <= 0 || b.Width <= 0 {
								t.Fatalf("document control clipped: format=%d %s %+v", format, label, b)
							}
						}
						h.click(h.App.S.Collections.Cancel)
					}
				})
			}
		}
	}
}

func TestCollectionDocumentExportEnglish(t *testing.T) {
	h, col := documentExportFixture(t)
	settings := h.Svc.Settings.Get()
	settings.Language = string(i18n.En)
	h.App.ApplySettings(settings)
	requestRepaint(h)
	labels := i18n.DocumentExportFor(i18n.En)
	collectionsContext(h, col.Name, h.App.S.Collections.Settings)
	h.click(labels.Title)
	state := awaitDocumentPreview(h)
	if !h.shows(strings.SplitN(labels.Privacy, ";", 2)[0]) || !bytes.Contains(state.preview.Data, []byte("Query parameters")) || !bytes.Contains(state.preview.Data, []byte(`lang="en"`)) {
		t.Fatal("English document labels missing")
	}
}
