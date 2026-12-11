package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/apix/apix/internal/globals"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/mtls"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/storage"
	"github.com/apix/apix/internal/syncing"
	"github.com/vivaui/viva/ui"
)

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
	s.editProvider, s.editURL, s.editUser, s.editFile = "webdav", server.URL, "alice", "apix/backup.apixbak"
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
