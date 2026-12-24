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

func TestLogRingDropsOldestAndClears(t *testing.T) {
	ring := newLogRing(2)
	ring.add(CallLogEntry{Path: "/a"})
	ring.add(CallLogEntry{Path: "/b"})
	ring.add(CallLogEntry{Path: "/c"})
	got := ring.list()
	if len(got) != 2 || got[0].Path != "/c" || got[1].Path != "/b" {
		t.Fatalf("ring = %+v", got)
	}
	ring.clear()
	if len(ring.list()) != 0 {
		t.Fatal("clear left entries")
	}
}

func TestConflictAndCollectionMerge(t *testing.T) {
	routes := []Route{
		{ID: "a", Method: "GET", Path: "/ping"},
		{ID: "b", Method: "get", Path: "ping"},
		{ID: "c", Method: "POST", Path: "/ping"},
	}
	if ConflictGroupCount(routes) != 1 || !RouteInConflict(routes, 0) || !RouteInConflict(routes, 1) || RouteInConflict(routes, 2) {
		t.Fatalf("conflict groups=%d", ConflictGroupCount(routes))
	}
	routes[1].Disabled = true
	if ConflictGroupCount(routes) != 0 || RouteInConflict(routes, 0) {
		t.Fatal("disabled route still counted as a conflict")
	}

	manual := Route{ID: "m1", Name: "Manual", Method: "GET", Path: "/ping", Examples: []ResponseExample{{Name: "OK", StatusCode: 200, Default: true}}}
	savedCol := Route{
		ID: "col-r1", Source: SourceCollection, Name: "Item", Method: "GET", Path: "/old",
		Examples: []ResponseExample{{Name: "Custom", StatusCode: 201, Body: `{"n":1}`, Default: true}},
		Script:   `pm.state.set("a", 1);`,
	}
	generated := []Route{{
		ID: "col-r1", Source: SourceCollection, Name: "Item", Method: "GET", Path: "/new",
		Examples: []ResponseExample{{Name: "Default", StatusCode: 200, Body: `{"mock":true}`, Default: true}},
	}}
	merged := MergeCollectionRoutes([]Route{manual, savedCol}, generated)
	if len(merged) != 2 || merged[0].Path != "/ping" {
		t.Fatalf("manual route was not kept: %+v", merged)
	}
	if merged[1].Path != "/new" || merged[1].Examples[0].StatusCode != 201 || merged[1].Script == "" {
		t.Fatalf("collection override = %+v", merged[1])
	}
}

func TestStoreKeepsNamePortAndRoute(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultServerConfig("Named")
	cfg.Port = 18791
	cfg.Routes = []Route{{
		ID: "p", Method: "GET", Path: "/ping",
		Examples: []ResponseExample{{StatusCode: 200, Body: `{"ok":true}`, Default: true}},
	}}
	saved, err := st.Save(cfg)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reloaded.Get(saved.ID)
	if !ok || got.Name != "Named" || got.Port != 18791 || len(got.Routes) != 1 || got.Routes[0].Path != "/ping" {
		t.Fatalf("reloaded = %+v ok=%v", got, ok)
	}
}

func TestMockExamplesDelayAPIKeyMissStateAndLogs(t *testing.T) {
	cfg := ServerConfig{
		ID: "usable", Name: "Usable", Host: "127.0.0.1", Port: 0, APIKey: "secret",
		Routes: []Route{
			{
				ID: "ping", Name: "Ping", Method: "GET", Path: "/ping",
				Examples: []ResponseExample{
					{ID: "ok", Name: "OK", StatusCode: 200, Body: `{"ok":true}`, Default: true},
					{ID: "fail", Name: "Fail", StatusCode: 500, Body: `{"ok":false}`},
				},
				Script: `var n = Number(pm.state.get("n") || 0) + 1; pm.state.set("n", n);`,
			},
			{
				ID: "user", Name: "User", Method: "GET", Path: "/users/:id",
				Examples: []ResponseExample{{
					ID: "user", Name: "User", StatusCode: 200, Body: `{"id":"{{id}}"}`, DelayMs: 200, Default: true,
				}},
			},
		},
	}
	mgr := NewManager()
	addr, err := mgr.Start(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.StopAll)
	base := "http://" + addr
	client := &http.Client{Timeout: 5 * time.Second}

	unauth, err := client.Get(base + "/ping")
	if err != nil {
		t.Fatal(err)
	}
	unauthBody, _ := io.ReadAll(unauth.Body)
	unauth.Body.Close()
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing key status=%d body=%s", unauth.StatusCode, unauthBody)
	}

	okResp, err := http.NewRequest(http.MethodGet, base+"/ping", nil)
	if err != nil {
		t.Fatal(err)
	}
	okResp.Header.Set(HeaderAPIKey, "secret")
	first, err := client.Do(okResp)
	if err != nil {
		t.Fatal(err)
	}
	firstBody, _ := io.ReadAll(first.Body)
	first.Body.Close()
	if first.StatusCode != 200 || string(firstBody) != `{"ok":true}` {
		t.Fatalf("default example status=%d body=%s", first.StatusCode, firstBody)
	}

	failReq, _ := http.NewRequest(http.MethodGet, base+"/ping", nil)
	failReq.Header.Set(HeaderAPIKey, "secret")
	failReq.Header.Set(HeaderResponseNam, "Fail")
	failResp, err := client.Do(failReq)
	if err != nil {
		t.Fatal(err)
	}
	failBody, _ := io.ReadAll(failResp.Body)
	failResp.Body.Close()
	if failResp.StatusCode != 500 || string(failBody) != `{"ok":false}` {
		t.Fatalf("named example status=%d body=%s", failResp.StatusCode, failBody)
	}

	again, _ := http.NewRequest(http.MethodGet, base+"/ping", nil)
	again.Header.Set(HeaderAPIKey, "secret")
	second, err := client.Do(again)
	if err != nil {
		t.Fatal(err)
	}
	second.Body.Close()
	if second.StatusCode != 200 {
		t.Fatalf("default after named example status=%d", second.StatusCode)
	}
	state := mgr.State(cfg.ID)
	foundN := false
	for _, entry := range state {
		if entry.Key == "n" && entry.Value == "3" {
			foundN = true
		}
	}
	if !foundN {
		t.Fatalf("state = %+v", state)
	}

	userReq, _ := http.NewRequest(http.MethodGet, base+"/users/42", nil)
	userReq.Header.Set(HeaderAPIKey, "secret")
	started := time.Now()
	userResp, err := client.Do(userReq)
	elapsed := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	userBody, _ := io.ReadAll(userResp.Body)
	userResp.Body.Close()
	if userResp.StatusCode != 200 || string(userBody) != `{"id":"42"}` {
		t.Fatalf("path param status=%d body=%s", userResp.StatusCode, userBody)
	}
	if elapsed < 190*time.Millisecond {
		t.Fatalf("delay elapsed %s, want at least 200ms", elapsed)
	}

	missReq, _ := http.NewRequest(http.MethodGet, base+"/missing", nil)
	missReq.Header.Set(HeaderAPIKey, "secret")
	missResp, err := client.Do(missReq)
	if err != nil {
		t.Fatal(err)
	}
	missBody, _ := io.ReadAll(missResp.Body)
	missResp.Body.Close()
	if missResp.StatusCode != http.StatusNotFound {
		t.Fatalf("miss status=%d body=%s", missResp.StatusCode, missBody)
	}

	logs := mgr.Logs(cfg.ID)
	seen := map[int]bool{}
	for _, entry := range logs {
		seen[entry.StatusCode] = true
		if entry.StatusCode == http.StatusNotFound && entry.Matched {
			t.Fatal("404 was marked matched")
		}
	}
	for _, code := range []int{401, 404, 200, 500} {
		if !seen[code] {
			t.Fatalf("logs missing %d: %+v", code, logs)
		}
	}
	mgr.ClearLogs(cfg.ID)
	if len(mgr.Logs(cfg.ID)) != 0 {
		t.Fatal("logs were not cleared")
	}
}

func TestCodeExamplesRunInOtto(t *testing.T) {
	store := newSessionStore()
	for _, example := range CodeExamples {
		resp := mockScriptResponse{StatusCode: 200, Headers: make(http.Header)}
		err := runCodeMock(example.Source, mockScriptInput{
			Method:     "POST",
			Path:       "/users/7",
			Body:       `{"amount":1500,"name":"ada","email":"a@b.c"}`,
			Headers:    http.Header{"Authorization": []string{"Bearer demo-token"}, "X-Trace-Id": []string{"t-1"}},
			Query:      map[string][]string{"page": {"2"}, "size": {"2"}},
			PathParams: map[string]string{"id": "7"},
			SessionID:  "demo",
		}, &resp, store, time.Second)
		if err != nil {
			t.Fatalf("example %s: %v", example.ID, err)
		}
		switch example.ID {
		case "body":
			if resp.StatusCode != 202 || !strings.Contains(resp.Body, "manual_review") {
				t.Fatalf("body example status=%d body=%s", resp.StatusCode, resp.Body)
			}
		case "auth":
			if resp.StatusCode != 200 || !strings.Contains(resp.Body, "demo") {
				t.Fatalf("auth example status=%d body=%s", resp.StatusCode, resp.Body)
			}
		case "path":
			if !strings.Contains(resp.Body, `"id":"7"`) {
				t.Fatalf("path example body=%s", resp.Body)
			}
		case "state":
			if resp.StatusCode != 202 || !strings.Contains(resp.Body, `"attempts":1`) {
				t.Fatalf("state example status=%d body=%s", resp.StatusCode, resp.Body)
			}
		}
	}
	resp := mockScriptResponse{StatusCode: 200, Headers: make(http.Header)}
	src, ok := ExampleSource("state")
	if !ok {
		t.Fatal("missing state example")
	}
	if err := runCodeMock(src, mockScriptInput{Method: "GET", Path: "/", SessionID: "demo"}, &resp, store, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := runCodeMock(src, mockScriptInput{Method: "GET", Path: "/", SessionID: "demo"}, &resp, store, time.Second); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.Contains(resp.Body, `"attempts":3`) {
		t.Fatalf("third poll status=%d body=%s", resp.StatusCode, resp.Body)
	}
}
