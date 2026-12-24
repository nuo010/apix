package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/store"
)

func TestMCPStdioServerToolsAndRedaction(t *testing.T) {
	srvHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Authorization", "Bearer super-secret-header-token")
		w.Header().Set("Set-Cookie", "sid=topsecret")
		_, _ = w.Write([]byte(`{"greeting":"hello ` + r.URL.Query().Get("who") + `","access_token":"secret_value_12345","pad":"` + strings.Repeat("x", 400) + `"}`))
	}))
	defer srvHTTP.Close()

	baseDir := t.TempDir()
	disk, err := store.Open(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	req := model.NewRequest("req-greet")
	req.Name = "Greet"
	req.Method = model.MethodGet
	req.URL = "{{baseUrl}}/greet?who={{who}}"
	col := model.Collection{
		Version: model.SchemaVersion,
		ID:      "col-1",
		Name:    "Demo API",
		Items:   []model.Item{{ID: req.ID, Name: req.Name, Type: model.ItemRequest, Request: &req}},
	}
	if err := disk.Collections().Save(col); err != nil {
		t.Fatal(err)
	}
	env := model.Environment{
		Version: model.SchemaVersion,
		ID:      "env-1",
		Name:    "Prod",
		Variables: []model.KV{
			{Key: "baseUrl", Value: srvHTTP.URL},
			{Key: "who", Value: "saved-user"},
			{Key: "apiSecret", Value: "DO_NOT_LEAK_ME"},
		},
	}
	if err := disk.Environments().Save(env); err != nil {
		t.Fatal(err)
	}

	calls := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_workspaces","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_environments","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_collections","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"list_requests","arguments":{"collectionId":"col-1"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"run_request","arguments":{"collectionId":"col-1","requestId":"req-greet","environmentId":"env-1","environmentOverrides":{"who":"ephemeral"},"maxBodyBytes":120}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"run_collection","arguments":{"collectionId":"col-1","environmentId":"env-1"}}}`,
	}

	var stdout, stderr bytes.Buffer
	mcpSrv := NewServer(Options{BaseDir: baseDir, ErrOut: &stderr})
	if err := mcpSrv.Serve(context.Background(), strings.NewReader(strings.Join(calls, "\n")+"\n"), &stdout); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	// 8 responses (notification produces no response).
	if len(lines) != 8 {
		t.Fatalf("expected 8 JSON-RPC responses, got %d:\n%s", len(lines), stdout.String())
	}

	// Verify list_environments never leaks variable values.
	if strings.Contains(lines[3], "DO_NOT_LEAK_ME") {
		t.Fatalf("list_environments leaked secret value: %s", lines[3])
	}
	if !strings.Contains(lines[3], "apiSecret") {
		t.Fatalf("list_environments missing variable key: %s", lines[3])
	}

	// Verify run_request applied ephemeral override, bounded body, and redacted secrets.
	var runResp struct {
		Result toolCallResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[6]), &runResp); err != nil {
		t.Fatal(err)
	}
	if runResp.Result.IsError {
		t.Fatalf("run_request returned error: %+v", runResp.Result)
	}
	text := runResp.Result.Content[0].Text
	if !strings.Contains(text, "hello ephemeral") {
		t.Fatalf("ephemeral override not applied: %s", text)
	}
	if strings.Contains(text, "super-secret-header-token") || strings.Contains(text, "topsecret") || strings.Contains(text, "secret_value_12345") {
		t.Fatalf("sensitive data not redacted: %s", text)
	}
	if !strings.Contains(text, `"truncated": true`) {
		t.Fatalf("expected body truncation: %s", text)
	}

	// Verify ephemeral override was NOT persisted to disk.
	reloaded, err := store.Open(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	gotEnv, _ := reloaded.Environments().Get("env-1")
	for _, kv := range gotEnv.Variables {
		if kv.Key == "who" && kv.Value != "saved-user" {
			t.Fatalf("ephemeral override persisted to disk: %q", kv.Value)
		}
	}

	// Verify run_collection succeeded.
	var colResp struct {
		Result toolCallResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[7]), &colResp); err != nil {
		t.Fatal(err)
	}
	if colResp.Result.IsError || !strings.Contains(colResp.Result.Content[0].Text, `"outcome": "passed"`) {
		t.Fatalf("run_collection did not pass: %+v", colResp.Result)
	}
}
