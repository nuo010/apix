package shareexport

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/apix/apix/internal/auth"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/responseexample"
)

func documentFixture() model.Collection {
	request := model.Request{
		ID: "request-one", Name: "Create user", Notes: "Request description with {{host}}",
		Method: model.MethodPost, URL: "https://url-user:url-password@example.invalid/v1/users?limit=10&token=query-secret#private-fragment",
		Auth:      model.Auth{Type: model.AuthInherit},
		Params:    []model.KV{{Key: "limit", Value: "10", Description: "Page size"}, {Key: "unused", Value: "disabled-value", Disabled: true}},
		Headers:   []model.KV{{Key: "X-Tier", Value: "disabled-tier", Disabled: true}, {Key: "x-repeat", Value: "request-repeat", Description: "Request header description"}},
		Body:      model.Body{Mode: model.BodyJSON, Text: `{"name":"Ada","password":"json-password","nested":[{"api_key":"json-api-secret","ref":"{{userID}}"}]}`},
		PreScript: "SCRIPT_SENTINEL", TestScript: "TEST_SCRIPT_SENTINEL",
	}
	second := model.Request{ID: "request-two", Name: "Create user", Notes: "Second description", Method: model.MethodGet, URL: "{{host}}/v1/profile", Auth: model.Auth{Type: model.AuthInherit}}
	sibling := model.Request{ID: "request-other", Name: "Sibling request", Method: model.MethodGet, URL: "https://example.invalid/sibling"}
	return model.Collection{
		ID: "collection", Name: "Service reference", Notes: "Collection description",
		Auth:             model.Auth{Type: model.AuthBearer, Token: "collection-auth-secret"},
		Headers:          []model.KV{{Key: "X-Tier", Value: "root-tier"}, {Key: "X-Stay", Value: "root-stay", Description: "Inherited header"}},
		Variables:        []model.KV{{Key: "host", Value: "VARIABLE_REAL_HOST"}, {Key: "userID", Value: "VARIABLE_REAL_ID"}},
		EnvironmentScope: &model.CollectionEnvironmentScope{Local: []model.Environment{{Name: "Private env", Variables: []model.KV{{Key: "env", Value: "ENV_REAL_VALUE"}}}}},
		Items: []model.Item{
			{ID: "outer", Type: model.ItemFolder, Name: "Accounts", Notes: "Outer folder description", Auth: model.Auth{Type: model.AuthAPIKey, Key: "X-Ticket", Value: "custom-auth-secret"}, Headers: []model.KV{{Key: "X-Tier", Value: "folder-tier"}, {Key: "X-Repeat", Value: "folder-repeat"}, {Key: "X-Stay", Value: "disabled-stay", Disabled: true}}, Items: []model.Item{
				{ID: "item-one", Type: model.ItemRequest, Name: "Create user", Notes: "Item description", Request: &request},
				{ID: "inner", Type: model.ItemFolder, Name: "Profiles", Notes: "Inner folder description", Items: []model.Item{{ID: "item-two", Type: model.ItemRequest, Name: "Create user", Request: &second}}},
			}},
			{ID: "sibling", Type: model.ItemRequest, Name: "Sibling request", Request: &sibling},
		},
	}
}

func documentOne(req model.Request) model.Collection {
	return model.Collection{ID: "col", Name: "Docs", Items: []model.Item{{Type: model.ItemRequest, ID: "item", Name: "Request", Request: &req}}}
}

func documentMustBuild(t *testing.T, col model.Collection, options DocumentOptions) DocumentPreview {
	t.Helper()
	preview, err := BuildDocument(col, options)
	if err != nil {
		t.Fatal(err)
	}
	return preview
}

func documentPreviewText(t *testing.T, preview DocumentPreview, format DocumentFormat) string {
	t.Helper()
	if format != DocumentWord {
		return html.UnescapeString(string(preview.Data))
	}
	reader, err := zip.NewReader(bytes.NewReader(preview.Data), int64(len(preview.Data)))
	if err != nil {
		t.Fatal(err)
	}
	file, err := reader.Open("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	return html.UnescapeString(string(data))
}

func TestDocumentFormatsContentLocalizationAndImmutability(t *testing.T) {
	col := documentFixture()
	before, _ := json.Marshal(col)
	for _, format := range []DocumentFormat{DocumentHTML, DocumentMarkdown, DocumentWord} {
		for _, lang := range []i18n.Lang{i18n.En, i18n.Zh} {
			t.Run(fmt.Sprintf("%d/%s", format, lang), func(t *testing.T) {
				var calls []string
				options := DocumentOptions{Format: format, Language: lang, LoadExample: func(id string) (responseexample.Sample, bool, error) {
					calls = append(calls, id)
					return responseexample.Sample{Status: 201, ContentType: "application/json", Body: `{"ok":true,"session":"example-session","nested":{"password":"example-password"}}`}, id == "request-one", nil
				}}
				preview := documentMustBuild(t, col, options)
				if preview.Requests != 3 || preview.Examples != 1 {
					t.Fatalf("counts: %+v", preview)
				}
				if !reflect.DeepEqual(calls, []string{"request-one", "request-two", "request-other"}) {
					t.Fatalf("loader calls: %v", calls)
				}
				text := documentPreviewText(t, preview, format)
				l := i18n.DocumentExportFor(lang)
				responseLabel := l.Response
				if format == DocumentWord {
					responseLabel = l.ResponseExample
				}
				for _, want := range []string{l.Title, l.Privacy, l.ExampleHelp, l.Contents, l.NoExample, responseLabel, l.BodyMode, l.Enabled, l.Disabled, "Collection description", "Outer folder description", "Inner folder description", "Request description", "Item description", "Page size", "Inherited header", "folder-tier", "root-stay", "request-repeat", "{{host}}", "{{userID}}", "/v1/users", "201", "Ada", "  \"name\": \"Ada\"", "X-Ticket"} {
					if !strings.Contains(text, want) {
						t.Errorf("missing %q", want)
					}
				}
				for _, secret := range []string{"url-user", "url-password", "private-fragment", "query-secret", "json-password", "json-api-secret", "collection-auth-secret", "custom-auth-secret", "example-session", "example-password", "VARIABLE_REAL_HOST", "VARIABLE_REAL_ID", "ENV_REAL_VALUE", "SCRIPT_SENTINEL", "TEST_SCRIPT_SENTINEL"} {
					if strings.Contains(text, secret) {
						t.Errorf("leaked/overridden %q", secret)
					}
				}
				second := documentMustBuild(t, col, options)
				if !bytes.Equal(preview.Data, second.Data) {
					t.Fatal("nondeterministic output")
				}
				for i := 1; i <= 5 && format != DocumentWord; i++ {
					id := fmt.Sprintf(`id="section-%d"`, i)
					if strings.Count(string(preview.Data), id) != 1 {
						t.Errorf("missing/duplicate anchor %s", id)
					}
				}
			})
		}
	}
	after, _ := json.Marshal(col)
	if !bytes.Equal(before, after) {
		t.Fatal("modified original model")
	}
	if DocumentHTML.Extension() != "html" || DocumentHTML.Filename() != "api-docs.html" || DocumentMarkdown.Extension() != "md" || DocumentMarkdown.Filename() != "api-docs.md" || DocumentWord.Extension() != "docx" || DocumentWord.Filename() != "api-docs.docx" {
		t.Fatal("format contract")
	}
}

func TestDocumentFolderScopeKeepsOuterInheritance(t *testing.T) {
	col := documentFixture()
	for _, format := range []DocumentFormat{DocumentHTML, DocumentMarkdown, DocumentWord} {
		var calls []string
		p := documentMustBuild(t, col, DocumentOptions{Format: format, FolderID: "inner", Language: i18n.En, LoadExample: func(id string) (responseexample.Sample, bool, error) {
			calls = append(calls, id)
			return responseexample.Sample{}, false, nil
		}})
		text := documentPreviewText(t, p, format)
		if p.Requests != 1 || !reflect.DeepEqual(calls, []string{"request-two"}) {
			t.Fatalf("scope: %d, %v", p.Requests, calls)
		}
		for _, want := range []string{"Profiles", "Inner folder description", "Inherited from Accounts", "apikey", "X-Ticket", "folder-tier", "root-stay", "folder-repeat"} {
			if !strings.Contains(text, want) {
				t.Errorf("missing outer inheritance %q", want)
			}
		}
		for _, absent := range []string{"Sibling request", "/sibling", "/v1/users", "Outer folder description", "custom-auth-secret"} {
			if strings.Contains(text, absent) {
				t.Errorf("outside scope/leaked %q", absent)
			}
		}
	}
}

func TestDocumentAuthenticationNoneAndLegacySemantics(t *testing.T) {
	for _, folderType := range []model.AuthType{"", model.AuthInherit, model.AuthNone, model.AuthBasic} {
		for _, own := range []model.AuthType{"", model.AuthNone, model.AuthInherit, model.AuthBearer} {
			col := documentFixture()
			folder := &col.Items[0]
			folder.Auth = model.Auth{Type: folderType, Username: "basic-user", Password: "basic-pass"}
			req := folder.Items[0].Request
			req.Auth = model.Auth{Type: own, Token: "own-token"}
			resolved, source, err := auth.Resolve(col, folder.Items[0].ID, req.Auth)
			if err != nil {
				t.Fatal(err)
			}
			p := documentMustBuild(t, col, DocumentOptions{FolderID: "outer", Language: i18n.En})
			// Inspect the first request's section, not another request's auth.
			s := html.UnescapeString(string(p.Data))
			start := strings.Index(s, `<section id="section-1">`)
			end := strings.Index(s[start:], "</section>")
			s = s[start : start+end]
			want := string(resolved.Type)
			if resolved.Type == model.AuthNone {
				want = i18n.DocumentExportFor(i18n.En).NoAuth
			}
			if !strings.Contains(s, want) {
				t.Fatalf("folder=%s request=%s expected %s", folderType, own, want)
			}
			if own == model.AuthInherit && !strings.Contains(s, "Inherited from "+source.Name) {
				t.Errorf("lost provenance: %s", source.Name)
			}
			if own != model.AuthInherit && strings.Contains(s, "Inherited from") {
				t.Error("explicit request inherited auth")
			}
		}
	}
}

func documentTestEntry(t *testing.T, req model.Request) documentEntry {
	t.Helper()
	r := newDocumentRedactor(documentOne(req), i18n.DocumentExportFor(i18n.En).FileOmitted)
	e := documentEntry{}
	if err := documentFillRequest(&e, req, req.Headers, req.Auth, r, i18n.DocumentExportFor(i18n.En)); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestDocumentHeaderMergeAndDisabledRows(t *testing.T) {
	parent := []model.KV{{Key: "X-Test", Value: "outer"}, {Key: "X-Keep", Value: "kept"}}
	own := []model.KV{{Key: "x-test", Value: "first"}, {Key: "X-TEST", Value: "second"}, {Key: "x-keep", Value: "unused", Disabled: true}}
	merged := documentMergeHeaders(parent, own)
	want := append([]model.KV{{Key: "X-Keep", Value: "kept"}}, own...)
	if !reflect.DeepEqual(merged, want) || parent[0].Value != "outer" {
		t.Fatalf("merge: %#v", merged)
	}
	req := model.Request{Method: model.MethodGet, URL: "https://example.invalid/path?skip=disabled&active=yes", Params: []model.KV{{Key: "skip", Value: "disabled", Description: "Disabled query", Disabled: true}}, Headers: merged}
	e := documentTestEntry(t, req)
	if strings.Contains(e.Curl, "unused") || strings.Contains(e.Curl, "disabled") || strings.Contains(e.URL, "skip") {
		t.Fatal("disabled row joined curl")
	}
	for _, want := range []string{"active=yes", "X-Keep: kept", "x-test: first", "X-TEST: second"} {
		if !strings.Contains(e.Curl, want) {
			t.Errorf("missing %q", want)
		}
	}
	if len(e.Query) != 2 || !e.Query[0].Disabled || e.Query[0].Description != "Disabled query" {
		t.Fatal("disabled row lost from docs")
	}
	// Explicit empty Authorization wins, just like auth.ApplyHeaders.
	req.Auth = model.Auth{Type: model.AuthBearer, Token: "BEARER_PRIVATE"}
	req.Headers = []model.KV{{Key: "authorization"}}
	e = documentTestEntry(t, req)
	if strings.Contains(e.Curl, "Bearer") || strings.Count(e.Curl, "--header") != 1 {
		t.Fatal("auth overrode explicit header")
	}
}

func TestDocumentSensitiveFieldsCustomKeysAndJSONQuery(t *testing.T) {
	for _, placement := range []model.APIKeyIn{model.APIKeyInHeader, model.APIKeyInQuery} {
		req := model.Request{ID: "req", Method: model.MethodPost,
			URL:     "https://example.invalid/endpoint?X-Ticket=QUERY_CUSTOM&filter=" + url.QueryEscape(`{"nested":{"password":"QUERY_PASSWORD","X-Ticket":"JSON_CUSTOM"},"safe":"visible","data":"{\"token\":\"INNER_JSON_TOKEN\"}"}`),
			Auth:    model.Auth{Type: model.AuthAPIKey, Key: "X-Ticket", Value: "AUTH_PRIVATE", In: placement},
			Notes:   "AUTH_PRIVATE repeats in notes; explicit-token; cookie-secret",
			Headers: []model.KV{{Key: "X-Ticket", Value: "HEADER_CUSTOM"}, {Key: "Authorization", Value: "Bearer explicit-token"}, {Key: "Cookie", Value: "sid=cookie-secret"}},
			Params:  []model.KV{{Key: "session_id", Value: "SESSION_PRIVATE"}, {Key: "clientSecret", Value: "CLIENT_PRIVATE"}},
			Body:    model.Body{Mode: model.BodyJSON, Text: `{"nested":[{"X-Ticket":"BODY_CUSTOM","password":"BODY_PASSWORD","secret":"BODY_SECRET","access_token":"BODY_TOKEN"}],"echo":"AUTH_PRIVATE","safe":"readable"}`},
		}
		for _, format := range []DocumentFormat{DocumentHTML, DocumentMarkdown, DocumentWord} {
			p := documentMustBuild(t, documentOne(req), DocumentOptions{Format: format, Language: i18n.En})
			text := documentPreviewText(t, p, format)
			for _, secret := range []string{"QUERY_CUSTOM", "QUERY_PASSWORD", "JSON_CUSTOM", "INNER_JSON_TOKEN", "AUTH_PRIVATE", "HEADER_CUSTOM", "explicit-token", "cookie-secret", "SESSION_PRIVATE", "CLIENT_PRIVATE", "BODY_CUSTOM", "BODY_PASSWORD", "BODY_SECRET", "BODY_TOKEN"} {
				if strings.Contains(text, secret) {
					t.Errorf("leaked %q", secret)
				}
			}
			if !strings.Contains(text, "readable") || !strings.Contains(text, "visible") {
				t.Fatal("removed useful non-sensitive fields")
			}
		}
	}
}

func TestDocumentFilesVariablesAndBodyModes(t *testing.T) {
	for _, body := range []model.Body{
		{Mode: model.BodyBinary, FilePath: "/Users/private/payload.bin"},
		{Mode: model.BodyFormData, Form: []model.FormField{{Key: "upload", Value: "/Users/private/upload.pem", File: true}, {Key: "password", Value: "FORM_PASSWORD"}, {Key: "plain", Value: "field-value"}, {Key: "disabled", Value: "UNUSED_FORM", Disabled: true}}},
		{Mode: model.BodyURLEncoded, URLEncoded: []model.KV{{Key: "secret", Value: "URLENCODED_SECRET"}, {Key: "safe", Value: "{{variable}}", Description: "Form description"}}},
		{Mode: model.BodyRaw, Text: "RAW_AUTH_TOKEN {{variable}}\n@not-a-file-read"},
		{Mode: model.BodyJSON, Text: `{"password":"MALFORMED_SECRET",`},
		{Mode: model.BodyRaw, ContentType: "application/json", Text: `{"token":"MALFORMED_SECRET" broken}`},
		{Mode: model.BodyJSON, Text: "{{jsonBody}}"},
	} {
		req := model.Request{Method: model.MethodPost, URL: "{{host}}/upload", Notes: "/Users/private/payload.bin /Users/private/upload.pem RAW_AUTH_TOKEN", Body: body, Auth: model.Auth{Type: model.AuthBearer, Token: "RAW_AUTH_TOKEN"}}
		// Register both paths even when only one selected mode uses them.
		req.Body.FilePath = "/Users/private/payload.bin"
		if len(req.Body.Form) == 0 {
			req.Body.Form = []model.FormField{{Key: "unused-file", Value: "/Users/private/upload.pem", File: true}}
		}
		col := documentOne(req)
		col.Variables = []model.KV{{Key: "variable", Value: "REAL_VAR_VALUE"}}
		col.Notes = "REAL_VAR_VALUE should also be hidden when repeated"
		for _, format := range []DocumentFormat{DocumentHTML, DocumentMarkdown, DocumentWord} {
			p := documentMustBuild(t, col, DocumentOptions{Format: format, Language: i18n.En})
			s := documentPreviewText(t, p, format)
			for _, secret := range []string{"/Users/private", "FORM_PASSWORD", "URLENCODED_SECRET", "RAW_AUTH_TOKEN", "MALFORMED_SECRET", "REAL_VAR_VALUE"} {
				if strings.Contains(s, secret) {
					t.Errorf("mode %s leaked %q", body.Mode, secret)
				}
			}
			if body.Text == "{{jsonBody}}" && !strings.Contains(s, "{{jsonBody}}") {
				t.Error("lost body variable")
			}
		}
		e := documentTestEntry(t, req)
		if strings.Contains(e.Curl, "UNUSED_FORM") || strings.Contains(e.Curl, "--data '") || strings.Contains(e.Curl, "--form '") {
			t.Error("unsafe/disabled form data")
		}
	}
}

func TestDocumentCurlQuotesTreatAllInputAsData(t *testing.T) {
	malicious := "'; $(touch /tmp/never-run); `id` \" \\\nnext"
	req := model.Request{Method: model.MethodPost, URL: "https://example.invalid/" + malicious, Headers: []model.KV{{Key: "X-Test", Value: "a';$(id)`id`"}, {Key: "@/tmp/header-file", Value: "never-read"}}, Body: model.Body{Mode: model.BodyRaw, Text: "@/tmp/body-file " + malicious}}
	e := documentTestEntry(t, req)
	for _, want := range []string{"--url " + documentShellQuote(e.URL), "--header " + documentShellQuote("X-Test: a';$(id)`id`"), "--data-raw " + documentShellQuote(e.Body), "--proto '=http,https'", "--globoff", "curl -q"} {
		if !strings.Contains(e.Curl, want) {
			t.Errorf("missing safe argument: %q", want)
		}
	}
	if strings.Contains(e.Curl, "header-file") {
		t.Fatal("curl header file-read syntax")
	}
	if documentShellQuote("a'b") != `'a'"'"'b'` {
		t.Fatal("shell quote escaping")
	}
	for _, request := range []model.Request{{Method: model.MethodGRPC, URL: "https://example.invalid/rpc"}, {Method: "WS", URL: "https://example.invalid/ws"}, {Method: model.MethodGet, URL: "wss://example.invalid/ws"}, {Method: model.MethodGet, URL: "file:///Users/private/file"}, {Method: model.MethodGet, URL: "ftp://example.invalid/file"}} {
		if e := documentTestEntry(t, request); e.Curl != "" {
			t.Errorf("non-HTTP curl: %s", e.Curl)
		}
	}
}

func documentOutsideFences(s string) string {
	var out strings.Builder
	fence := ""
	for _, line := range strings.Split(s, "\n") {
		run := len(line) - len(strings.TrimLeft(line, "`"))
		if fence == "" && run >= 3 {
			fence = line[:run]
			continue
		}
		if fence != "" {
			if line == fence {
				fence = ""
			}
			continue
		}
		out.WriteString(line + "\n")
	}
	return out.String()
}

func TestDocumentHTMLAndMarkdownInjectionAndOfflineAssets(t *testing.T) {
	attack := `<img src="https://evil.invalid/pixel" onerror="alert(1)"><script>alert(1)</script> ![remote](https://evil.invalid/img) | # title`
	body := "before\n```\n" + attack + "\n``````\nafter"
	req := model.Request{Method: model.MethodPost, URL: "https://example.invalid/path", Notes: attack, Body: model.Body{Mode: model.BodyRaw, Text: body}, Headers: []model.KV{{Key: "X-Value", Value: attack, Description: attack}}}
	col := documentOne(req)
	col.Name, col.Notes, col.Items[0].Name = "<script>name</script>", attack, "![name](https://evil.invalid/a)"
	p := documentMustBuild(t, col, DocumentOptions{Format: DocumentHTML})
	s := string(p.Data)
	for _, forbidden := range []string{"<img", "<script", "<iframe", "<link", "url(", "@import", `src="https://evil`, "template.HTML"} {
		if strings.Contains(s, forbidden) {
			t.Errorf("active/external content %q", forbidden)
		}
	}
	for _, want := range []string{"&lt;img", "Content-Security-Policy", "default-src 'none'", "script-src 'none'", "img-src 'none'", "@media(max-width:", "@media print"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing HTML safety/style %q", want)
		}
	}
	p = documentMustBuild(t, col, DocumentOptions{Format: DocumentMarkdown})
	s = string(p.Data)
	outside := documentOutsideFences(s)
	for _, forbidden := range []string{"<img", "<script", "![", "https://evil.invalid", "| # title"} {
		if strings.Contains(outside, forbidden) {
			t.Errorf("markdown injection %q", forbidden)
		}
	}
	if !strings.Contains(s, "```````text\n"+body+"\n```````") {
		t.Fatal("body broke code fence")
	}
	if !strings.Contains(outside, `<a id="section-1"></a>`) || !strings.Contains(outside, "](#section-1)") {
		t.Fatal("missing stable anchor")
	}
	if strings.Contains(outside, attack) {
		t.Fatal("raw notes were not escaped")
	}
}

func TestDocumentEmptyInvalidAndLoaderFailures(t *testing.T) {
	for _, format := range []DocumentFormat{DocumentHTML, DocumentMarkdown, DocumentWord} {
		called := false
		loader := func(string) (responseexample.Sample, bool, error) {
			called = true
			return responseexample.Sample{}, false, errors.New("private path")
		}
		p, err := BuildDocument(model.Collection{Name: "Empty"}, DocumentOptions{Format: format, LoadExample: loader})
		if err != nil || p.Requests != 0 || p.Data != nil || called {
			t.Fatalf("empty: %+v %v", p, err)
		}
		col := documentOne(model.Request{ID: "req", Method: model.MethodGet, URL: "https://example.invalid"})
		p, err = BuildDocument(col, DocumentOptions{Format: format, LoadExample: loader})
		if !errors.Is(err, ErrDocumentExample) || p.Data != nil || strings.Contains(err.Error(), "private path") {
			t.Fatalf("loader error: %v", err)
		}
		for _, options := range []DocumentOptions{{Format: 255}, {FolderID: "missing"}, {FolderID: "item"}} {
			if _, err := BuildDocument(col, options); !errors.Is(err, ErrInvalid) {
				t.Errorf("invalid options: %v", err)
			}
		}
		col.Items[0].Request = nil
		if _, err := BuildDocument(col, DocumentOptions{}); !errors.Is(err, ErrInvalid) {
			t.Fatal("accepted malformed tree")
		}
	}
}

func TestDocumentLimitsBeforeCallbacksAndOutputLimits(t *testing.T) {
	large := strings.Repeat("x", documentMaxField+1)
	cases := map[string]func(*model.Collection){
		"notes":         func(c *model.Collection) { c.Notes = large },
		"request notes": func(c *model.Collection) { c.Items[0].Request.Notes = large },
		"folder headers": func(c *model.Collection) {
			c.Items = append(c.Items, model.Item{Type: model.ItemFolder, Name: "Folder", Headers: []model.KV{{Key: "X-Test", Value: large}}})
		},
		"auth": func(c *model.Collection) { c.Auth.Token = large },
		"body": func(c *model.Collection) {
			c.Items[0].Request.Body = model.Body{Mode: model.BodyRaw, Text: strings.Repeat("b", documentMaxBody+1)}
		},
		"rows": func(c *model.Collection) { c.Headers = make([]model.KV, maxRows+1) },
		"json depth": func(c *model.Collection) {
			c.Items[0].Request.Body = model.Body{Mode: model.BodyJSON, Text: strings.Repeat("[", documentJSONDepth+1) + "0" + strings.Repeat("]", documentJSONDepth+1)}
		},
		"nodes": func(c *model.Collection) { c.Items = make([]model.Item, maxNodes+1) },
		"depth": func(c *model.Collection) {
			for range maxDepth + 1 {
				c.Items = []model.Item{{Type: model.ItemFolder, Name: "Deep", Items: c.Items}}
			}
		},
		"total": func(c *model.Collection) {
			c.Headers = make([]model.KV, 140)
			for i := range c.Headers {
				c.Headers[i] = model.KV{Key: "X", Value: strings.Repeat("v", documentMaxField)}
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			col := documentOne(model.Request{ID: "r", Method: model.MethodGet, URL: "https://example.invalid"})
			mutate(&col)
			calls := 0
			p, err := BuildDocument(col, DocumentOptions{LoadExample: func(string) (responseexample.Sample, bool, error) {
				calls++
				return responseexample.Sample{}, false, nil
			}})
			if !errors.Is(err, ErrLimit) || calls != 0 || p.Data != nil {
				t.Fatalf("limit: %v calls=%d", err, calls)
			}
		})
	}
	for _, format := range []DocumentFormat{DocumentHTML, DocumentMarkdown, DocumentWord} {
		// Modest input expands in HTML entities/Markdown escaping and duplicated
		// body+cURL sections. The bounded writer must fail without partial data.
		col := documentOne(model.Request{Method: model.MethodPost, URL: "https://example.invalid", Body: model.Body{Mode: model.BodyRaw, Text: strings.Repeat("<", documentMaxBody)}})
		if format == DocumentMarkdown {
			col.Items[0].Request.Body.Text = strings.Repeat("`", documentMaxBody)
		}
		p, err := BuildDocument(col, DocumentOptions{Format: format})
		if !errors.Is(err, ErrLimit) || p.Data != nil {
			t.Fatalf("output limit %d: %v (%d)", format, err, len(p.Data))
		}
		for _, sample := range []responseexample.Sample{{Body: strings.Repeat("x", documentMaxBody+1)}, {ContentType: large}, {ContentType: "application/json", Body: strings.Repeat("[", documentJSONDepth+1) + "0" + strings.Repeat("]", documentJSONDepth+1)}} {
			col.Items[0].Request.Body = model.Body{}
			_, err := BuildDocument(col, DocumentOptions{Format: format, LoadExample: func(string) (responseexample.Sample, bool, error) { return sample, true, nil }})
			if !errors.Is(err, ErrLimit) {
				t.Fatalf("sample limit: %v", err)
			}
		}
	}
}

func TestDocumentDoesNotChangeLegacyShareBuild(t *testing.T) {
	col, _ := fixture(t)
	before := make(map[Format]Preview)
	for _, format := range []Format{Native, Postman, Hurl, K6} {
		p, err := Build(col, format)
		if err != nil {
			t.Fatal(err)
		}
		before[format] = p
	}
	for _, format := range []DocumentFormat{DocumentHTML, DocumentMarkdown, DocumentWord} {
		documentMustBuild(t, col, DocumentOptions{Format: format})
	}
	for _, format := range []Format{Native, Postman, Hurl, K6} {
		p, err := Build(col, format)
		if err != nil || !reflect.DeepEqual(before[format], p) {
			t.Fatalf("legacy %d changed: %v", format, err)
		}
	}
}

func TestDocumentNoUnsafeHTMLAnchorNames(t *testing.T) {
	col := documentFixture()
	p := documentMustBuild(t, col, DocumentOptions{})
	re := regexp.MustCompile(`(?:id|href)="([^"]*)"`)
	for _, match := range re.FindAllStringSubmatch(string(p.Data), -1) {
		id := strings.TrimPrefix(match[1], "#")
		if id != "overview" && !regexp.MustCompile(`^section-[0-9]+$`).MatchString(id) {
			t.Fatalf("user-controlled anchor %q", id)
		}
	}
}
