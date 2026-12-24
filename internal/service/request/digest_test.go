package request

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/apix/apix/internal/model"
)

// digestParams returns the challenge/authorization parameters of a Digest
// header, which this package's client always writes with quoted values.
func digestParams(header string) map[string]string {
	header = strings.TrimPrefix(header, "Digest ")
	params := map[string]string{}
	for _, part := range strings.Split(header, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		params[key] = strings.Trim(value, `"`)
	}
	return params
}

func md5Hex(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

func TestSendDigestChallengeRetriesOnceAndReplaysBody(t *testing.T) {
	realm, nonce := "apix", "nonce-1"
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		if auth := r.Header.Get("Authorization"); auth == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="other", Digest realm="`+realm+`", nonce="`+nonce+`", qop="auth", algorithm=MD5, opaque="op"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		params := digestParams(r.Header.Get("Authorization"))
		ha1 := md5Hex("user:" + realm + ":pass")
		ha2 := md5Hex(r.Method + ":" + params["uri"])
		want := md5Hex(ha1 + ":" + nonce + ":" + params["nc"] + ":" + params["cnonce"] + ":auth:" + ha2)
		if params["username"] != "user" || params["realm"] != realm || params["uri"] != "/items?q=1" || params["qop"] != "auth" || params["nc"] != "00000001" || params["opaque"] != "op" || params["response"] != want {
			t.Errorf("bad digest authorization: %#v (want response %s)", params, want)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	req := model.NewRequest("r")
	req.Method = model.MethodPost
	req.URL = server.URL + "/items?q=1"
	req.Body.Mode, req.Body.Text = model.BodyJSON, `{"hello":"world"}`
	req.Auth = model.Auth{Type: model.AuthDigest, Username: "user", Password: "pass"}
	res, err := New().Send(context.Background(), req, nil)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("digest send: %d %v", res.StatusCode, err)
	}
	if len(bodies) != 2 || bodies[0] != `{"hello":"world"}` || bodies[1] != bodies[0] {
		t.Fatalf("body was not replayed: %#v", bodies)
	}
	if len(res.Timeline) == 0 {
		t.Error("timeline missing after retry")
	}
}

func TestSendDigestRetriesAreNarrow(t *testing.T) {
	for name, cfg := range map[string]model.Auth{
		"explicit authorization": {Type: model.AuthDigest, Username: "user", Password: "pass"},
		"missing username":       {Type: model.AuthDigest},
		"plain 401":              {Type: model.AuthNone},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("WWW-Authenticate", `Digest realm="r", nonce="n", qop="auth"`)
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer server.Close()
			req := model.NewRequest("r")
			req.URL, req.Auth = server.URL, cfg
			if name == "explicit authorization" {
				req.Headers = []model.KV{{Key: "Authorization", Value: "Digest user, stale"}}
			}
			res, err := New().Send(context.Background(), req, nil)
			if err != nil || res.StatusCode != http.StatusUnauthorized || calls.Load() != 1 {
				t.Fatalf("unexpected retry: status %d calls %d err %v", res.StatusCode, calls.Load(), err)
			}
		})
	}
}

func TestSendDigestWithoutChallengeStaysUnauthorized(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	req := model.NewRequest("r")
	req.URL = server.URL
	req.Auth = model.Auth{Type: model.AuthDigest, Username: "user", Password: "pass"}
	res, err := New().Send(context.Background(), req, nil)
	if err != nil || res.StatusCode != http.StatusUnauthorized || calls.Load() != 1 {
		t.Fatalf("status %d calls %d err %v", res.StatusCode, calls.Load(), err)
	}
}
