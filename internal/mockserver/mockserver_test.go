package mockserver

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/model"
)

func TestStorePersistence(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultServerConfig("Payments Mock")
	cfg.Port = 0
	saved, err := st.Save(cfg)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reloaded.Get(saved.ID)
	if !ok || got.Name != "Payments Mock" {
		t.Fatalf("reloaded = %+v, ok=%v", got, ok)
	}
	if err := reloaded.Delete(saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := reloaded.Get(saved.ID); ok {
		t.Fatal("deleted server still present")
	}
}

func TestMockServerMatchingExamplesCodeMockAndLogs(t *testing.T) {
	cfg := ServerConfig{
		ID:            "srv-1",
		Name:          "Test Mock",
		Host:          "127.0.0.1",
		Port:          0,
		APIKey:        "secret-key",
		CORSEnabled:   true,
		CollectionIDs: []string{"col-linked"},
		GlobalScript:  `pm.response.setHeader("X-Global", "yes");`,
		Routes: []Route{
			{
				ID:     "r-user",
				Name:   "Get User",
				Method: "GET",
				Path:   "/api/users/:id",
				MatchQuery: []model.KV{
					{Key: "role", Value: "admin"},
				},
				Examples: []ResponseExample{
					{ID: "ex-ok", Name: "Success", StatusCode: 200, Body: `{"ok":true}`, Default: true},
					{ID: "ex-404", Name: "NotFound", StatusCode: 404, Body: `{"error":"missing"}`},
				},
				Script: `
					var id = pm.request.pathVariable("id");
					var q = pm.request.query("role");
					var count = (pm.state.get("hits") || 0) + 1;
					pm.state.set("hits", count);
					if (pm.request.header("x-use-script") === "1") {
						pm.response.setStatusCode(201);
						pm.response.setHeader("X-User-ID", id);
						pm.response.setBody({id: id, role: q, hits: count});
					}
				`,
			},
			{
				ID:        "r-post",
				Name:      "Create Item",
				Method:    "POST",
				Path:      "/api/items",
				MatchBody: `{"kind":"book"}`,
				Examples: []ResponseExample{
					{ID: "ex-created", Name: "Created", StatusCode: 201, Body: `{"created":true}`, Default: true},
				},
			},
		},
	}

	req := model.NewRequest("req-1")
	req.Name = "Linked Ping"
	req.Method = model.MethodGet
	req.URL = "{{baseUrl}}/linked/ping"
	cols := []model.Collection{{
		ID:   "col-linked",
		Name: "Linked",
		Items: []model.Item{{
			ID:      req.ID,
			Name:    req.Name,
			Type:    model.ItemRequest,
			Request: &req,
		}},
	}}

	mgr := NewManager()
	addr, err := mgr.Start(cfg, cols)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.StopAll)
	base := "http://" + addr

	client := &http.Client{Timeout: 5 * time.Second}

	// 1. CORS preflight works without API key.
	preReq, _ := http.NewRequest(http.MethodOptions, base+"/api/users/42", nil)
	preResp, err := client.Do(preReq)
	if err != nil {
		t.Fatal(err)
	}
	preResp.Body.Close()
	if preResp.StatusCode != http.StatusNoContent || preResp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("preflight status=%d cors=%q", preResp.StatusCode, preResp.Header.Get("Access-Control-Allow-Origin"))
	}

	// 2. Missing x-api-key returns 401.
	unauthResp, err := client.Get(base + "/api/users/42?role=admin")
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthResp.StatusCode)
	}

	// 3. Example selection via x-mock-response-code and x-mock-response-name.
	exReq, _ := http.NewRequest(http.MethodGet, base+"/api/users/42?role=admin", nil)
	exReq.Header.Set(HeaderAPIKey, "secret-key")
	exReq.Header.Set(HeaderResponseCod, "404")
	exResp, err := client.Do(exReq)
	if err != nil {
		t.Fatal(err)
	}
	exBody, _ := io.ReadAll(exResp.Body)
	exResp.Body.Close()
	if exResp.StatusCode != 404 || exResp.Header.Get("X-Global") != "yes" || !strings.Contains(string(exBody), "missing") {
		t.Fatalf("example selection failed: status=%d global=%q body=%s", exResp.StatusCode, exResp.Header.Get("X-Global"), exBody)
	}

	// 4. Code Mock with pathVariable, query, pm.state per session, and response delay header.
	for i := 1; i <= 2; i++ {
		sReq, _ := http.NewRequest(http.MethodGet, base+"/api/users/99?role=admin", nil)
		sReq.Header.Set(HeaderAPIKey, "secret-key")
		sReq.Header.Set("x-use-script", "1")
		sReq.Header.Set(HeaderSessionID, "sess-A")
		sReq.Header.Set(HeaderResponseDel, "5")
		sResp, err := client.Do(sReq)
		if err != nil {
			t.Fatal(err)
		}
		sBody, _ := io.ReadAll(sResp.Body)
		sResp.Body.Close()
		if sResp.StatusCode != 201 || sResp.Header.Get("X-User-ID") != "99" {
			t.Fatalf("script response failed: status=%d hdr=%q body=%s", sResp.StatusCode, sResp.Header.Get("X-User-ID"), sBody)
		}
		if i == 2 && !strings.Contains(string(sBody), `"hits":2`) {
			t.Fatalf("expected session state hits=2, got %s", sBody)
		}
	}

	// 5. JSON subset body matching.
	postReq, _ := http.NewRequest(http.MethodPost, base+"/api/items", strings.NewReader(`{"kind":"book","title":"Go"}`))
	postReq.Header.Set(HeaderAPIKey, "secret-key")
	postResp, err := client.Do(postReq)
	if err != nil {
		t.Fatal(err)
	}
	postResp.Body.Close()
	if postResp.StatusCode != 201 {
		t.Fatalf("expected 201 for JSON subset match, got %d", postResp.StatusCode)
	}

	// 6. Linked collection route works.
	linkReq, _ := http.NewRequest(http.MethodGet, base+"/linked/ping", nil)
	linkReq.Header.Set(HeaderAPIKey, "secret-key")
	linkResp, err := client.Do(linkReq)
	if err != nil {
		t.Fatal(err)
	}
	linkBody, _ := io.ReadAll(linkResp.Body)
	linkResp.Body.Close()
	if linkResp.StatusCode != 200 || !strings.Contains(string(linkBody), "Linked Ping") {
		t.Fatalf("linked collection route failed: status=%d body=%s", linkResp.StatusCode, linkBody)
	}

	// 7. Call logs recorded.
	logs := mgr.Logs(cfg.ID)
	if len(logs) < 6 {
		t.Fatalf("expected >= 6 call logs, got %d", len(logs))
	}
	mgr.ClearLogs(cfg.ID)
	if len(mgr.Logs(cfg.ID)) != 0 {
		t.Fatal("ClearLogs did not clear logs")
	}
}

func TestCodeMockTimeout(t *testing.T) {
	resp := mockScriptResponse{StatusCode: 200, Headers: make(http.Header)}
	err := runCodeMock(`while (true) {}`, mockScriptInput{Method: "GET", Path: "/"}, &resp, newSessionStore(), 50*time.Millisecond)
	if err != ErrScriptTimeout {
		t.Fatalf("expected ErrScriptTimeout, got %v", err)
	}
}
