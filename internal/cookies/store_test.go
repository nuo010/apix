package cookies

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/apix/apix/internal/model"
)

func TestPersistentCookieStoreAndJar(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	u, _ := url.Parse("https://api.example.com/v1/items")
	s.SetCookies(u, []*http.Cookie{
		{Name: "sid", Value: "abc123", Path: "/", Secure: true, HttpOnly: true},
		{Name: "theme", Value: "dark", Domain: ".example.com", Path: "/"},
	})

	// Matches HTTPS on api.example.com.
	got := s.Cookies(u)
	if len(got) != 2 {
		t.Fatalf("https cookies = %+v, want 2", got)
	}
	// Plain HTTP excludes Secure cookie.
	httpURL, _ := url.Parse("http://api.example.com/v1/items")
	gotHTTP := s.Cookies(httpURL)
	if len(gotHTTP) != 1 || gotHTTP[0].Name != "theme" {
		t.Fatalf("http cookies = %+v, want only theme", gotHTTP)
	}

	// Manual Upsert & persistence across reopen.
	if err := s.Upsert(model.Cookie{Domain: "local.test", Path: "/api", Name: "manual", Value: "v1", Expires: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.List()) != 3 {
		t.Fatalf("reopened list = %+v, want 3", reopened.List())
	}
	if err := reopened.Delete("local.test", "/api", "manual"); err != nil {
		t.Fatal(err)
	}
	if len(reopened.List()) != 2 {
		t.Fatalf("after delete = %+v, want 2", reopened.List())
	}
	if err := reopened.ClearDomain("example.com"); err != nil {
		t.Fatal(err)
	}
	if len(reopened.List()) != 1 {
		t.Fatalf("after clear domain = %+v, want 1", reopened.List())
	}
	if err := reopened.ClearAll(); err != nil {
		t.Fatal(err)
	}
	if len(reopened.List()) != 0 {
		t.Fatalf("after clear all = %+v, want 0", reopened.List())
	}
}
