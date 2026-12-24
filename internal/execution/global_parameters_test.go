package execution_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/apix/apix/internal/execution"
	"github.com/apix/apix/internal/model"
	requestservice "github.com/apix/apix/internal/service/request"
)

func TestGlobalParametersOnWire(t *testing.T) {
	seen := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen <- strings.Join([]string{r.URL.RawQuery, r.Header.Get("X-Shared"), r.Header.Get("X-Folder"), r.Header.Get("X-Global"), r.Header.Get("Authorization"), string(body)}, "|")
	}))
	defer srv.Close()
	req := model.NewRequest("request")
	req.Method, req.URL = model.MethodPost, srv.URL+"?q=url"
	req.Params = []model.KV{{Key: "local", Value: "request"}, {Key: "suppressed", Disabled: true}}
	req.Headers = []model.KV{{Key: "x-shared", Value: "request"}}
	req.Auth = model.Auth{Type: model.AuthBearer, Token: "request"}
	req.Body = model.Body{Mode: model.BodyJSON, Text: `{"keep":null}`}
	req.PreScript = `pm.variables.set("value", "script");`
	settings := model.Settings{GlobalParameters: &model.GlobalParameters{
		Params:  []model.KV{{Key: "{{queryKey}}", Value: "global"}, {Key: "local", Value: "global"}, {Key: "suppressed", Value: "global"}, {Key: "inherited", Value: "{{value}}"}},
		Headers: []model.KV{{Key: "{{headerKey}}", Value: "global"}, {Key: "X-Folder", Value: "global"}, {Key: "X-Global", Value: "{{value}}"}, {Key: "Authorization", Value: "global"}},
		Body:    model.Body{Mode: model.BodyJSON, Text: `{"keep":"global","added":"{{value}}"}`},
	}}
	col := model.Collection{Headers: []model.KV{{Key: "X-Folder", Value: "collection"}}, Items: []model.Item{{
		ID: "folder", Type: model.ItemFolder, Headers: []model.KV{{Key: "x-folder", Value: "folder"}},
		Items: []model.Item{{ID: req.ID, Type: model.ItemRequest, Request: &req}},
	}}}
	in := execution.Input{Request: req, Collection: col, Settings: settings, Variables: []model.KV{{Key: "queryKey", Value: "q"}, {Key: "headerKey", Value: "X-SHARED"}}}
	plan := newPlan(t, in)
	in.Settings = in.Settings.Clone()
	settings.GlobalParameters.Headers[2].Value = "changed after snapshot"
	result := plan.Run(t.Context(), requestservice.New())
	if result.Failed() {
		t.Fatalf("send failed: %v / %v", result.Err, result.Pre.Err)
	}
	if got := <-seen; got != `q=url&inherited=script&local=request|request|folder|script|Bearer request|{"added":"script","keep":null}` {
		t.Fatalf("received %q", got)
	}
	if result.HistoryRequest.Body.Text != req.Body.Text || len(result.HistoryRequest.Params) != len(req.Params) || len(result.HistoryRequest.Headers) != 2 || len(req.Headers) != 1 {
		t.Fatalf("defaults were written into history or the authored request: %+v", result.HistoryRequest)
	}
	in.Request.DisableGlobalParameters = true
	result = newPlan(t, in).Run(t.Context(), requestservice.New())
	if result.Failed() {
		t.Fatalf("send failed: %v / %v", result.Err, result.Pre.Err)
	}
	if got := <-seen; got != `q=url&local=request|request|folder||Bearer request|{"keep":null}` {
		t.Fatalf("received %q", got)
	}
}

func TestGlobalParametersOmissions(t *testing.T) {
	seen := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- strings.Join([]string{
			r.URL.RawQuery, r.Header.Get("X-Global"),
			strconv.FormatBool(r.Header.Get("User-Agent") != ""),
			strconv.FormatBool(r.Header.Get("Content-Type") != ""),
			r.Header.Get("Accept-Encoding"),
		}, "|")
	}))
	defer srv.Close()
	settings := model.Settings{GlobalParameters: &model.GlobalParameters{
		Params:  []model.KV{{Key: "shared", Value: "global"}},
		Headers: []model.KV{{Key: "X-Global", Value: "present"}},
	}}
	newReq := func() model.Request {
		req := model.NewRequest("omit")
		req.Method, req.URL = model.MethodPost, srv.URL
		req.Body = model.Body{Mode: model.BodyJSON, Text: `{"a":1}`}
		return req
	}
	run := func(req model.Request) string {
		t.Helper()
		result := newPlan(t, execution.Input{Request: req, Settings: settings.Clone()}).Run(t.Context(), requestservice.New())
		if result.Failed() {
			t.Fatalf("send failed: %v / %v", result.Err, result.Pre.Err)
		}
		select {
		case got := <-seen:
			return got
		default:
			t.Fatal("no request reached the server")
			return ""
		}
	}
	// Without omissions the global param/header and the auto headers all appear.
	if got, want := run(newReq()), "shared=global|present|true|true|gzip"; got != want {
		t.Fatalf("unomitted = %q, want %q", got, want)
	}
	// Declining each ghost row keeps it out of the request on the wire.
	req := newReq()
	req.SetOmitParam("shared", true)
	req.SetOmitHeader("X-Global", true)
	req.SetOmitHeader("User-Agent", true)
	req.SetOmitHeader("Content-Type", true)
	req.SetOmitHeader("Accept-Encoding", true)
	if got, want := run(req), "||false|false|"; got != want {
		t.Fatalf("omitted = %q, want %q", got, want)
	}
}

func TestGlobalParametersBodyCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name                string
		method              model.Method
		url                 string
		defaults, own, want model.Body
	}{
		{name: "default JSON", method: model.MethodPost, defaults: model.Body{Mode: model.BodyJSON, Text: `{"a":1}`}, own: model.Body{Mode: model.BodyNone}, want: model.Body{Mode: model.BodyJSON, Text: `{"a":1}`}},
		{name: "GET has no inherited body", method: model.MethodGet, defaults: model.Body{Mode: model.BodyJSON, Text: `{"a":1}`}, own: model.Body{Mode: model.BodyNone}, want: model.Body{Mode: model.BodyNone}},
		{name: "WebSocket has no inherited body", method: model.MethodPost, url: "wss://example.test", defaults: model.Body{Mode: model.BodyJSON, Text: `{"a":1}`}, own: model.Body{Mode: model.BodyNone}, want: model.Body{Mode: model.BodyNone}},
		{name: "different modes", method: model.MethodPatch, defaults: model.Body{Mode: model.BodyJSON, Text: `{"a":1}`}, own: model.Body{Mode: model.BodyRaw, Text: "literal"}, want: model.Body{Mode: model.BodyRaw, Text: "literal"}},
		{name: "JSON array", method: model.MethodPut, defaults: model.Body{Mode: model.BodyJSON, Text: `{"a":1}`}, own: model.Body{Mode: model.BodyJSON, Text: `[1,2]`}, want: model.Body{Mode: model.BodyJSON, Text: `[1,2]`}},
		{name: "raw does not change existing content", method: model.MethodPost, defaults: model.Body{Mode: model.BodyRaw, Text: "global", ContentType: "text/html"}, own: model.Body{Mode: model.BodyRaw, Text: "request"}, want: model.Body{Mode: model.BodyRaw, Text: "request"}},
		{name: "multipart excludes global files", method: model.MethodPost, defaults: model.Body{Mode: model.BodyFormData, Form: []model.FormField{{Key: "a", Value: "global"}, {Key: "b", Value: "other"}, {Key: "file", File: true}}}, own: model.Body{Mode: model.BodyFormData, Form: []model.FormField{{Key: "a", Value: "request"}}}, want: model.Body{Mode: model.BodyFormData, Form: []model.FormField{{Key: "b", Value: "other"}, {Key: "a", Value: "request"}}}},
		{name: "urlencoded field precedence", method: model.MethodPost, defaults: model.Body{Mode: model.BodyURLEncoded, URLEncoded: []model.KV{{Key: "a", Value: "global"}, {Key: "b", Value: "other"}}}, own: model.Body{Mode: model.BodyURLEncoded, URLEncoded: []model.KV{{Key: "a", Value: "request"}}}, want: model.Body{Mode: model.BodyURLEncoded, URLEncoded: []model.KV{{Key: "b", Value: "other"}, {Key: "a", Value: "request"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.url == "" {
				tc.url = "example.test/path"
			}
			res := execution.ExpandRequest(model.Request{Method: tc.method, URL: tc.url, Body: tc.own}, model.Settings{GlobalParameters: &model.GlobalParameters{Body: tc.defaults}}, nil)
			got, _ := json.Marshal(res.Body)
			want, _ := json.Marshal(tc.want)
			if !slices.Equal(got, want) {
				t.Fatalf("body = %s, want %s", got, want)
			}
		})
	}
}

func TestGlobalParametersStopCrossOriginRedirect(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("sent inherited defaults to the redirected origin")
	}))
	defer destination.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Default") != "value" {
			t.Error("missing global header")
		}
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/next", http.StatusTemporaryRedirect)
			return
		}
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	req := model.NewRequest("redirect")
	req.URL = origin.URL
	result := newPlan(t, execution.Input{Request: req, Settings: model.Settings{GlobalParameters: &model.GlobalParameters{
		Headers: []model.KV{{Key: "X-Default", Value: "value"}},
	}}}).Run(t.Context(), requestservice.New())
	if result.Failed() || result.Response.StatusCode != http.StatusTemporaryRedirect || len(result.Response.Redirects) != 2 || !result.Response.Redirects[0].Followed || result.Response.Redirects[1].Followed {
		t.Fatalf("unexpected redirects: %+v", result)
	}
}
