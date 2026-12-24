package syncing

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"github.com/apix/apix/internal/globals"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/store"
)

func TestEncryptedBackupRoundTripAndWrongPassword(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	svc := fake.New()
	col, err := svc.Collections.Create("Secrets")
	if err != nil {
		t.Fatal(err)
	}
	col.Variables = []model.KV{{Key: "token", Value: "super secret"}}
	if err := svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	snapshot := Capture(svc)
	data, err := Seal(snapshot, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "" || bytes.Contains(data, []byte("super secret")) {
		t.Fatal("backup contains plaintext")
	}
	if _, err := Open(data, "incorrect password"); !errors.Is(err, ErrPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	opened, err := Open(data, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	other := fake.New()
	if err := Apply(other, opened); err != nil {
		t.Fatal(err)
	}
	if got := Capture(other).Collections; len(got) != 1 || got[0].Variables[0].Value != "super secret" {
		t.Fatalf("restored collections: %+v", got)
	}
}

func TestBackupDraftsPresenceAndCredentialsRoundTrip(t *testing.T) {
	req := model.NewRequest("draft")
	req.URL = "https://user:pass@draft.example.test"
	req.Auth = model.Auth{Type: model.AuthBearer, Token: "draft-secret"}
	req.PreScript, req.TestScript = "console.log('before')", "console.log('after')"
	for _, drafts := range [][]model.Request{nil, {}, {req}} {
		data, err := Seal(Snapshot{Version: 1, Drafts: drafts}, "abcdefgh")
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte("draft-secret")) || bytes.Contains(data, []byte("user:pass")) {
			t.Fatal("backup contains plaintext draft credentials")
		}
		opened, err := Open(data, "abcdefgh")
		if err != nil || !reflect.DeepEqual(opened.Drafts, drafts) {
			t.Fatalf("drafts did not round trip: %+v, %v", opened.Drafts, err)
		}
	}
}

func TestLegacyBackupPreservesGlobalsButExplicitEmptyClears(t *testing.T) {
	svc := fake.New()
	store := globals.NewMemory(model.KV{Key: "keep", Value: "local"})
	const password = "abcdefgh"
	for _, vars := range [][]model.KV{nil, {}} {
		data, err := Seal(Snapshot{Version: 1, Globals: vars}, password)
		if err != nil {
			t.Fatal(err)
		}
		opened, err := Open(data, password)
		if err != nil || (opened.Globals == nil) != (vars == nil) {
			t.Fatalf("scope presence did not round trip: %+v, %v", opened, err)
		}
		if err := Apply(svc, opened, store); err != nil {
			t.Fatal(err)
		}
		if (len(store.List()) == 0) != (vars != nil) {
			t.Fatalf("unexpected scope after restore: %+v", store.List())
		}
	}
}

func TestApplyReplacesEnvironmentNamespace(t *testing.T) {
	for _, sameIDs := range []bool{false, true} {
		t.Run(map[bool]string{false: "different_ids", true: "swapped_names"}[sameIDs], func(t *testing.T) {
			dir := t.TempDir()
			disk, err := store.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			svc := service.Services{Collections: disk.Collections(), Environments: disk.Environments(), Settings: disk.Settings(), History: disk.History()}
			for _, env := range []model.Environment{
				{Version: 1, ID: "local-default", Name: "默认环境"},
				{Version: 1, ID: "local-dev", Name: "Development"},
				{Version: 1, ID: "local-only", Name: "Local only"},
			} {
				if err := svc.Environments.Save(env); err != nil {
					t.Fatal(err)
				}
			}
			settings := model.DefaultSettings()
			settings.DefaultEnvID, settings.ActiveEnvID = "local-default", "local-dev"
			if err := svc.Settings.Save(settings); err != nil {
				t.Fatal(err)
			}
			next := Snapshot{Version: 1, Settings: settings, Environments: []model.Environment{
				{Version: 1, ID: "remote-default", Name: "默认环境", Variables: []model.KV{{Key: "host", Value: "remote"}}},
				{Version: 1, ID: "remote-dev", Name: "Development"},
			}}
			if sameIDs {
				next.Environments[0].ID, next.Environments[1].ID = "local-dev", "local-default"
			}
			next.Settings.DefaultEnvID, next.Settings.ActiveEnvID = next.Environments[0].ID, next.Environments[1].ID
			if err := Apply(svc, next); err != nil {
				t.Fatal(err)
			}
			want := Capture(svc)
			if len(want.Environments) != 2 || !reflect.DeepEqual(want.Settings, next.Settings) {
				t.Fatalf("restored data = %+v", want)
			}
			for _, env := range next.Environments {
				if got, ok := svc.Environments.Get(env.ID); !ok || !reflect.DeepEqual(got, env) {
					t.Fatalf("environment %s = %+v, exists %t", env.ID, got, ok)
				}
			}
			reopened, err := store.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(reopened.Environments().List(), svc.Environments.List()) || !reflect.DeepEqual(reopened.Settings().Get(), next.Settings) {
				t.Fatal("restored environments or settings did not persist")
			}
		})
	}
}

func TestWebDAVLeadingSlashIsRelativeToBase(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "PROPFIND" && r.URL.Path == "/dav/apix/" && r.Header.Get("Depth") == "0":
			w.WriteHeader(http.StatusMultiStatus)
		case r.Method == http.MethodGet && r.URL.Path == "/dav/apix/backup.apixbak":
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	for _, file := range []string{"apix/backup.apixbak", "/apix/backup.apixbak"} {
		client, err := NewWebDAV(WebDAVConfig{URL: server.URL + "/dav/", File: file})
		if err != nil {
			t.Fatal(err)
		}
		if err := client.Test(context.Background()); err != nil {
			t.Fatalf("probe for %q: %v", file, err)
		}
		if _, _, err := client.Get(context.Background()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("get for %q: %v", file, err)
		}
	}
	for _, file := range []string{"/", "//apix/backup.apixbak", "/../outside"} {
		if _, err := NewWebDAV(WebDAVConfig{URL: server.URL, File: file}); err == nil {
			t.Errorf("accepted invalid path %q", file)
		}
	}
}

func TestWebDAVOverwriteReplacesRemoteAndNoCredentialRedirect(t *testing.T) {
	var data []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "u" || pass != "p" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/apix" && r.Method == "MKCOL" {
			w.WriteHeader(http.StatusCreated)
			return
		}
		if r.URL.Path != "/apix/backup.apixbak" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodGet {
			if data == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
			return
		}
		// An overwrite must not be conditional: a stale If-Match would refuse it.
		if r.Header.Get("If-Match") != "" || r.Header.Get("If-None-Match") != "" {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		data, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	client, err := NewWebDAV(WebDAVConfig{URL: server.URL, User: "u", Password: "p", File: "apix/backup.apixbak"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := Download(ctx, client, "abcdefgh"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing backup: %v", err)
	}
	const password = "abcdefgh"
	first := Snapshot{Version: 1, Collections: []model.Collection{{Version: 1, ID: "a", Name: "first"}}}
	if err := Replace(ctx, client, first, password); err != nil {
		t.Fatal(err)
	}
	second := Snapshot{Version: 1, Collections: []model.Collection{{Version: 1, ID: "b", Name: "second"}}}
	// A second upload replaces the first without reading it first.
	if err := Replace(ctx, client, second, password); err != nil {
		t.Fatalf("overwrite refused: %v", err)
	}
	opened, err := Download(ctx, client, password)
	if err != nil {
		t.Fatal(err)
	}
	if len(opened.Collections) != 1 || opened.Collections[0].Name != "second" {
		t.Fatalf("remote was not replaced: %+v", opened.Collections)
	}
	if _, err := NewWebDAV(WebDAVConfig{URL: "http://example.com/dav", File: "apix/backup.apixbak"}); err == nil {
		t.Fatal("HTTP outside loopback allowed credentials")
	}
	if _, err := NewWebDAV(WebDAVConfig{URL: server.URL, File: "../outside"}); err == nil {
		t.Fatal("path escape allowed")
	}
}
