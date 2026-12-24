package gui

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/apix/apix/internal/importer"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type menuExportCollections struct {
	service.CollectionService
	writes int
}

func (s *menuExportCollections) Save(col model.Collection) error {
	s.writes++
	return s.CollectionService.Save(col)
}

func (s *menuExportCollections) SaveRequest(colID, parentID string, req model.Request) (model.Request, error) {
	s.writes++
	return s.CollectionService.SaveRequest(colID, parentID, req)
}

type menuExportEnvironments struct {
	service.EnvironmentService
	writes int
}

func (s *menuExportEnvironments) Save(env model.Environment) error {
	s.writes++
	return s.EnvironmentService.Save(env)
}

type menuExportChecks struct {
	collections  *menuExportCollections
	environments *menuExportEnvironments
	sends        atomic.Int32
	network      atomic.Int32
}

func menuExportFixture(t *testing.T) (*harness, *menuExportChecks) {
	t.Helper()
	t.Setenv("APIX_HOME", t.TempDir())
	checks := &menuExportChecks{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checks.network.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	svc := fake.New()
	svc.Requests.(*fake.Requests).Fn = func(context.Context, model.Request) (model.Response, error) {
		checks.sends.Add(1)
		return model.Response{}, nil
	}
	env := model.Environment{Version: model.SchemaVersion, ID: "same-id", Name: "Same ../name", Variables: []model.KV{
		{Key: "secret", Value: "shared-secret", Description: "saved description"},
		{Key: "disabled", Value: "shared-disabled-value", Disabled: true},
	}}
	authMust(t, svc.Environments.Save(env))
	other := env
	other.ID = "other-env"
	other.Variables = []model.KV{{Key: "secret", Value: "other-shared-secret"}}
	authMust(t, svc.Environments.Save(other))
	local := env
	local.Variables = []model.KV{{Key: "secret", Value: "private-secret"}, {Key: "disabled", Value: "private-disabled-value", Disabled: true}}
	req := model.NewRequest("saved-request")
	req.Name, req.URL, req.Notes = "Saved request", server.URL+"/{{secret}}", "native notes"
	req.Auth = model.Auth{Type: model.AuthBasic, Username: "saved-user", Password: "saved-password"}
	req.Params = []model.KV{{Key: "disabled-query", Value: "saved-query", Disabled: true}}
	req.Headers = []model.KV{{Key: "Authorization", Value: "saved-header", Disabled: true}}
	req.Body = model.Body{Mode: model.BodyFormData, Text: "native text", ContentType: "native/content-type",
		Form:       []model.FormField{{Key: "file", Value: "/not-read/native-file", File: true, Disabled: true}},
		URLEncoded: []model.KV{{Key: "form", Value: "saved-form", Disabled: true}}, FilePath: "/not-read/native-body"}
	req.Options = model.RequestOptions{TimeoutMs: 1234, VerifyTLS: model.ToggleOff, ProxyURL: "http://saved-user:saved-password@localhost:9999"}
	script := `pm.environment.set("script-ran", "yes"); pm.sendRequest("` + server.URL + `", function () {});`
	req.PreScript, req.TestScript = script, script
	req.Example = &model.Response{StatusCode: 200, Status: "200 OK", Proto: "HTTP/1.1", URL: server.URL,
		Headers: []model.KV{{Key: "X-Example", Value: "saved-example"}}, Body: []byte("saved-example-body"),
		Cookies: []model.Cookie{{Name: "example", Value: "cookie-secret"}}, Timeline: []model.Phase{{Kind: model.PhaseDNS}},
		Conn: model.ConnFacts{DNSAddrs: []string{"127.0.0.1"}, RemoteAddr: "127.0.0.1:80", Reused: true}}
	col := model.Collection{Version: model.SchemaVersion, ID: "collection-a", Name: "Same ../name", Notes: "saved collection notes",
		Auth:      model.Auth{Type: model.AuthBearer, Token: "saved-collection-token"},
		Headers:   []model.KV{{Key: "X-Shared", Value: "saved-collection-header", Disabled: true}},
		Variables: []model.KV{{Key: "disabled", Value: "saved-collection-value", Disabled: true}},
		PreScript: script, TestScript: script,
		Items: []model.Item{{Type: model.ItemFolder, ID: "folder", Name: "Folder", Notes: "saved folder notes",
			Auth:    model.Auth{Type: model.AuthAPIKey, Key: "X-Key", Value: "folder-secret", In: model.APIKeyInHeader},
			Headers: []model.KV{{Key: "X-Folder", Value: "folder-value", Disabled: true}}, PreScript: script, TestScript: script,
			Items: []model.Item{{Type: model.ItemRequest, ID: req.ID, Name: req.Name, Request: &req}}}},
		EnvironmentScope: &model.CollectionEnvironmentScope{VisibleIDs: []string{}, ActiveID: local.ID, Local: []model.Environment{local}},
	}
	authMust(t, svc.Collections.Save(col))
	second := model.Collection{Version: model.SchemaVersion, ID: "collection-b", Name: col.Name, Items: []model.Item{},
		EnvironmentScope: &model.CollectionEnvironmentScope{Local: []model.Environment{local}}}
	second.EnvironmentScope.Local[0].Variables = []model.KV{{Key: "secret", Value: "second-private-secret", Disabled: true}}
	authMust(t, svc.Collections.Save(second))
	settings := svc.Settings.Get()
	settings.OnboardingCompleted, settings.PersistScriptVars = true, true
	authMust(t, svc.Settings.Save(settings))
	checks.collections = &menuExportCollections{CollectionService: svc.Collections}
	checks.environments = &menuExportEnvironments{EnvironmentService: svc.Environments}
	svc.Collections, svc.Environments = checks.collections, checks.environments
	return newHarness(t, svc), checks
}

func menuExportOpen(h *harness, environments bool) {
	h.t.Helper()
	h.App.openMenuExport(environments)
	requestRepaint(h)
	title := h.App.S.Titlebar.ExportAllCollections
	if environments {
		title = h.App.S.Titlebar.ExportAllEnvironments
	}
	if !h.App.menuExport.open || !h.shows(title) || !settingsShowsWrapped(h, h.App.S.Titlebar.NativeExportWarning) {
		h.t.Fatal("missing native export confirmation or credential warning")
	}
}

func menuExportReadZIP(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	authMust(t, err)
	files := make(map[string][]byte)
	for _, entry := range reader.File {
		if !fs.ValidPath(entry.Name) || strings.ContainsAny(entry.Name, "\\:\x00") || strings.HasPrefix(entry.Name, "/") {
			t.Fatalf("unsafe ZIP path %q", entry.Name)
		}
		if _, exists := files[entry.Name]; exists {
			t.Fatalf("duplicate ZIP path %q", entry.Name)
		}
		file, err := entry.Open()
		authMust(t, err)
		files[entry.Name], err = io.ReadAll(file)
		authMust(t, err)
		authMust(t, file.Close())
	}
	return files
}

func menuExportAssertNative(t *testing.T, files map[string][]byte, path string, want any, kind importer.Kind) {
	t.Helper()
	data, exists := files[path]
	if !exists {
		t.Fatalf("missing native entry %q", path)
	}
	encoded, err := json.Marshal(want)
	authMust(t, err)
	var gotJSON, wantJSON any
	authMust(t, json.Unmarshal(data, &gotJSON))
	authMust(t, json.Unmarshal(encoded, &wantJSON))
	if !reflect.DeepEqual(gotJSON, wantJSON) {
		t.Fatalf("native entry %q differs from saved entity", path)
	}
	parsed, err := importer.Parse(string(data))
	authMust(t, err)
	if parsed.Kind != kind {
		t.Fatalf("entry %q is not individually importable as %s", path, kind)
	}
}

func menuExportAssertUnchanged(h *harness, checks *menuExportChecks, collections []model.Collection, environments []model.Environment) {
	h.t.Helper()
	if !reflect.DeepEqual(h.Svc.Collections.List(), collections) || !reflect.DeepEqual(h.Svc.Environments.List(), environments) {
		h.t.Fatal("export changed saved collections or environments")
	}
	if checks.collections.writes != 0 || checks.environments.writes != 0 || checks.sends.Load() != 0 || checks.network.Load() != 0 || len(h.Svc.History.List()) != 0 {
		h.t.Fatal("export saved a draft, sent a request or executed a script")
	}
}

func TestMenuExportCollectionsSavedNativeZIP(t *testing.T) {
	h, checks := menuExportFixture(t)
	collections, environments := h.Svc.Collections.List(), h.Svc.Environments.List()
	col := collections[0]
	tab := h.App.openCollectionSettings(collectionNode{collectionID: col.ID}, collectionSettingsGeneral)
	draft := h.App.collections.settings[tab.ID]
	draft.name, draft.notes = "unsaved collection name", "unsaved collection notes"
	draft.auth.Token = "unsaved collection token"
	draft.variables[0].Value = "unsaved collection value"
	h.App.syncCollectionSettingsDirty(tab)
	h.App.OpenRequest(*col.Items[0].Items[0].Request, col.ID)
	requestTab := h.App.Active()
	requestTab.Request.URL, requestTab.Dirty = "http://unsaved.test", true
	environmentDraft := newEnvDraft(environments[0])
	environmentDraft.name, environmentDraft.variables[0].Value = "unsaved environment name", "unsaved environment value"
	h.App.env.drafts = []*envDraft{environmentDraft}
	menuExportOpen(h, false)
	if _, picked := h.D.LastSaveFileRequest(); picked || h.App.menuExport.job != nil {
		t.Fatal("opening confirmation invoked the picker or started work")
	}
	path := filepath.Join(t.TempDir(), "collections.zip")
	authMust(t, h.D.QueueSaveFile(path, nil))
	h.click(h.App.S.Settings.Export)
	h.waitFor("collection export finished", func() bool { return h.App.menuExport.job == nil && h.shows(h.App.S.Titlebar.ExportFinished) })
	data, err := os.ReadFile(path)
	authMust(t, err)
	files := menuExportReadZIP(t, data)
	if len(files) != len(collections) {
		t.Fatal("collection export omitted or added entities")
	}
	for _, col := range collections {
		menuExportAssertNative(t, files, "collections/"+col.ID+".json", col, importer.KindNativeCollection)
	}
	options, picked := h.D.LastSaveFileRequest()
	if !picked || options.SuggestedName != "apix-collections.zip" || options.DefaultExtension != "zip" || options.Title != h.App.S.Titlebar.ExportAllCollections || len(options.Filters) != 1 || options.Filters[0].Pattern != "*.zip" {
		t.Fatalf("wrong ZIP picker options: %+v", options)
	}
	if !tab.Dirty || !requestTab.Dirty || !environmentDraft.dirty() || draft.name != "unsaved collection name" || requestTab.Request.URL != "http://unsaved.test" || environmentDraft.variables[0].Value != "unsaved environment value" {
		t.Fatal("export discarded or saved a draft")
	}
	menuExportAssertUnchanged(h, checks, collections, environments)
}

func TestMenuExportEnvironmentsSharedAndPrivateNativeZIP(t *testing.T) {
	h, checks := menuExportFixture(t)
	settings := h.Svc.Settings.Get()
	settings.Language, settings.Theme = "en", "dark"
	h.App.ApplySettings(settings)
	collections, environments := h.Svc.Collections.List(), h.Svc.Environments.List()
	menuExportOpen(h, true)
	path := filepath.Join(t.TempDir(), "environments.zip")
	authMust(t, h.D.QueueSaveFile(path, nil))
	h.click(h.App.S.Settings.Export)
	h.waitFor("environment export finished", func() bool { return h.App.menuExport.job == nil && h.shows(h.App.S.Titlebar.ExportFinished) })
	data, err := os.ReadFile(path)
	authMust(t, err)
	files := menuExportReadZIP(t, data)
	count := len(environments)
	for _, env := range environments {
		menuExportAssertNative(t, files, "environments/"+env.ID+".json", env, importer.KindNativeEnvironment)
	}
	for _, col := range collections {
		for _, env := range col.EnvironmentScope.Local {
			count++
			menuExportAssertNative(t, files, "collection-environments/"+col.ID+"/"+env.ID+".json", env, importer.KindNativeEnvironment)
		}
	}
	if len(files) != count {
		t.Fatal("same-name or same-ID shared/private environments overwrote one another")
	}
	options, picked := h.D.LastSaveFileRequest()
	if !picked || options.SuggestedName != "apix-environments.zip" || options.Title != h.App.S.Titlebar.ExportAllEnvironments {
		t.Fatalf("wrong environment picker options: %+v", options)
	}
	menuExportAssertUnchanged(h, checks, collections, environments)
}

func TestMenuExportCancelDoesNotWriteOrToastError(t *testing.T) {
	for _, environments := range []bool{false, true} {
		t.Run(map[bool]string{false: "collections", true: "environments"}[environments], func(t *testing.T) {
			h, checks := menuExportFixture(t)
			collections, envs := h.Svc.Collections.List(), h.Svc.Environments.List()
			path := filepath.Join(t.TempDir(), "not-exported.zip")
			authMust(t, h.D.QueueSaveFile(path, nil))
			menuExportOpen(h, environments)
			h.click(h.App.S.Common.Cancel)
			h.pump()
			if h.App.menuExport.open || h.App.menuExport.job != nil {
				t.Fatal("cancel retained pending export")
			}
			if _, picked := h.D.LastSaveFileRequest(); picked {
				t.Fatal("confirmation cancel called the picker")
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("confirmation cancel wrote a file")
			}
			menuExportOpen(h, environments)
			h.click(h.App.S.Settings.Export)
			h.waitFor("queued picker consumed", func() bool { return h.App.menuExport.job == nil && h.shows(h.App.S.Titlebar.ExportFinished) })
			for _, pickerErr := range []error{app.ErrCanceled} {
				menuExportOpen(h, environments)
				toasts := len(h.App.toasts)
				authMust(t, h.D.QueueSaveFile("", pickerErr))
				h.click(h.App.S.Settings.Export)
				h.pump()
				if !h.App.menuExport.open || h.App.menuExport.job != nil || len(h.App.toasts) != toasts || h.shows(h.App.S.Common.Error) {
					t.Fatal("picker cancel wrote or reported an error")
				}
				h.click(h.App.S.Common.Cancel)
			}
			menuExportAssertUnchanged(h, checks, collections, envs)
		})
	}
}

func TestMenuExportPickerAndWriteErrorsVisible(t *testing.T) {
	h, checks := menuExportFixture(t)
	collections, environments := h.Svc.Collections.List(), h.Svc.Environments.List()
	menuExportOpen(h, false)
	authMust(t, h.D.QueueSaveFile("", errors.New("private picker credentials")))
	h.click(h.App.S.Settings.Export)
	h.pump()
	if !h.App.menuExport.open || h.App.menuExport.job != nil || !h.shows(h.App.S.Common.Error) || h.shows("private picker credentials") {
		t.Fatal("picker failure was not shown safely")
	}
	blocked := filepath.Join(t.TempDir(), "existing-file")
	authMust(t, os.WriteFile(blocked, []byte("original"), 0600))
	authMust(t, h.D.QueueSaveFile(filepath.Join(blocked, "not-exported.zip"), nil))
	h.click(h.App.S.Settings.Export)
	h.waitFor("write failure consumed", func() bool { return h.App.menuExport.job == nil })
	h.pump()
	if h.App.menuExport.open || !h.shows(h.App.S.Common.Error) || h.shows(blocked) {
		t.Fatal("closed export did not deliver a safe write-error toast")
	}
	original, err := os.ReadFile(blocked)
	authMust(t, err)
	if string(original) != "original" {
		t.Fatal("failed export changed an existing file")
	}
	for _, toast := range h.App.toasts {
		if toast.title == h.App.S.Common.Error && toast.kind != ui.ToastError {
			t.Fatal("failure toast has the wrong kind")
		}
	}
	menuExportOpen(h, true)
	path := filepath.Join(t.TempDir(), "retry.zip")
	authMust(t, h.D.QueueSaveFile(path, nil))
	h.click(h.App.S.Settings.Export)
	h.waitFor("retry succeeded", func() bool { return h.App.menuExport.job == nil && h.shows(h.App.S.Titlebar.ExportFinished) })
	menuExportAssertUnchanged(h, checks, collections, environments)
}

func TestMenuExportSnapshotAtConfirmationIsIndependent(t *testing.T) {
	for _, environments := range []bool{false, true} {
		t.Run(map[bool]string{false: "collections", true: "environments"}[environments], func(t *testing.T) {
			h, checks := menuExportFixture(t)
			menuExportOpen(h, environments)
			stored := checks.collections.CollectionService.(*fake.Collections)
			stored.Cols[0].Notes = "saved after opening confirmation"
			stored.Cols[0].Variables[0].Value = "saved at confirmation"
			stored.Cols[0].Items[0].Items[0].Request.Example.Conn.DNSAddrs[0] = "saved-dns"
			shared := checks.environments.EnvironmentService.(*fake.Environments)
			shared.Envs[0].Variables[0].Value = "shared at confirmation"
			stored.Cols[0].EnvironmentScope.Local[0].Variables[0].Value = "private at confirmation"
			path := filepath.Join(t.TempDir(), "snapshot.zip")
			authMust(t, h.D.QueueSaveFile(path, nil))
			h.App.saveMenuExport()
			job := h.App.menuExport.job
			if job == nil || h.App.menuExport.open {
				t.Fatal("confirmation did not schedule a closed-dialog export")
			}
			stored.Cols[0].Notes = "saved after confirmation"
			stored.Cols[0].Variables[0].Value = "changed afterwards"
			stored.Cols[0].Headers[0].Value = "changed afterwards"
			stored.Cols[0].Items[0].Headers[0].Value = "changed afterwards"
			req := stored.Cols[0].Items[0].Items[0].Request
			req.Headers[0].Value, req.Params[0].Value = "changed afterwards", "changed afterwards"
			req.Body.Form[0].Value, req.Body.URLEncoded[0].Value = "changed afterwards", "changed afterwards"
			req.Example.Headers[0].Value = "changed afterwards"
			req.Example.Body[0] = 'X'
			req.Example.Cookies[0].Value = "changed afterwards"
			req.Example.Timeline[0].Kind = model.PhaseTLS
			req.Example.Conn.DNSAddrs[0] = "changed afterwards"
			shared.Envs[0].Variables[0].Value = "changed afterwards"
			stored.Cols[0].EnvironmentScope.Local[0].Variables[0].Value = "changed afterwards"
			requestRepaint(h)
			h.waitFor("confirmation snapshot saved", func() bool { return h.App.menuExport.job == nil && h.shows(h.App.S.Titlebar.ExportFinished) })
			data, err := os.ReadFile(path)
			authMust(t, err)
			files := menuExportReadZIP(t, data)
			for _, data := range files {
				if bytes.Contains(data, []byte("changed afterwards")) || bytes.Contains(data, []byte("saved after confirmation")) {
					t.Fatal("background export read live mutable data")
				}
			}
			if environments {
				if !bytes.Contains(files["environments/same-id.json"], []byte("shared at confirmation")) || !bytes.Contains(files["collection-environments/collection-a/same-id.json"], []byte("private at confirmation")) {
					t.Fatal("environment export snapshotted before confirmation")
				}
			} else if !bytes.Contains(files["collections/collection-a.json"], []byte("saved at confirmation")) || !bytes.Contains(files["collections/collection-a.json"], []byte("saved-dns")) {
				t.Fatal("collection export lost confirmation-time values or native response fields")
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatal("closed dialog stopped declaring its effect")
			}
		})
	}
}

func TestMenuExportBusyRejectsRepeatedExport(t *testing.T) {
	h, _ := menuExportFixture(t)
	menuExportOpen(h, false)
	path := filepath.Join(t.TempDir(), "first.zip")
	authMust(t, h.D.QueueSaveFile(path, nil))
	h.App.saveMenuExport()
	job, effect := h.App.menuExport.job, h.App.menuExport.effect
	if job == nil {
		t.Fatal("no export queued")
	}
	second := filepath.Join(t.TempDir(), "second.zip")
	authMust(t, h.D.QueueSaveFile(second, nil))
	h.App.openMenuExport(true)
	h.App.saveMenuExport()
	if h.App.menuExport.job != job || h.App.menuExport.effect != effect || h.App.menuExport.open || h.App.menuExport.environments {
		t.Fatal("repeated export replaced pending work")
	}
	requestRepaint(h)
	h.waitFor("first export finished", func() bool { return h.App.menuExport.job == nil && h.shows(h.App.S.Titlebar.ExportFinished) })
	if _, err := os.Stat(second); !os.IsNotExist(err) {
		t.Fatal("busy export invoked another picker or wrote another file")
	}
	menuExportOpen(h, true)
	h.click(h.App.S.Settings.Export)
	h.waitFor("second sequential export finished", func() bool { return h.App.menuExport.job == nil })
	if _, err := os.Stat(second); err != nil {
		t.Fatal("second export was not available after completion")
	}
}

func TestMenuExportZIPPathsSafeStableAndDistinct(t *testing.T) {
	ids := []string{"../escape", "item-000001", "safe-ID_123", "safe-ID_123", "..", "/absolute", `a\b`, "a/b", "a:b", "\x00", "", strings.Repeat("a", 129), "中文"}
	collections := make([]model.Collection, len(ids))
	shared := make([]model.Environment, len(ids))
	for i, id := range ids {
		env := model.Environment{Version: model.SchemaVersion, ID: id, Name: "../../user-name", Variables: []model.KV{{Key: "id", Value: id}}}
		shared[i] = env
		collections[i] = model.Collection{Version: model.SchemaVersion, ID: id, Name: "../../user-name", Items: []model.Item{},
			EnvironmentScope: &model.CollectionEnvironmentScope{Local: []model.Environment{env, env}}}
	}
	paths := menuExportSegments(ids)
	if paths[1] != ids[1] || paths[2] != ids[2] || paths[0] == ids[1] || paths[3] == paths[2] {
		t.Fatal("fallback paths collided with safe IDs")
	}
	for _, environments := range []bool{false, true} {
		job := &menuExportJob{collections: collections, shared: shared, environments: environments}
		data, err := buildMenuExportZIP(context.Background(), job)
		authMust(t, err)
		files := menuExportReadZIP(t, data)
		want := len(ids)
		if environments {
			want *= 3
		}
		if len(files) != want {
			t.Fatalf("unsafe or duplicate IDs lost entities: got %d, want %d", len(files), want)
		}
		for name, data := range files {
			parts := strings.Split(name, "/")
			if strings.Contains(name, "user-name") || !strings.HasSuffix(name, ".json") || len(parts) < 2 || len(parts) > 3 {
				t.Fatalf("unexpected archive path %q", name)
			}
			for _, part := range parts[1:] {
				if !menuExportSafeID(strings.TrimSuffix(part, ".json")) {
					t.Fatalf("unsafe archive segment %q", part)
				}
			}
			if !json.Valid(data) {
				t.Fatal("entry is not native JSON")
			}
		}
		repeated, err := buildMenuExportZIP(context.Background(), job)
		authMust(t, err)
		if !bytes.Equal(data, repeated) {
			t.Fatal("archive paths or contents are not stable for the same snapshot")
		}
	}
}

func TestMenuExportEmptyZIPAndCanceledJob(t *testing.T) {
	for _, environments := range []bool{false, true} {
		data, err := buildMenuExportZIP(context.Background(), &menuExportJob{environments: environments})
		authMust(t, err)
		if len(menuExportReadZIP(t, data)) != 0 {
			t.Fatal("empty export is not a valid empty ZIP")
		}
	}
	path := filepath.Join(t.TempDir(), "canceled.zip")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runMenuExportJob(ctx, &menuExportJob{path: path}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled job error = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("canceled job wrote a file")
	}
}
