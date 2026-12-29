package gui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apix/apix/internal/globals"
	"github.com/apix/apix/internal/loadtest"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/mtls"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/store"
	"github.com/apix/apix/internal/storage"
	"github.com/apix/apix/internal/syncing"
	"github.com/vivaui/viva/ui"
)

func TestSyncLoadStudioAndHistory(t *testing.T) {
	for _, action := range []string{"export", "upload"} {
		t.Run(action, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("APIX_HOME", dir)
			disk, err := store.Open(dir)
			authMust(t, err)
			svc := fake.New()
			svc.Collections, svc.Environments, svc.Settings, svc.History = disk.Collections(), disk.Environments(), disk.Settings(), disk.History()
			h := newHarness(t, svc)
			h.click(h.App.S.LoadTestPro.Title)
			scene := studioDefaultScene("Synced scene")
			scene.ID, scene.Name, scene.Mode = "scene-id", "Synced scene", loadtest.ModeRampUp
			scene.Users, scene.DurSec, scene.RampSec = 999, 300, 30
			scene.APIs = []studioAPI{{Name: "API", Method: model.MethodPost, URL: "https://example.test/api",
				WaitMs: 10, Headers: []model.KV{{Key: "X-Test", Value: "scene-secret"}},
				Body: model.Body{Mode: model.BodyJSON, Text: `{"value":"payload"}`}}}
			want := studioDocument{Version: 1, Scenes: []studioScene{scene}}
			h.App.loadStudio.doc = cloneStudioDocument(want)
			authMust(t, saveLoadStudioConfig(want))
			entry := model.HistoryEntry{ID: "history-id", At: time.Now().UTC(),
				Request:    model.Request{ID: "request-id", Method: model.MethodPost, URL: "https://example.test/history"},
				StatusCode: 201, Duration: time.Second, Response: &model.HistoryResponse{BodyPreview: "history response"}}
			authMust(t, h.Svc.History.Add(entry))
			history := h.Svc.History.List()
			h.click(h.App.S.Settings.Title)
			s := &h.App.settings.sync
			s.backupPassword = "abcdefgh"
			var uploaded []byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					uploaded, _ = io.ReadAll(r.Body)
				}
				w.WriteHeader(http.StatusCreated)
			}))
			defer server.Close()
			s.config = syncConfig{Provider: "webdav", URL: server.URL, File: "backup.apixbak"}
			path := filepath.Join(t.TempDir(), "studio.apixbak")
			h.App.startSync(action, path)
			settingsRepaint(t, h)
			h.waitFor("load studio backup", func() bool { return !s.running })
			if s.errorText != "" {
				t.Fatal(s.errorText)
			}
			data := uploaded
			if action == "export" {
				var err error
				data, err = os.ReadFile(path)
				authMust(t, err)
			}
			if bytes.Contains(data, []byte("scene-secret")) || bytes.Contains(data, []byte("history response")) {
				t.Fatal("scene or history was not encrypted")
			}
			snapshot, err := syncing.Open(data, "abcdefgh")
			authMust(t, err)
			var captured studioDocument
			authMust(t, json.Unmarshal(snapshot.LoadStudio, &captured))
			if !reflect.DeepEqual(captured, want) || !reflect.DeepEqual(snapshot.History, history) {
				t.Fatal("backup lost scenes or history")
			}

			local := studioDocument{Version: 1, Scenes: []studioScene{studioDefaultScene("Local scene")}}
			authMust(t, saveLoadStudioConfig(local))
			h.App.loadStudio.doc, h.App.loadStudio.saved = cloneStudioDocument(local), cloneStudioDocument(local)
			stale := entry
			stale.Request.URL, stale.Response = "https://example.test/stale", nil
			authMust(t, h.Svc.History.Clear())
			authMust(t, h.Svc.History.Add(stale))
			h.App.history.rebuild(h.Svc.History.List(), h.App.S.History, time.Now())
			restore := "restore"
			if action == "upload" {
				restore = "remote-restore"
			}
			authMust(t, h.App.finishSync(syncResult{action: restore, snapshot: snapshot}))
			safety := readSyncBackup(t, filepath.Join(h.App.settings.dir, "before-restore.apixbak"))
			var previous studioDocument
			authMust(t, json.Unmarshal(safety.LoadStudio, &previous))
			if !reflect.DeepEqual(previous, local) || safety.History[0].Request.URL != stale.Request.URL {
				t.Fatal("safety copy lost previous scenes or history")
			}
			restored, err := loadStudioConfig()
			authMust(t, err)
			if !reflect.DeepEqual(restored, want) || !reflect.DeepEqual(h.Svc.History.List(), history) {
				t.Fatal("restore lost scenes or history")
			}
			reopened, err := store.Open(dir)
			authMust(t, err)
			if !reflect.DeepEqual(reopened.History().List(), history) {
				t.Fatal("restored history did not persist across restart")
			}
			h.App.settings.open = false
			h.App.Main = PageHistory
			settingsRepaint(t, h)
			if !h.shows(entry.Request.URL) || h.shows(stale.Request.URL) {
				t.Fatal("restored history did not refresh")
			}
			h.click(h.App.S.LoadTestPro.Title)
			if !h.shows(scene.Name) || !reflect.DeepEqual(h.App.loadStudio.doc, want) {
				t.Fatal("restored scenes did not refresh")
			}
		})
	}
}

func TestSyncLegacyAndInvalidLoadStudio(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.App.settings.sync.backupPassword = "abcdefgh"
	want := studioDocument{Version: 1, Scenes: []studioScene{studioDefaultScene("Keep")}}
	authMust(t, saveLoadStudioConfig(want))
	snapshot := syncing.Capture(h.Svc, h.App.ensureP1().globals)
	authMust(t, h.App.finishSync(syncResult{action: "restore", snapshot: snapshot}))
	got, err := loadStudioConfig()
	authMust(t, err)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("legacy backup erased local scenes")
	}
	for _, raw := range []string{`null`, `{"schemaVersion":2,"scenes":[]}`, `[]`} {
		snapshot.LoadStudio = json.RawMessage(raw)
		snapshot.History = []model.HistoryEntry{{ID: "must-not-apply"}}
		if err := h.App.finishSync(syncResult{action: "restore", snapshot: snapshot}); err == nil {
			t.Fatal("invalid scene backup was accepted")
		}
		got, err = loadStudioConfig()
		authMust(t, err)
		if !reflect.DeepEqual(got, want) || len(h.Svc.History.List()) != 0 {
			t.Fatal("invalid scene backup changed local data")
		}
	}
	snapshot.LoadStudio = json.RawMessage(`{"schemaVersion":1,"scenes":[]}`)
	snapshot.History = nil
	authMust(t, h.App.finishSync(syncResult{action: "restore", snapshot: snapshot}))
	got, err = loadStudioConfig()
	authMust(t, err)
	if len(got.Scenes) != 0 {
		t.Fatal("empty backup did not clear scenes")
	}
}

func TestSettingsEncryptedExportAndRestore(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	col, saved := seedSavedRequest(t, svc, "Saved API", "https://saved.example.test")
	h := newHarness(t, svc)
	h.App.OpenRequest(saved, col.ID)
	p := h.App.ensureP1()
	want := []model.KV{{Key: "token", Value: "saved-global-secret", Description: "note", Disabled: true}}
	if err := p.globals.Save(want); err != nil {
		t.Fatal(err)
	}
	if err := p.cookies.Upsert(model.Cookie{Name: "session", Value: "cookie-secret", Domain: "example.test", Path: "/"}); err != nil {
		t.Fatal(err)
	}
	p.certs = mtls.NewMemory(mtls.CertEntry{Host: "example.test", KeyPEM: "private-key-secret"})
	g := h.App.syncGlobalsDraft()
	g.variables[0].Value = "global-draft-secret"
	draft := h.App.Active()
	draft.Request.URL = "https://request-draft-secret.example.test"
	draft.Dirty = true
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Data)
	labels := h.App.S.Settings
	settingsReveal(t, h, labels.SetBackupPassword)
	h.click(labels.SetBackupPassword)
	h.typeInto(labels.NewBackupPassword, "abcdefgh")
	h.click(labels.Save)
	if !h.shows(labels.BackupPasswordSet) {
		t.Fatal("backup password was not saved")
	}
	backup := filepath.Join(t.TempDir(), "backup.apixbak")
	if err := h.D.QueueSaveFile(backup, nil); err != nil {
		t.Fatal(err)
	}
	h.click(labels.Export)
	h.waitFor("encrypted export", func() bool { _, err := os.Stat(backup); return err == nil && !h.App.settings.sync.running })
	exported := readSyncBackup(t, backup)
	if !slices.Equal(exported.Globals, want) {
		t.Fatalf("exported globals = %+v", exported.Globals)
	}
	prior := []model.KV{{Key: "token", Value: "before-restore"}}
	if err := p.globals.Save(prior); err != nil {
		t.Fatal(err)
	}
	if err := svc.Collections.Delete(col.ID); err != nil {
		t.Fatal(err)
	}
	authMust(t, h.D.QueueOpenFiles([]string{backup}, nil))
	h.click(labels.Restore)
	h.waitFor("restore", func() bool { _, ok := svc.Collections.Get(col.ID); return ok && !h.App.settings.sync.running })
	safety := readSyncBackup(t, filepath.Join(h.App.settings.dir, "before-restore.apixbak"))
	if !slices.Equal(safety.Globals, prior) {
		t.Fatalf("safety copy globals = %+v", safety.Globals)
	}
	for _, snapshot := range []syncing.Snapshot{exported, safety} {
		plain, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"cookie-secret", "private-key-secret", "global-draft-secret", "request-draft-secret"} {
			if bytes.Contains(plain, []byte(secret)) {
				t.Fatalf("backup includes excluded data: %s", secret)
			}
		}
	}
	reopened, err := globals.Open(h.App.settings.dir)
	if err != nil || !slices.Equal(reopened.List(), want) || !slices.Equal(p.globals.List(), want) {
		t.Fatalf("restore did not update live and on-disk globals: %v", err)
	}
	if h.App.Active() != draft || !g.dirty() || g.variables[0].Value != "global-draft-secret" || !slices.Equal(g.saved, want) {
		t.Fatal("restore did not preserve local drafts")
	}

	h.click(labels.ChangeBackupPassword)
	h.click(labels.NewBackupPassword)
	if _, err := h.D.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Type("new-backup-password"); err != nil {
		t.Fatal(err)
	}
	h.click(labels.Save)
	authMust(t, svc.Collections.Delete(col.ID))
	authMust(t, h.D.QueueOpenFiles([]string{backup}, nil))
	h.click(labels.Restore)
	s := &h.App.settings.sync
	h.waitFor("restore rejected after password change", func() bool { return !s.running && s.errorText == syncing.ErrPassword.Error() })
	if _, ok := svc.Collections.Get(col.ID); ok {
		t.Fatal("older backup restored with a different configured password")
	}
}

func TestChangeBackupPasswordEyeShowsPreviousPassword(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t, fake.New())
	labels := h.App.S.Settings
	h.click(labels.Title)
	h.click(labels.Data)
	settingsReveal(t, h, labels.SetBackupPassword)
	h.click(labels.SetBackupPassword)
	h.typeInto(labels.NewBackupPassword, "abcdefgh")
	h.click(labels.Save)
	if !h.shows(labels.BackupPasswordSet) {
		t.Fatal("backup password was not saved")
	}
	h.click(labels.ChangeBackupPassword)
	if h.shows("abcdefgh") {
		t.Fatal("previous backup password was visible before the eye was clicked")
	}
	h.click(labels.ShowPassword)
	if !h.shows("abcdefgh") {
		t.Fatal("eye did not reveal the previous backup password")
	}
	h.click(labels.HidePassword)
	if h.shows("abcdefgh") {
		t.Fatal("hiding the backup password left it on screen")
	}
}

func TestSyncNewDraftsExportUploadAndRestore(t *testing.T) {
	for _, action := range []string{"export", "upload"} {
		t.Run(action, func(t *testing.T) {
			t.Setenv("APIX_HOME", t.TempDir())
			svc := fake.New()
			col, saved := seedSavedRequest(t, svc, "Saved", "https://saved.example.test")
			h := newHarness(t, svc)
			draft := h.App.Active()
			draft.Request.Name, draft.Request.URL = "Unsaved", "https://user:pass@draft.example.test/api"
			draft.Request.Method = model.MethodPost
			draft.Request.Params = []model.KV{{Key: "query", Value: "{{host}}"}}
			draft.Request.Headers = []model.KV{{Key: "Authorization", Value: "Bearer draft-secret"}}
			draft.Request.Body = model.Body{Mode: model.BodyJSON, Text: `{"message":"draft body"}`}
			draft.Request.Auth = model.Auth{Type: model.AuthDigest, Username: "draft-user", Password: "draft-secret"}
			draft.Request.PreScript, draft.Request.TestScript = "console.log('before')", "console.log('after')"
			draft.Dirty = true
			want := draft.Request.Clone()
			ws := h.App.NewTab()
			ws.Request.Method, ws.Request.URL = webSocketMethod, "wss://draft.example.test/socket"
			ws.Request.Body = model.Body{Mode: model.BodyRaw, Text: "draft websocket message"}
			ws.Dirty = true
			wantWS := ws.Request.Clone()
			h.App.OpenRequest(saved, col.ID)
			h.App.Active().Request.URL = "https://excluded-saved-edit.example.test"
			h.App.Active().Dirty = true
			h.App.NewTab()
			h.click(h.App.S.Settings.Title)
			s := &h.App.settings.sync
			s.backupPassword = "abcdefgh"
			var uploaded []byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					uploaded, _ = io.ReadAll(r.Body)
				}
				w.WriteHeader(http.StatusCreated)
			}))
			defer server.Close()
			s.config = syncConfig{Provider: "webdav", URL: server.URL, File: "backup.apixbak"}
			path := filepath.Join(t.TempDir(), "drafts.apixbak")
			h.App.startSync(action, path)
			if len(s.job.local.Drafts) != 2 {
				t.Fatalf("captured %d drafts, want 2", len(s.job.local.Drafts))
			}
			draft.Request.Headers[0].Value = "later edit"
			settingsRepaint(t, h)
			h.waitFor("draft backup", func() bool { return !s.running })
			if s.errorText != "" {
				t.Fatal(s.errorText)
			}
			data := uploaded
			if action == "export" {
				var err error
				data, err = os.ReadFile(path)
				authMust(t, err)
			}
			if bytes.Contains(data, []byte("draft-secret")) || bytes.Contains(data, []byte("user:pass")) {
				t.Fatal("draft credentials were not encrypted")
			}
			snapshot, err := syncing.Open(data, "abcdefgh")
			authMust(t, err)
			if !reflect.DeepEqual(snapshot.Drafts, []model.Request{want, wantWS}) {
				t.Fatalf("draft content changed: %+v", snapshot.Drafts)
			}
			stored := model.FindItem(snapshot.Collections[0].Items, saved.ID)
			if stored == nil || stored.Request.URL != saved.URL {
				t.Fatal("unsaved edits to an existing request were synchronized")
			}

			t.Setenv("APIX_HOME", t.TempDir())
			other := fake.New()
			authMust(t, other.Collections.Save(col))
			receiver := newHarness(t, other)
			receiver.App.EnableSessionRestore()
			receiver.App.OpenRequest(saved, col.ID)
			localEdit := receiver.App.Active()
			localEdit.Request.URL, localEdit.Dirty = "https://local-edit.example.test", true
			stale := receiver.App.NewTab()
			stale.Request, stale.Dirty = want.Clone(), true
			stale.Request.URL = "https://stale-draft.example.test"
			localOnly := receiver.App.NewTab()
			localOnly.Request.URL, localOnly.Dirty = "https://local-only.example.test", true
			receiver.App.active = receiver.App.requestTabIndex(stale.ID)
			receiver.click(receiver.App.S.Settings.Title)
			receiver.App.settings.sync.backupPassword = "abcdefgh"
			restoreAction := "restore"
			if action == "upload" {
				restoreAction = "remote-restore"
			}
			authMust(t, receiver.App.finishSync(syncResult{action: restoreAction, snapshot: snapshot}))
			if len(receiver.App.Tabs()) != 3 || receiver.App.Active().Request.ID != want.ID {
				t.Fatal("restore duplicated drafts or lost the active draft")
			}
			if receiver.App.Tabs()[0] != localEdit || localEdit.Request.URL != "https://local-edit.example.test" || !localEdit.Dirty {
				t.Fatal("restore discarded local edits to a saved request")
			}
			for i, request := range []model.Request{want, wantWS} {
				tab := receiver.App.Tabs()[i+1]
				if tab.CollectionID != "" || !tab.Dirty || !reflect.DeepEqual(tab.Request, request) {
					t.Fatal("restored draft was saved or lost authored content")
				}
			}
			safety := readSyncBackup(t, filepath.Join(receiver.App.settings.dir, "before-restore.apixbak"))
			if len(safety.Drafts) != 2 || safety.Drafts[0].URL != "https://stale-draft.example.test" || safety.Drafts[1].URL != localOnly.Request.URL {
				t.Fatal("safety copy did not preserve the replaced local drafts")
			}
			restarted := New(other)
			restarted.EnableSessionRestore()
			if len(restarted.Tabs()) != 3 || !reflect.DeepEqual(restarted.Tabs()[1].Request, want) {
				t.Fatal("restored drafts did not persist across restart")
			}
			snapshot.Drafts[0].URL = "https://updated-remote-draft.example.test"
			snapshot.Drafts = append(snapshot.Drafts, snapshot.Drafts[0].Clone(), saved.Clone())
			authMust(t, receiver.App.finishSync(syncResult{action: restoreAction, snapshot: snapshot}))
			if len(receiver.App.Tabs()) != 3 || receiver.App.Tabs()[1].Request.URL != snapshot.Drafts[0].URL {
				t.Fatal("repeat restore did not update the draft or added duplicate/saved requests")
			}
		})
	}
}

func TestSyncWebSocketMessageEditorDraftRestores(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	h := newHarness(t)
	h.App.EnableSessionRestore()
	h.App.newWebSocket(collectionNode{})
	requestRepaint(h)
	h.typeInto(h.App.S.WebSocket.Message, "unsent websocket draft")
	snapshot := syncing.Capture(h.Svc, h.App.ensureP1().globals)
	snapshot.Drafts = h.App.syncDrafts()
	if len(snapshot.Drafts) != 1 || snapshot.Drafts[0].Body.Text != "unsent websocket draft" || h.App.Active().Request.Body.Text != "unsent websocket draft" {
		t.Fatal("snapshot or request omitted the live message editor")
	}
	h.click(h.App.S.Settings.Title)
	h.App.settings.sync.backupPassword = "abcdefgh"
	authMust(t, h.App.finishSync(syncResult{action: "remote-restore", snapshot: snapshot}))
	if h.App.websocketTab(h.App.Active()).message != "unsent websocket draft" {
		t.Fatal("restored WebSocket message was lost")
	}
	restarted := New(h.Svc)
	restarted.EnableSessionRestore()
	if restarted.websocketTab(restarted.Active()).message != "unsent websocket draft" {
		t.Fatal("WebSocket draft message did not persist across restart")
	}
}

func TestRestoreLegacyBackupPreservesNewDraftsAndEmptyDraftsClearsThem(t *testing.T) {
	for _, drafts := range [][]model.Request{nil, {}} {
		t.Run(fmt.Sprintf("present=%t", drafts != nil), func(t *testing.T) {
			t.Setenv("APIX_HOME", t.TempDir())
			h := newHarness(t)
			draft := h.App.Active()
			draft.Request.URL, draft.Dirty = "https://local-draft.example.test", true
			h.click(h.App.S.Settings.Title)
			h.App.settings.sync.backupPassword = "abcdefgh"
			snapshot := syncing.Capture(h.Svc, h.App.ensureP1().globals)
			snapshot.Drafts = drafts
			authMust(t, h.App.finishSync(syncResult{action: "remote-restore", snapshot: snapshot}))
			if (h.App.Active() == draft) != (drafts == nil) {
				t.Fatal("legacy backup removed a draft or explicit empty backup kept it")
			}
		})
	}
}

func readSyncBackup(t *testing.T, path string) syncing.Snapshot {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("saved-global-secret")) {
		t.Fatal("backup contains a plaintext global")
	}
	snapshot, err := syncing.Open(data, "abcdefgh")
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestSettingsSyncOnlyOffersWebDAV(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv("APIX_HOME", t.TempDir())
			h := newHarness(t)
			h.App.ApplySettings(model.Settings{Language: lang})
			settingsRepaint(t, h)
			labels := h.App.S.Settings
			h.click(labels.Title)
			h.click(labels.Data)
			if !slices.Contains(h.hitLabels(), labels.WebDAV) {
				t.Fatal("WebDAV configuration is missing")
			}
			for _, label := range []string{"S3", "GitHub Gist", "Gitee"} {
				if slices.Contains(h.hitLabels(), label) {
					t.Fatalf("removed sync provider is still available: %s", label)
				}
			}
			h.click(labels.WebDAV)
			for _, label := range []string{labels.ConfigureWebDAV, labels.WebDAVAddress, labels.WebDAVRemotePath, labels.Username, labels.ServerPassword, labels.TestConnection} {
				if !h.shows(label) {
					t.Fatalf("WebDAV dialog is missing %q", label)
				}
			}
		})
	}
}

func TestSyncIgnoresRemovedProviderConfiguration(t *testing.T) {
	for _, provider := range []string{"s3", "github", "gitee"} {
		t.Run(provider, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("APIX_HOME", dir)
			path := filepath.Join(dir, "sync-config.json")
			config := syncConfig{Provider: provider, URL: "https://example.test", User: "example-user", File: "backup.apixbak",
				ServerSecret: "example-secret", BackupPassword: "example-password", Scheduled: true}
			if err := storage.WriteJSON(path, config); err != nil {
				t.Fatal(err)
			}
			h := newHarness(t)
			s := &h.App.settings.sync
			if s.config.Provider != "" || s.config.URL != "" || s.config.Scheduled || s.serverPassword != "" || s.backupPassword != config.BackupPassword {
				t.Fatal("removed provider configuration was reused or backup password was lost")
			}
			h.App.startSync("upload", "")
			if s.running || s.errorText != h.App.S.Settings.NotConfigured {
				t.Fatal("removed provider must not start a remote upload")
			}
			var saved syncConfig
			if err := storage.ReadJSON(path, &saved); err != nil {
				t.Fatal(err)
			}
			if saved != config {
				t.Fatal("loading removed provider configuration modified the user's data file")
			}
		})
	}
}

func TestSettingsWebDAVTestsUnsavedConnectionWithoutSyncing(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PROPFIND" || r.Header.Get("Depth") != "0" {
			t.Errorf("probe sent %s with Depth %q", r.Method, r.Header.Get("Depth"))
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "alice" || pass != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/dav/" {
			w.WriteHeader(http.StatusMultiStatus)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	h := newHarness(t)
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Data)
	h.click(h.App.S.Settings.WebDAV)
	s := &h.App.settings.sync
	s.editURL, s.editUser, s.editFile = server.URL+"/dav/", "alice", "missing/backup.apixbak"
	s.editServerPassword = "incorrect"
	settingsRepaint(t, h)
	h.click(h.App.S.Settings.TestConnection)
	h.waitFor("probe failed", func() bool { return h.shows(h.App.S.Settings.ConnectionFailed) })
	s.editServerPassword = "secret"
	settingsRepaint(t, h)
	if h.shows(h.App.S.Settings.ConnectionFailed) {
		t.Fatal("feedback still describes a previous configuration")
	}
	h.click(h.App.S.Settings.TestConnection)
	h.waitFor("probe successful", func() bool { return h.shows(h.App.S.Settings.ConnectionOK) })
	if !s.open || s.config.Provider != "" || !s.config.LastSync.IsZero() {
		t.Fatal("connection test saved settings, closed the dialog or recorded a sync")
	}
}

func TestSettingsWebDAVUploadOverwritesAndRestoreReplacesLocal(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	var saved []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "MKCOL" {
			w.WriteHeader(http.StatusCreated)
			return
		}
		if r.Method == http.MethodGet {
			if saved == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("ETag", "\"one\"")
			_, _ = w.Write(saved)
			return
		}
		if r.Method == http.MethodPut {
			// An upload overwrites, so it must not be conditional.
			if r.Header.Get("If-None-Match") != "" || r.Header.Get("If-Match") != "" {
				t.Error("upload sent a conditional header")
			}
			saved, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
		}
	}))
	defer server.Close()
	svc := fake.New()
	col, err := svc.Collections.Create("Sync me")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	h.click(h.App.S.Settings.Title)
	s := &h.App.settings.sync
	s.config = syncConfig{Provider: "webdav", URL: server.URL, File: "apix/backup.apixbak"}
	password := "abcdefgh"
	s.backupPassword = password
	store := h.App.ensureP1().globals
	want := []model.KV{{Key: "synced", Value: "remote value"}}
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	h.App.startSync("upload", "")
	settingsRepaint(t, h)
	h.waitFor("upload", func() bool { return !s.running })
	if len(saved) == 0 {
		t.Fatalf("upload failed: %s", s.errorText)
	}
	firstSync := s.config.LastSync
	if firstSync.IsZero() {
		t.Fatal("upload did not record the last successful sync")
	}
	uploaded, err := syncing.Open(saved, password)
	if err != nil || !slices.Equal(uploaded.Globals, want) {
		t.Fatalf("uploaded globals = %+v, %v", uploaded.Globals, err)
	}
	// A second upload replaces what the server holds.
	replaced := []model.KV{{Key: "synced", Value: "second upload"}}
	if err := store.Save(replaced); err != nil {
		t.Fatal(err)
	}
	s.nextUpload = time.Now().Add(-time.Second)
	settingsRepaint(t, h)
	if s.job != nil {
		t.Fatal("upload started with scheduling disabled")
	}
	s.config.Scheduled, s.config.IntervalMinutes = true, 15
	settingsRepaint(t, h)
	h.waitFor("scheduled overwrite", func() bool { return !s.running && time.Until(s.nextUpload) > 14*time.Minute })
	uploaded, err = syncing.Open(saved, password)
	if err != nil || !slices.Equal(uploaded.Globals, replaced) {
		t.Fatalf("scheduled upload did not replace the remote: %+v, %v", uploaded.Globals, err)
	}
	if err := store.Save(nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.Collections.Delete(col.ID); err != nil {
		t.Fatal(err)
	}
	s.config.Scheduled = false
	labels := h.App.S.Settings
	h.click(labels.Data)
	settingsReveal(t, h, labels.RestoreRemote)
	h.click(labels.RestoreRemote)
	if !s.restoreOpen || !h.shows(labels.RestoreWarning) || slices.Contains(h.hitLabels(), labels.BackupPassword) {
		t.Fatal("remote restore should only ask for confirmation")
	}
	collectionsOption(h, labels.RestoreRemote)
	h.waitFor("remote restore with configured password", func() bool { _, ok := svc.Collections.Get(col.ID); return !s.running && ok })
	var config syncConfig
	if err := storage.ReadJSON(filepath.Join(h.App.settings.dir, "sync-config.json"), &config); err != nil ||
		!config.LastSync.After(firstSync) || !config.LastSync.Equal(s.config.LastSync) {
		t.Fatalf("last sync after restore = %v, persisted = %v, error = %v", s.config.LastSync, config.LastSync, err)
	}
	if !slices.Equal(store.List(), replaced) {
		t.Fatalf("restored globals = %+v", store.List())
	}
}

func TestWebDAVUploadNotifications(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			t.Setenv("APIX_HOME", t.TempDir())
			var status atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut {
					t.Errorf("unexpected method: %s", r.Method)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_, _ = io.Copy(io.Discard, r.Body)
				w.WriteHeader(int(status.Load()))
			}))
			defer server.Close()
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Theme = theme
			h.App.ApplySettings(settings)
			s := &h.App.settings.sync
			s.config = syncConfig{Provider: "webdav", URL: server.URL, File: "backup.apixbak", Scheduled: true, IntervalMinutes: 5}
			s.backupPassword = "abcdefgh"
			s.nextUpload = time.Now().Add(time.Hour)
			for _, step := range []struct {
				name      string
				scheduled bool
				status    int
				toast     bool
			}{
				{"scheduled success", true, http.StatusCreated, false},
				{"manual success with scheduling enabled", false, http.StatusCreated, true},
				{"first scheduled failure", true, http.StatusInternalServerError, true},
				{"repeated scheduled failure", true, http.StatusInternalServerError, false},
				{"manual failure", false, http.StatusInternalServerError, true},
				{"scheduled failure after manual failure", true, http.StatusInternalServerError, false},
				{"different scheduled failure", true, http.StatusServiceUnavailable, true},
				{"repeated different failure", true, http.StatusServiceUnavailable, false},
				{"scheduled recovery", true, http.StatusCreated, false},
				{"failure after scheduled recovery", true, http.StatusServiceUnavailable, true},
				{"manual recovery", false, http.StatusCreated, true},
				{"failure after manual recovery", true, http.StatusServiceUnavailable, true},
				{"manual repeated failure", false, http.StatusServiceUnavailable, true},
				{"manual repeated failure again", false, http.StatusServiceUnavailable, true},
			} {
				h.App.toasts = nil
				status.Store(int32(step.status))
				lastSync := s.config.LastSync
				if step.scheduled {
					s.nextUpload = time.Now().Add(-time.Second)
				} else {
					h.App.startSync("upload", "")
				}
				settingsRepaint(t, h)
				h.waitFor(step.name, func() bool { return !s.running })
				if (len(h.App.toasts) > 0) != step.toast {
					t.Fatalf("%s: toasts = %+v, want toast = %t", step.name, h.App.toasts, step.toast)
				}
				if step.status == http.StatusCreated {
					if s.errorText != "" || !s.config.LastSync.After(lastSync) {
						t.Fatalf("%s: success did not clear the error or update last sync: %s", step.name, s.errorText)
					}
					var saved syncConfig
					authMust(t, storage.ReadJSON(filepath.Join(h.App.settings.dir, "sync-config.json"), &saved))
					if !saved.LastSync.Equal(s.config.LastSync) {
						t.Fatalf("%s: last sync was not persisted", step.name)
					}
					if step.toast && (h.App.toasts[0].title != h.App.S.Settings.UploadDone || h.App.toasts[0].kind != ui.ToastSuccess) {
						t.Fatalf("%s: manual success notification changed", step.name)
					}
				} else {
					message := fmt.Sprintf("WebDAV PUT: %d %s", step.status, http.StatusText(step.status))
					if s.errorText != message || !s.config.LastSync.Equal(lastSync) {
						t.Fatalf("%s: error = %q or failed upload changed last sync", step.name, s.errorText)
					}
					if step.toast && (h.App.toasts[0].title != h.App.S.Settings.SyncError || h.App.toasts[0].detail != message || h.App.toasts[0].kind != ui.ToastError) {
						t.Fatalf("%s: failure notification changed", step.name)
					}
				}
			}
		})
	}
}

func TestRestoreReplacesLocalDataAndRollsBackFailure(t *testing.T) {
	for _, action := range []string{"restore", "remote-restore"} {
		for _, phase := range []string{"", "delete", "save", "history"} {
			t.Run(action+"/"+phase, func(t *testing.T) {
				fail := phase != ""
				dir := t.TempDir()
				t.Setenv("APIX_HOME", dir)
				h := startCollectionWorkspace(t)
				a := h.App
				a.settings.sync.backupPassword = "abcdefgh"
				store := a.ensureP1().globals
				authMust(t, store.Save([]model.KV{{Key: "host", Value: "local"}}))
				draft := a.Active()
				draft.Request.URL, draft.Dirty = "https://local-draft.example.test", true
				previous, captureErr := a.captureSyncSnapshot(false)
				authMust(t, captureErr)
				remoteEnv := previous.Environments[0]
				remoteEnv.ID, remoteEnv.Variables = "remote-env", []model.KV{{Key: "host", Value: "remote"}}
				incoming := syncing.Snapshot{Version: 1, Settings: previous.Settings, Globals: []model.KV{{Key: "host", Value: "remote"}},
					Collections:  []model.Collection{{Version: 1, ID: "remote-col", Name: "Remote", Items: []model.Item{}, EnvironmentScope: &model.CollectionEnvironmentScope{}}},
					Environments: []model.Environment{remoteEnv}}
				incoming.Settings.DefaultEnvID, incoming.Settings.ActiveEnvID = remoteEnv.ID, remoteEnv.ID
				var failure error
				if fail {
					failure = errors.New("restore write failed")
					if phase == "history" {
						a.Svc.History = &syncFailHistoryOnce{HistoryService: a.Svc.History, err: failure}
					} else {
						a.Svc.Environments = &syncFailEnvironmentOnce{EnvironmentService: a.Svc.Environments, phase: phase, err: failure}
					}
				}
				err := a.finishSync(syncResult{action: action, snapshot: incoming})
				if fail && !errors.Is(err, failure) || !fail && err != nil {
					t.Fatalf("restore error = %v", err)
				}
				safety := readSyncBackup(t, filepath.Join(dir, "before-restore.apixbak"))
				if !reflect.DeepEqual(safety, previous) {
					t.Fatal("safety copy did not retain the local snapshot and drafts")
				}
				got := syncing.Capture(a.Svc, store)
				if fail {
					want := previous
					want.Drafts, want.LoadStudio = nil, nil
					if !reflect.DeepEqual(got, want) || a.Active() != draft || !draft.Dirty {
						t.Fatal("failed restore did not roll back local data and keep the draft")
					}
				} else {
					if len(got.Collections) != 1 || got.Collections[0].ID != "remote-col" || !reflect.DeepEqual(got.Environments, incoming.Environments) || !slices.Equal(got.Globals, incoming.Globals) || got.Settings.DefaultEnvID != remoteEnv.ID {
						t.Fatalf("remote data did not replace local data: %+v", got)
					}
				}
				reopened := workspaceStore(t)
				if !reflect.DeepEqual(reopened.Collections().List(), a.Svc.Collections.List()) || !reflect.DeepEqual(reopened.Environments().List(), a.Svc.Environments.List()) || !reflect.DeepEqual(reopened.Settings().Get(), a.Svc.Settings.Get()) {
					t.Fatal("restored or rolled-back data differs on disk")
				}
			})
		}
	}
}

type syncFailEnvironmentOnce struct {
	service.EnvironmentService
	phase string
	err   error
}

func (s *syncFailEnvironmentOnce) Save(env model.Environment) error {
	if s.phase == "save" && s.err != nil {
		err := s.err
		s.err = nil
		return err
	}
	return s.EnvironmentService.Save(env)
}

func (s *syncFailEnvironmentOnce) Delete(id string) error {
	if s.phase == "delete" && s.err != nil {
		err := s.err
		s.err = nil
		return err
	}
	return s.EnvironmentService.Delete(id)
}

type syncFailHistoryOnce struct {
	service.HistoryService
	err error
}

func (s *syncFailHistoryOnce) Clear() error {
	if s.err != nil {
		err := s.err
		s.err = nil
		return err
	}
	return s.HistoryService.Clear()
}

func TestRestoreFromAnEmptyServerLeavesLocalDataAlone(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	svc := fake.New()
	col, err := svc.Collections.Create("Keep me")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	h.click(h.App.S.Settings.Title)
	s := &h.App.settings.sync
	s.config = syncConfig{Provider: "webdav", URL: server.URL, File: "apix/backup.apixbak"}
	s.backupPassword = "abcdefgh"
	h.App.startSync("remote-restore", "")
	settingsRepaint(t, h)
	h.waitFor("failed restore", func() bool { return !s.running })
	if _, ok := svc.Collections.Get(col.ID); !ok {
		t.Fatal("a failed restore deleted the local collection")
	}
}

func TestRestoreLeavesLocalDataWhenSafetyCopyFails(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APIX_HOME", dir)
	svc := fake.New()
	col, err := svc.Collections.Create("Local")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	h.click(h.App.S.Settings.Title)
	a := h.App
	a.settings.sync.backupPassword = "abcdefgh"
	store := a.ensureP1().globals
	prior := []model.KV{{Key: "token", Value: "before-restore"}}
	if err := store.Save(prior); err != nil {
		t.Fatal(err)
	}
	incoming := syncing.Capture(a.Svc, store)
	incoming.Globals[0].Value = "incoming"
	incoming.Collections = []model.Collection{{Version: 1, ID: "other", Name: "Remote"}}
	// A directory where the safety copy must go makes the restore fail before
	// anything local changes.
	if err := os.Mkdir(filepath.Join(dir, "before-restore.apixbak"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.finishSync(syncResult{action: "remote-restore", snapshot: incoming}); err == nil {
		t.Fatal("expected the restore to fail")
	}
	if !slices.Equal(store.List(), prior) {
		t.Fatalf("failed restore changed globals: %+v", store.List())
	}
	if _, ok := svc.Collections.Get(col.ID); !ok {
		t.Fatal("failed restore deleted the local collection")
	}
}

func TestScheduledUploadResumesAfterRestartWithSavedCredentials(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	var saved []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			saved, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()
	svc := fake.New()
	if _, err := svc.Collections.Create("Cloud"); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, svc)
	s := &h.App.settings.sync
	s.editURL, s.editUser, s.editFile = server.URL, "alice", "apix/backup.apixbak"
	s.editBackupPassword = "backup-pass"
	h.App.saveBackupPassword()
	if s.errorText != "" {
		t.Fatalf("save backup password: %s", s.errorText)
	}
	s.editServerPassword = "server-secret"
	h.App.configureSync()
	if s.errorText != "" {
		t.Fatalf("configure: %s", s.errorText)
	}

	// A restart can only recover what sync-config.json holds.
	restarted := newHarness(t, svc)
	r := &restarted.App.settings.sync
	if r.serverPassword != "server-secret" || r.backupPassword != "backup-pass" || r.config.Provider != "webdav" {
		t.Fatalf("saved credentials not restored: server=%q backup=%q provider=%q", r.serverPassword, r.backupPassword, r.config.Provider)
	}
	restarted.click(restarted.App.S.Settings.Title)
	restarted.click(restarted.App.S.Settings.Data)
	restarted.click(restarted.App.S.Settings.WebDAV)
	if !r.open || r.editServerPassword != "server-secret" {
		t.Fatal("WebDAV form did not prefill the saved server password")
	}
	if restarted.shows("server-secret") || restarted.shows("backup-pass") {
		t.Fatal("WebDAV form revealed a password in plain text")
	}
	labels := restarted.App.S.Settings
	collectionsOption(restarted, labels.ShowPassword+": "+labels.ServerPassword)
	if !restarted.shows("server-secret") || restarted.shows("backup-pass") {
		t.Fatal("revealing the server password exposed the backup password")
	}
	restarted.click(labels.Cancel)
	restarted.click(labels.WebDAV)
	if restarted.shows("server-secret") {
		t.Fatal("reopening WebDAV settings should mask the server password")
	}
	restarted.click(labels.Cancel)
	r.config.Scheduled = true
	r.nextUpload = time.Now().Add(-time.Second)
	restarted.App.saveSyncConfig()
	settingsRepaint(t, restarted)
	restarted.waitFor("scheduled upload after restart", func() bool { return !r.running && len(saved) > 0 })
	if _, err := syncing.Open(saved, "backup-pass"); err != nil {
		t.Fatalf("uploaded backup did not use the saved password: %v", err)
	}
}
