// Package mcp implements apix's built-in JSON-RPC 2.0 STDIO MCP Server for AI
// clients (Codex, Claude Desktop, Cursor, etc.) with zero third-party dependencies.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/apix/apix/internal/execution"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/runner"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/service/store"
	"github.com/apix/apix/internal/workspace"
)

const (
	protocolVersion     = "2024-11-05"
	serverName          = "apix-mcp"
	serverVersion       = "1.0.0"
	defaultMaxBodyBytes = 32 * 1024
	hardMaxBodyBytes    = 128 * 1024
	maxScanTokenBytes   = 4 * 1024 * 1024
)

// Server serves MCP requests over STDIO (newline-delimited JSON-RPC 2.0).
// All protocol responses are written strictly to out; diagnostics go to errOut.
type Server struct {
	baseDir          string
	defaultWorkspace string
	sender           service.RequestService
	errOut           io.Writer
}

// Options configures an MCP Server instance.
type Options struct {
	BaseDir          string
	DefaultWorkspace string
	Sender           service.RequestService
	ErrOut           io.Writer
}

// NewServer constructs an MCP Server backed by baseDir.
func NewServer(opts Options) *Server {
	sender := opts.Sender
	if sender == nil {
		sender = request.New()
	}
	errOut := opts.ErrOut
	if errOut == nil {
		errOut = io.Discard
	}
	return &Server{
		baseDir:          opts.BaseDir,
		defaultWorkspace: opts.DefaultWorkspace,
		sender:           sender,
		errOut:           errOut,
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type toolCallResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// Serve reads JSON-RPC 2.0 lines from in and writes responses to out until EOF or ctx cancel.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), maxScanTokenBytes)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "parse error"},
			})
			continue
		}
		resp, shouldRespond := s.handle(ctx, req)
		if !shouldRespond {
			continue
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Server) handle(ctx context.Context, req rpcRequest) (rpcResponse, bool) {
	// Notifications have no id.
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": serverName, "version": serverVersion},
			},
		}, true
	case "notifications/initialized":
		return rpcResponse{}, false
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}, true
	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": toolDefinitions()},
		}, true
	case "tools/call":
		var params toolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid tool call params"},
			}, true
		}
		res := s.callTool(ctx, params.Name, params.Arguments)
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: res}, true
	default:
		if isNotification {
			return rpcResponse{}, false
		}
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "method not found: " + req.Method},
		}, true
	}
}

func toolDefinitions() []toolDefinition {
	return []toolDefinition{
		{
			Name:        "list_workspaces",
			Description: "List configured apix workspaces (ID, name, type, active flag).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "list_collections",
			Description: "List saved API collections in a workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{"type": "string", "description": "Optional workspace ID"},
				},
			},
		},
		{
			Name:        "list_environments",
			Description: "List environments (IDs, names, and variable keys only; never exposes secret values).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{"type": "string", "description": "Optional workspace ID"},
				},
			},
		},
		{
			Name:        "list_requests",
			Description: "List saved requests across all collections or a specific collection.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId":  map[string]any{"type": "string"},
					"collectionId": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "run_request",
			Description: "Execute a saved HTTP request with optional environment and ephemeral in-memory overrides.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"collectionId", "requestId"},
				"properties": map[string]any{
					"workspaceId":          map[string]any{"type": "string"},
					"collectionId":         map[string]any{"type": "string"},
					"requestId":            map[string]any{"type": "string"},
					"environmentId":        map[string]any{"type": "string"},
					"environmentOverrides": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
					"maxBodyBytes":         map[string]any{"type": "integer"},
				},
			},
		},
		{
			Name:        "run_collection",
			Description: "Execute a saved collection (or folder) with optional environment and ephemeral in-memory overrides.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"collectionId"},
				"properties": map[string]any{
					"workspaceId":          map[string]any{"type": "string"},
					"collectionId":         map[string]any{"type": "string"},
					"folderId":             map[string]any{"type": "string"},
					"environmentId":        map[string]any{"type": "string"},
					"environmentOverrides": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
					"stopOnFailure":        map[string]any{"type": "boolean"},
					"maxBodyBytes":         map[string]any{"type": "integer"},
				},
			},
		},
	}
}

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) toolCallResult {
	var payload any
	var err error
	switch name {
	case "list_workspaces":
		payload, err = s.toolListWorkspaces()
	case "list_collections":
		payload, err = s.toolListCollections(rawArgs)
	case "list_environments":
		payload, err = s.toolListEnvironments(rawArgs)
	case "list_requests":
		payload, err = s.toolListRequests(rawArgs)
	case "run_request":
		payload, err = s.toolRunRequest(ctx, rawArgs)
	case "run_collection":
		payload, err = s.toolRunCollection(ctx, rawArgs)
	default:
		err = fmt.Errorf("unknown tool: %s", name)
	}
	if err != nil {
		fmt.Fprintf(s.errOut, "apix-mcp: tool %s failed: %v\n", name, err)
		return toolCallResult{
			Content: []toolContent{{Type: "text", Text: err.Error()}},
			IsError: true,
		}
	}
	data, _ := json.MarshalIndent(payload, "", "  ")
	return toolCallResult{
		Content: []toolContent{{Type: "text", Text: string(data)}},
	}
}

func (s *Server) openWorkspaceStore(workspaceID string) (*store.Store, error) {
	reg, err := workspace.OpenRegistry(s.baseDir)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(workspaceID) == "" {
		workspaceID = s.defaultWorkspace
	}
	dir, err := reg.ResolveDir(workspaceID)
	if err != nil {
		return nil, err
	}
	return store.Open(dir)
}

func (s *Server) toolListWorkspaces() (any, error) {
	reg, err := workspace.OpenRegistry(s.baseDir)
	if err != nil {
		return nil, err
	}
	activeID := reg.Active().ID
	type wsItem struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Type    string `json:"type"`
		Active  bool   `json:"active"`
		Default bool   `json:"default,omitempty"`
	}
	list := reg.List()
	items := make([]wsItem, 0, len(list))
	for _, w := range list {
		items = append(items, wsItem{
			ID:      w.ID,
			Name:    w.Name,
			Type:    string(w.Type),
			Active:  w.ID == activeID,
			Default: w.Default,
		})
	}
	return map[string]any{"workspaces": items}, nil
}

func (s *Server) toolListCollections(rawArgs json.RawMessage) (any, error) {
	var args struct {
		WorkspaceID string `json:"workspaceId"`
	}
	_ = unmarshalOptional(rawArgs, &args)
	st, err := s.openWorkspaceStore(args.WorkspaceID)
	if err != nil {
		return nil, err
	}
	type colItem struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		RequestCount int    `json:"requestCount"`
	}
	cols := st.Collections().List()
	out := make([]colItem, 0, len(cols))
	for _, c := range cols {
		out = append(out, colItem{
			ID:           c.ID,
			Name:         c.Name,
			RequestCount: countRequests(c.Items),
		})
	}
	return map[string]any{"collections": out}, nil
}

func (s *Server) toolListEnvironments(rawArgs json.RawMessage) (any, error) {
	var args struct {
		WorkspaceID string `json:"workspaceId"`
	}
	_ = unmarshalOptional(rawArgs, &args)
	st, err := s.openWorkspaceStore(args.WorkspaceID)
	if err != nil {
		return nil, err
	}
	type envItem struct {
		ID            string   `json:"id"`
		Name          string   `json:"name"`
		VariableCount int      `json:"variableCount"`
		VariableKeys  []string `json:"variableKeys"`
	}
	envs := st.Environments().List()
	out := make([]envItem, 0, len(envs))
	for _, e := range envs {
		keys := make([]string, 0, len(e.Variables))
		for _, kv := range e.Variables {
			if !kv.Disabled && kv.Key != "" {
				keys = append(keys, kv.Key)
			}
		}
		out = append(out, envItem{
			ID:            e.ID,
			Name:          e.Name,
			VariableCount: len(keys),
			VariableKeys:  keys,
		})
	}
	return map[string]any{"environments": out}, nil
}

func (s *Server) toolListRequests(rawArgs json.RawMessage) (any, error) {
	var args struct {
		WorkspaceID  string `json:"workspaceId"`
		CollectionID string `json:"collectionId"`
	}
	_ = unmarshalOptional(rawArgs, &args)
	st, err := s.openWorkspaceStore(args.WorkspaceID)
	if err != nil {
		return nil, err
	}
	type reqItem struct {
		CollectionID   string `json:"collectionId"`
		CollectionName string `json:"collectionName"`
		RequestID      string `json:"requestId"`
		Name           string `json:"name"`
		Method         string `json:"method"`
		URL            string `json:"url"`
	}
	var out []reqItem
	for _, col := range st.Collections().List() {
		if args.CollectionID != "" && col.ID != args.CollectionID {
			continue
		}
		walkRequests(col.Items, func(r model.Request) {
			out = append(out, reqItem{
				CollectionID:   col.ID,
				CollectionName: col.Name,
				RequestID:      r.ID,
				Name:           r.Name,
				Method:         string(r.Method),
				URL:            r.URL,
			})
		})
	}
	return map[string]any{"requests": out}, nil
}

func (s *Server) toolRunRequest(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		WorkspaceID          string            `json:"workspaceId"`
		CollectionID         string            `json:"collectionId"`
		RequestID            string            `json:"requestId"`
		EnvironmentID        string            `json:"environmentId"`
		EnvironmentOverrides map[string]string `json:"environmentOverrides"`
		MaxBodyBytes         int               `json:"maxBodyBytes"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, errors.New("invalid arguments for run_request")
	}
	if args.CollectionID == "" || args.RequestID == "" {
		return nil, errors.New("collectionId and requestId are required")
	}
	st, err := s.openWorkspaceStore(args.WorkspaceID)
	if err != nil {
		return nil, err
	}
	col, ok := st.Collections().Get(args.CollectionID)
	if !ok {
		return nil, fmt.Errorf("collection %q not found", args.CollectionID)
	}
	item := model.FindItem(col.Items, args.RequestID)
	if item == nil || item.Type != model.ItemRequest || item.Request == nil {
		return nil, fmt.Errorf("request %q not found in collection %q", args.RequestID, args.CollectionID)
	}
	vars, err := resolveEnvVariables(st, col, args.EnvironmentID, args.EnvironmentOverrides)
	if err != nil {
		return nil, err
	}
	plan, err := execution.New(execution.Input{
		Request:    *item.Request,
		Collection: col,
		Variables:  vars,
		Settings:   st.Settings().Get(),
	})
	if err != nil {
		return nil, err
	}
	res := plan.Run(ctx, s.sender)
	limit := clampBodyLimit(args.MaxBodyBytes)
	out := map[string]any{
		"collectionId": args.CollectionID,
		"requestId":    args.RequestID,
		"name":         item.Request.Name,
		"stage":        res.Stage,
		"failed":       res.Failed(),
	}
	if res.Err != nil {
		out["error"] = redactString(res.Err.Error())
	}
	if res.Pre.Err != nil {
		out["preScriptError"] = redactString(res.Pre.Err.Error())
	}
	if res.Tests.Err != nil {
		out["testScriptError"] = redactString(res.Tests.Err.Error())
	}
	if len(res.Tests.Assertions) > 0 {
		out["assertions"] = res.Tests.Assertions
	}
	if res.Response != nil {
		body, truncated := boundedRedactedBody(res.Response.Body, limit)
		out["response"] = map[string]any{
			"statusCode": res.Response.StatusCode,
			"status":     res.Response.Status,
			"durationMs": res.Response.Duration.Milliseconds(),
			"size":       res.Response.Size,
			"headers":    redactHeaders(res.Response.Headers),
			"body":       body,
			"truncated":  truncated || res.Response.Truncated,
		}
	}
	return out, nil
}

func (s *Server) toolRunCollection(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		WorkspaceID          string            `json:"workspaceId"`
		CollectionID         string            `json:"collectionId"`
		FolderID             string            `json:"folderId"`
		EnvironmentID        string            `json:"environmentId"`
		EnvironmentOverrides map[string]string `json:"environmentOverrides"`
		StopOnFailure        bool              `json:"stopOnFailure"`
		MaxBodyBytes         int               `json:"maxBodyBytes"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, errors.New("invalid arguments for run_collection")
	}
	if args.CollectionID == "" {
		return nil, errors.New("collectionId is required")
	}
	st, err := s.openWorkspaceStore(args.WorkspaceID)
	if err != nil {
		return nil, err
	}
	col, ok := st.Collections().Get(args.CollectionID)
	if !ok {
		return nil, fmt.Errorf("collection %q not found", args.CollectionID)
	}
	envVars, err := resolveEnvOnly(st, args.EnvironmentID, args.EnvironmentOverrides)
	if err != nil {
		return nil, err
	}
	snap := runner.NewSnapshot(col, st.Settings().Get(), envVars)
	if args.FolderID != "" {
		snap, err = snap.WithFolder(args.FolderID)
		if err != nil {
			return nil, err
		}
	}
	rep := snap.RunReport(ctx, s.sender, runner.Options{StopOnFailure: args.StopOnFailure})
	type stepOut struct {
		Ordinal    int    `json:"ordinal"`
		Outcome    string `json:"outcome"`
		Code       string `json:"code"`
		StatusCode int    `json:"statusCode,omitempty"`
		DurationMs int64  `json:"durationMs"`
		PassedAsrt int    `json:"passedAssertions,omitempty"`
		FailedAsrt int    `json:"failedAssertions,omitempty"`
	}
	steps := make([]stepOut, 0, len(rep.Requests))
	for _, r := range rep.Requests {
		steps = append(steps, stepOut{
			Ordinal:    r.Ordinal,
			Outcome:    string(r.Outcome),
			Code:       string(r.Code),
			StatusCode: r.StatusCode,
			DurationMs: r.DurationNS / 1e6,
			PassedAsrt: r.Assertions.Passed,
			FailedAsrt: r.Assertions.Failed,
		})
	}
	return map[string]any{
		"collectionId": args.CollectionID,
		"outcome":      rep.Outcome,
		"durationMs":   rep.DurationNS / 1e6,
		"passed":       rep.Counts.Passed,
		"failed":       rep.Counts.Failed,
		"skipped":      rep.Counts.Skipped,
		"assertions":   rep.Assertions,
		"requests":     steps,
	}, nil
}

func resolveEnvVariables(st *store.Store, col model.Collection, envID string, overrides map[string]string) ([]model.KV, error) {
	envVars, err := resolveEnvOnly(st, envID, overrides)
	if err != nil {
		return nil, err
	}
	return append(slices.Clone(col.Variables), envVars...), nil
}

func resolveEnvOnly(st *store.Store, envID string, overrides map[string]string) ([]model.KV, error) {
	var vars []model.KV
	if strings.TrimSpace(envID) != "" {
		env, ok := st.Environments().Get(envID)
		if !ok {
			return nil, fmt.Errorf("environment %q not found", envID)
		}
		vars = append(vars, env.Variables...)
	}
	if len(overrides) > 0 {
		keys := make([]string, 0, len(overrides))
		for k := range overrides {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			vars = append(vars, model.KV{Key: k, Value: overrides[k]})
		}
	}
	return vars, nil
}

func unmarshalOptional(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func countRequests(items []model.Item) int {
	total := 0
	for _, item := range items {
		if item.Type == model.ItemRequest && item.Request != nil {
			total++
		}
		total += countRequests(item.Items)
	}
	return total
}

func walkRequests(items []model.Item, fn func(model.Request)) {
	for _, item := range items {
		if item.Type == model.ItemRequest && item.Request != nil {
			fn(*item.Request)
		}
		walkRequests(item.Items, fn)
	}
}

func clampBodyLimit(n int) int {
	if n <= 0 {
		return defaultMaxBodyBytes
	}
	if n > hardMaxBodyBytes {
		return hardMaxBodyBytes
	}
	return n
}

// ClientConfigJSON returns a ready-to-paste MCP client configuration snippet
// (compatible with Claude Desktop, Cursor, and Codex).
func ClientConfigJSON(binaryPath, dataDir string) string {
	if strings.TrimSpace(binaryPath) == "" {
		binaryPath = "apix-mcp"
	}
	args := []string{}
	if strings.TrimSpace(dataDir) != "" {
		args = append(args, "--data-dir", dataDir)
	}
	cfg := map[string]any{
		"mcpServers": map[string]any{
			"apix": map[string]any{
				"command": binaryPath,
				"args":    args,
			},
		},
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return string(b)
}
