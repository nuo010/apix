package model

import (
	"strings"
	"testing"
	"time"
)

func TestHistoryOmitsStructuredCredentialsWithoutChangingDraft(t *testing.T) {
	draft := NewRequest("r")
	draft.URL = "https://user:password@example.test/path"
	draft.Auth = Auth{Type: AuthBearer, Token: "token"}
	draft.Headers = []KV{{Key: "Authorization", Value: "secret"}, {Key: "X-Keep", Value: "yes"}}
	entry := HistoryEntry{Request: draft}
	entry.OmitCredentials()
	if !entry.CredentialsOmitted || entry.Request.Auth != (Auth{Type: AuthNone}) || entry.Request.URL != "https://example.test/path" || len(entry.Request.Headers) != 1 || entry.Request.Headers[0].Key != "X-Keep" {
		t.Fatalf("unexpected history request: %#v", entry)
	}
	if len(draft.Headers) != 2 || draft.Headers[0].Value != "secret" || draft.Auth.Token != "token" {
		t.Fatal("redaction changed the request draft")
	}
}

func TestHistorySnapshotBoundsBodyAndDropsSessionCookies(t *testing.T) {
	r := &Response{
		StatusCode: 200,
		Status:     "200 OK",
		Headers:    []KV{{Key: "set-cookie", Value: "sid=secret"}, {Key: "X-Keep", Value: "yes"}},
		Body:       []byte(strings.Repeat("é", 3000)),
		Size:       6000,
		Duration:   40 * time.Millisecond,
		Timeline:   []Phase{{Kind: PhaseDNS, Duration: 5 * time.Millisecond}},
	}
	s := r.HistorySnapshot()
	if len([]rune(s.BodyPreview)) != 2048 || !s.Truncated || s.BodyBytes != 6000 {
		t.Fatalf("snapshot body not bounded: runes=%d truncated=%v bytes=%d", len([]rune(s.BodyPreview)), s.Truncated, s.BodyBytes)
	}
	if len(s.Headers) != 1 || s.Headers[0].Key != "X-Keep" {
		t.Fatalf("snapshot headers = %#v, want only X-Keep", s.Headers)
	}
	if s.ContentType != "" || s.Status != "200 OK" || len(s.Timeline) != 1 {
		t.Fatalf("snapshot lost response facts: %#v", s)
	}
	s.Headers[0].Value = "changed"
	s.Timeline[0].Duration = time.Second
	if r.Headers[1].Value != "yes" || r.Timeline[0].Duration != 5*time.Millisecond {
		t.Fatal("snapshot aliases the live response")
	}
	small := &Response{Body: []byte("ok")}
	if got := small.HistorySnapshot(); got.Truncated || got.BodyBytes != 2 || got.BodyPreview != "ok" {
		t.Fatalf("small response snapshot = %#v", got)
	}
}

func TestHistorySnapshotRedactsCredentialFields(t *testing.T) {
	jsonBody := `{"user":"ada","password":"hunter2","nested":{"access_token":"abc.def","keep":1},"tokens":["x"]}`
	s := (&Response{Body: []byte(jsonBody)}).HistorySnapshot()
	if strings.Contains(s.BodyPreview, "hunter2") || strings.Contains(s.BodyPreview, "abc.def") {
		t.Fatalf("snapshot leaked credentials: %s", s.BodyPreview)
	}
	if !strings.Contains(s.BodyPreview, `"password":"***"`) || !strings.Contains(s.BodyPreview, `"access_token":"***"`) || !strings.Contains(s.BodyPreview, `"user":"ada"`) {
		t.Fatalf("snapshot did not keep structure: %s", s.BodyPreview)
	}
	form := (&Response{Body: []byte("user=ada&password=hunter2&x=1")}).HistorySnapshot()
	if form.BodyPreview != "user=ada&password=***&x=1" {
		t.Fatalf("form redaction = %q", form.BodyPreview)
	}
	plain := (&Response{Body: []byte("tokenization notes")}).HistorySnapshot()
	if plain.BodyPreview != "tokenization notes" {
		t.Fatalf("plain text changed: %q", plain.BodyPreview)
	}
}

func TestHistorySnapshotKeepsBoundedRedactedRedirects(t *testing.T) {
	hops := make([]RedirectHop, 25)
	for i := range hops {
		hops[i] = RedirectHop{StatusCode: 302, Target: "https://user:pass@example.test/next?token=abc", Followed: true}
	}
	s := (&Response{Redirects: hops}).HistorySnapshot()
	if len(s.Redirects) != 20 {
		t.Fatalf("redirects = %d, want 20", len(s.Redirects))
	}
	if target := s.Redirects[0].Target; strings.Contains(target, "user:pass") || strings.Contains(target, "abc") {
		t.Fatalf("redirect target leaked credentials: %s", target)
	}
	if !strings.HasPrefix(s.Redirects[0].Target, "https://example.test/next?token=***") {
		t.Fatalf("redirect target = %q", s.Redirects[0].Target)
	}
	s.Redirects[0].Target = "changed"
	if hops[0].Target == "changed" {
		t.Fatal("snapshot aliases live redirects")
	}
}

func TestHistoryOmitCredentialsRedactsQueryValues(t *testing.T) {
	entry := HistoryEntry{Request: NewRequest("r")}
	entry.Request.URL = "https://example.test/cb?user=ada&token=abc&keep=1"
	entry.OmitCredentials()
	if entry.Request.URL != "https://example.test/cb?user=ada&token=***&keep=1" || !entry.CredentialsOmitted {
		t.Fatalf("history URL = %q omitted=%v", entry.Request.URL, entry.CredentialsOmitted)
	}
	plain := HistoryEntry{Request: NewRequest("p")}
	plain.Request.URL = "https://example.test/search?q=token"
	plain.OmitCredentials()
	if plain.Request.URL != "https://example.test/search?q=token" || plain.CredentialsOmitted {
		t.Fatalf("non-credential URL changed: %q", plain.Request.URL)
	}
}

func TestHistoryOmitsCredentialsFromSentSnapshotIndependently(t *testing.T) {
	draft := NewRequest("r")
	draft.URL = "https://example.test/{{id}}?token=draft-secret"
	sent := draft.Clone()
	sent.URL = "https://example.test/42?token=live-secret"
	sent.Auth = Auth{Type: AuthBearer, Token: "live-token"}
	sent.Headers = []KV{{Key: "Cookie", Value: "sid=live"}, {Key: "X-Keep", Value: "yes"}}
	entry := HistoryEntry{Request: draft, SentRequest: &sent}
	entry.OmitCredentials()
	if entry.SentRequest == nil || entry.SentRequest.URL != "https://example.test/42?token=***" ||
		entry.SentRequest.Auth.Type != AuthNone || len(entry.SentRequest.Headers) != 1 ||
		entry.SentRequest.Headers[0].Key != "X-Keep" {
		t.Fatalf("sent snapshot not redacted: %#v", entry.SentRequest)
	}
	if !strings.Contains(entry.Request.URL, "token=***") || strings.Contains(entry.Request.URL, "draft-secret") || sent.Headers[0].Value != "sid=live" {
		t.Fatalf("redaction changed the draft or the caller's snapshot: %#v", entry.Request)
	}
	if !entry.CredentialsOmitted {
		t.Fatal("credentials omission flag not set")
	}
}
