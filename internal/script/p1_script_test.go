package script

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apix/apix/internal/cookies"
	"github.com/apix/apix/internal/model"
)

func TestPMSendRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-From", "subreq")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"method":"` + r.Method + `","auth":"` + r.Header.Get("Authorization") + `"}`))
	}))
	defer srv.Close()

	req := model.NewRequest("r1")
	out := RunPreWithOptions(`
		pm.sendRequest({
			url: "`+srv.URL+`",
			method: "POST",
			header: {"Authorization": "Bearer sub-token"},
			body: {mode: "raw", raw: "hello"}
		}, function(err, res) {
			if (err) throw err;
			pm.expect(res.code).to.equal(200);
			pm.expect(res.headers.get("x-from")).to.equal("subreq");
			var data = res.json();
			pm.environment.set("subAuth", data.auth);
			pm.variables.set("subMethod", data.method);
		});
	`, &req, nil, 0, RunOptions{Context: context.Background()})
	if out.Err != nil {
		t.Fatalf("sendRequest failed: %v", out.Err)
	}
	if len(out.EnvMutations) != 1 || out.EnvMutations[0].Key != "subAuth" || out.EnvMutations[0].Value != "Bearer sub-token" {
		t.Fatalf("env mutations = %+v", out.EnvMutations)
	}
}

func TestExtendedPMAPIsAndMutations(t *testing.T) {
	jar := cookies.NewMemory()
	req := model.NewRequest("req-42")
	req.Name = "Get Users"
	req.URL = "https://api.test/users?page=1"
	req.Body = model.Body{Mode: model.BodyRaw, Text: "old-body"}

	out := RunPreWithOptions(`
		pm.expect(pm.info.eventName).to.equal("prerequest");
		pm.expect(pm.info.requestName).to.equal("Get Users");
		pm.expect(pm.info.requestId).to.equal("req-42");
		pm.expect(pm.info.iteration).to.equal(2);
		pm.expect(pm.info.iterationCount).to.equal(5);

		pm.expect(pm.globals.get("g1")).to.equal("global-val");
		pm.globals.set("g2", "new-global");
		pm.expect(pm.globals.get("g2")).to.equal("new-global");
		pm.globals.unset("g1");
		pm.expect(pm.globals.has("g1")).to.equal(false);

		pm.expect(pm.iterationData.get("rowKey")).to.equal("rowVal");
		pm.expect(pm.variables.replaceIn("{{g2}}-{{rowKey}}-{{$uuid}}")).to.include("new-global-rowVal-");

		pm.expect(pm.uuid().length).to.equal(36);
		pm.expect(pm.getTimestamp()).to.be.above(1700000000);

		// Query mutations
		pm.expect(pm.request.url.query.get("page")).to.equal("1");
		pm.request.url.query.upsert({key: "page", value: "2"});
		pm.request.url.query.add({key: "sort", value: "asc"});
		pm.expect(pm.request.url.includes("page=2")).to.equal(true);
		pm.expect(pm.request.url.includes("sort=asc")).to.equal(true);

		// Body mutations
		pm.expect(pm.request.body.raw).to.equal("old-body");
		pm.request.body.raw = '{"updated":true}';
		pm.request.body.mode = "json";

		// Cookie jar API
		var cj = pm.cookies.jar();
		cj.set("https://api.test", "sid", "cookie-123", function(err) {
			if (err) throw err;
		});
		cj.get("https://api.test", "sid", function(err, val) {
			if (err) throw err;
			pm.expect(val).to.equal("cookie-123");
		});
	`, &req, nil, 0, RunOptions{
		Globals:        []model.KV{{Key: "g1", Value: "global-val"}},
		IterationData:  []model.KV{{Key: "rowKey", Value: "rowVal"}},
		Iteration:      2,
		IterationCount: 5,
		CookieJar:      jar,
	})
	if out.Err != nil {
		t.Fatalf("extended APIs failed: %v", out.Err)
	}
	if req.Body.Mode != model.BodyJSON || req.Body.Text != `{"updated":true}` {
		t.Fatalf("body = %+v", req.Body)
	}
	if !strings.Contains(req.URL, "page=2") || !strings.Contains(req.URL, "sort=asc") {
		t.Fatalf("url = %q", req.URL)
	}
	if len(out.GlobalMutations) != 2 {
		t.Fatalf("global mutations = %+v", out.GlobalMutations)
	}
	if len(jar.List()) != 1 || jar.List()[0].Value != "cookie-123" {
		t.Fatalf("jar = %+v", jar.List())
	}
}

func TestCryptoJSAndSandboxedRequire(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "math.js"), []byte(`exports.double = function(x) { return x * 2; };`), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.js"), []byte(`exports.secret = "leak";`), 0o600); err != nil {
		t.Fatal(err)
	}

	req := model.NewRequest("c1")
	out := RunPreWithOptions(`
		var C = require("crypto-js");
		pm.expect(C.MD5("hello").toString()).to.equal("5d41402abc4b2a76b9719d911017c592");
		pm.expect(C.SHA1("hello").toString()).to.equal("aaf4c61ddcc5e8a2dabede0f3b482cd9aea9434d");
		pm.expect(C.SHA256("hello").toString()).to.equal("2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824");
		pm.expect(C.HmacSHA256("msg", "key").toString()).to.equal("2d93cbc1be167bcb1637a4a23cbff01a7878f0c50ee833954ea5221bb1b8c628");
		pm.expect(C.HmacSHA256("msg", "key").toString(C.enc.Base64)).to.equal("LZPLwb4We8sWN6SiPL/wGnh48MUO6DOVTqUiG7G4xig=");
		pm.expect(btoa("hello")).to.equal("aGVsbG8=");
		pm.expect(atob("aGVsbG8=")).to.equal("hello");

		var enc = C.AES.encrypt("secret message", "my-passphrase").toString();
		var dec = C.AES.decrypt(enc, "my-passphrase").toString(C.enc.Utf8);
		pm.expect(dec).to.equal("secret message");

		var m = require("./math");
		pm.expect(m.double(21)).to.equal(42);
	`, &req, nil, 0, RunOptions{ModuleDir: dir})
	if out.Err != nil {
		t.Fatalf("crypto/require failed: %v", out.Err)
	}

	// Path traversal escape must be blocked.
	escapeOut := RunPreWithOptions(`require("../secret");`, &req, nil, 0, RunOptions{ModuleDir: dir})
	if escapeOut.Err == nil || !strings.Contains(escapeOut.Err.Error(), "escapes") {
		t.Fatalf("expected path escape error, got %v", escapeOut.Err)
	}
}
