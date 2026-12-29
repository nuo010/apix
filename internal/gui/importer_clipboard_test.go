package gui

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	requestservice "github.com/apix/apix/internal/service/request"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestImportCurlFromClipboard(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			svc := fake.New()
			settings := svc.Settings.Get()
			settings.Language = string(lang)
			if err := svc.Settings.Save(settings); err != nil {
				t.Fatal(err)
			}
			h := newHarness(t, svc)
			h.D.SetClipboard(`curl -kL --compressed 'https://example.test/orders?status=open' -H 'Authorization: Bearer {{token}}' -d '{"item":"book"}'`)

			h.App.importCurlFromClipboard()
			collectionsPaint(h)
			h.waitFor("clipboard curl review", func() bool { return !h.App.importer.parsing && h.App.importer.preview != nil })
			h.pump()

			if !h.App.importer.open || h.App.importer.source != importCurl || !h.App.importer.paste {
				t.Fatalf("unexpected importer state: open=%t source=%v paste=%t", h.App.importer.open, h.App.importer.source, h.App.importer.paste)
			}
			if len(h.App.importer.preview.Warnings) != 0 || h.shows(h.App.S.Import.Acknowledge) {
				t.Fatal("supported curl options should not require acknowledgement")
			}
			h.click(h.App.S.Import.Submit)
			r := h.App.Active().Request
			if r.Options.VerifyTLS != model.ToggleOff || r.Options.FollowRedirects != model.ToggleOn {
				t.Fatalf("imported request options = %+v", r.Options)
			}
			if r.URL != "https://example.test/orders?status=open" || r.Method != model.MethodPost || r.Body.Mode != model.BodyJSON || r.Body.Text != "{\n  \"item\": \"book\"\n}" || len(r.Params) != 1 || r.Params[0] != (model.KV{Key: "status", Value: "open"}) || len(r.Headers) != 1 || r.Headers[0].Key != "Authorization" {
				t.Fatalf("imported request = %#v", r)
			}
			if h.App.importer.open || h.App.Active().CollectionID != "" {
				t.Fatal("clipboard curl import should close and open an unsaved request")
			}
		})
	}
}

func TestClipboardCurlPreservesWireQuery(t *testing.T) {
	const uri = "/api?z=%2f&flag&&q=a%20b&z=2&literal=%7B%7Bv%7D%7D"
	received := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { received <- r.RequestURI }))
	defer server.Close()
	svc := fake.New()
	svc.Requests = requestservice.New()
	h := newHarness(t, svc)
	h.D.SetClipboard("curl '" + server.URL + uri + "'")
	h.App.importCurlFromClipboard()
	collectionsPaint(h)
	h.waitFor("clipboard curl review", func() bool { return !h.App.importer.parsing && h.App.importer.preview != nil })
	h.click(h.App.S.Import.Submit)
	draft := h.App.Active().Request
	if draft.URL != server.URL+uri {
		t.Fatalf("imported URL: %q", draft.URL)
	}
	cmd, err := requestCURLChecked(draft)
	if err != nil || !strings.Contains(cmd, "'"+server.URL+uri+"'") {
		t.Fatalf("copied curl: %q, %v", cmd, err)
	}
	h.click(h.App.S.Request.Send)
	h.waitFor("HTTP response", func() bool { return h.App.Active().Response != nil })
	if got := <-received; got != uri {
		t.Fatalf("server received %q, want %q", got, uri)
	}
}

func TestImportCurlFromClipboardErrors(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		h := newHarness(t)
		h.D.SetClipboard("   \n\t ")
		h.App.importCurlFromClipboard()
		collectionsPaint(h)
		h.pump()
		if h.App.importer.open || !h.shows(h.App.S.Import.ClipboardEmpty) {
			t.Fatal("empty clipboard should stay closed and show empty clipboard toast")
		}
	})

	t.Run("not curl", func(t *testing.T) {
		h := newHarness(t)
		h.D.SetClipboard(`{"hello":"world"}`)
		h.App.importCurlFromClipboard()
		collectionsPaint(h)
		h.pump()
		if h.App.importer.open || !h.shows(h.App.S.Import.ClipboardNotCurl) {
			t.Fatal("non-curl clipboard should stay closed and show not-curl toast")
		}
	})

	t.Run("read failure", func(t *testing.T) {
		orig := readClipboardText
		readClipboardText = func() (string, error) { return "", errors.New("clipboard unavailable") }
		t.Cleanup(func() { readClipboardText = orig })

		h := newHarness(t)
		h.App.importCurlFromClipboard()
		collectionsPaint(h)
		h.pump()
		if h.App.importer.open || !h.shows(h.App.S.Import.ClipboardError) {
			t.Fatal("clipboard error should stay closed and show error toast")
		}
	})

	t.Run("invalid curl stays in dialog", func(t *testing.T) {
		h := newHarness(t)
		cmd := "curl --request POST"
		h.D.SetClipboard(cmd)
		h.App.importCurlFromClipboard()
		collectionsPaint(h)
		h.waitFor("invalid curl parse", func() bool { return !h.App.importer.parsing && h.App.importer.err != "" })
		h.pump()
		if !h.App.importer.open || !h.App.importer.paste || h.App.importer.input != cmd || h.App.importer.preview != nil {
			t.Fatalf("invalid clipboard curl should remain open for editing: open=%t paste=%t input=%q err=%q", h.App.importer.open, h.App.importer.paste, h.App.importer.input, h.App.importer.err)
		}
	})

	t.Run("warnings require acknowledgement", func(t *testing.T) {
		h := newHarness(t)
		h.D.SetClipboard(`curl --compressed -H 'Accept-Encoding: br' https://example.test/encoded`)
		h.App.importCurlFromClipboard()
		collectionsPaint(h)
		h.waitFor("warning review", func() bool { return !h.App.importer.parsing && h.App.importer.preview != nil })
		h.pump()
		warnings := h.App.importer.preview.Warnings
		if len(warnings) != 1 || warnings[0].Code != "transport_flags_ignored" {
			t.Fatalf("expected compression warning, got %v", warnings)
		}
		h.click(h.App.S.Import.Acknowledge)
		h.click(h.App.S.Import.Submit)
		if h.App.importer.open || h.App.Active().Request.URL != "https://example.test/encoded" {
			t.Fatalf("acknowledged clipboard curl did not import: url=%q", h.App.Active().Request.URL)
		}
	})
}

func TestPasteCurlIntoURLBarOpensImportReview(t *testing.T) {
	h := newHarness(t)
	h.App.Active().Request.URL = "https://existing.test/keep"
	h.pump()

	raw := "curl \\\r\n  -X PUT \\\r\n  https://example.test/pasted \\\r\n  -H 'X-Mode: paste'"
	h.D.SetClipboard(raw)
	original := readClipboardText
	readClipboardText = func() (string, error) { return h.D.Clipboard(), nil }
	t.Cleanup(func() { readClipboardText = original })
	h.click(h.App.S.Request.URL)
	if _, err := h.D.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := h.D.ShortcutChord(ui.Primary, 'v'); err != nil {
		t.Fatal(err)
	}
	h.waitFor("pasted url curl review", func() bool { return !h.App.importer.parsing && h.App.importer.preview != nil })
	h.pump()

	if h.App.Active().Request.URL != "https://existing.test/keep" || h.App.Active().Dirty {
		t.Fatalf("pasting curl mutated existing tab before confirmation: url=%q dirty=%t", h.App.Active().Request.URL, h.App.Active().Dirty)
	}
	h.click(h.App.S.Import.Submit)
	r := h.App.Active().Request
	if r.Method != model.MethodPut || r.URL != "https://example.test/pasted" || len(r.Headers) != 1 || r.Headers[0].Key != "X-Mode" {
		t.Fatalf("pasted curl request = %#v", r)
	}
}

func TestImportDialogLayoutCleanWithReadClipboard(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		for _, dark := range []bool{false, true} {
			name := string(lang) + "/light"
			if dark {
				name = string(lang) + "/dark"
			}
			t.Run(name, func(t *testing.T) {
				svc := fake.New()
				settings := svc.Settings.Get()
				settings.Language = string(lang)
				if dark {
					settings.Theme = "dark"
				} else {
					settings.Theme = "light"
				}
				if err := svc.Settings.Save(settings); err != nil {
					t.Fatal(err)
				}
				h := newHarness(t, svc)
				openImportForTest(h)
				h.pump()
				if problems := headless.CheckLayout(h.D.Snapshot()); len(problems) > 0 {
					t.Fatalf("layout problems in import dialog (%s): %+v", name, problems)
				}
			})
		}
	}
}

func newClipboardMonitorHarness(t *testing.T, lang i18n.Lang) *harness {
	t.Helper()
	svc := fake.New()
	settings := svc.Settings.Get()
	settings.Language = string(lang)
	settings.OnboardingCompleted = true
	if err := svc.Settings.Save(settings); err != nil {
		t.Fatal(err)
	}
	a := New(svc)
	d, err := app.NewDriver(a.Config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	a.Active().Request.Name = "Existing request"
	h := &harness{t: t, App: a, Svc: svc, D: d}
	h.pump()
	return h
}

func clickClipboardNewTab(h *harness) {
	h.t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == h.App.S.Tabs.New && hit.Role == gfx.RoleButton && hit.Bounds.Width <= TabBarHeight {
			b := hit.Bounds
			before := len(h.App.Tabs())
			if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				h.t.Fatal(err)
			}
			if len(h.App.Tabs()) != before+1 {
				h.t.Fatalf("new tab button did not open a tab: %+v", b)
			}
			return
		}
	}
	h.t.Fatal("new tab button not found")
}

func TestNewTabImportsClipboardCurlDirectly(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			h := newClipboardMonitorHarness(t, lang)
			cmd := `curl -X 'GET' 'http://127.0.0.1:8787/health'`
			h.D.SetClipboard(cmd)
			h.pump()

			clickClipboardNewTab(h)
			h.pump()

			r := h.App.Active().Request
			if h.App.importer.open || r.Method != model.MethodGet || r.URL != "http://127.0.0.1:8787/health" {
				t.Fatalf("new tab did not import clipboard curl without prompting: open=%t req=%#v", h.App.importer.open, r)
			}
		})
	}
}

func TestNewTabImportsCurlWithExtraURLQuote(t *testing.T) {
	h := newClipboardMonitorHarness(t, i18n.Zh)
	cmd := "curl --url ''https://api.example.test:38886/v1/records/search' \\\n" +
		"  -H 'Content-Type: application/json' \\\n" +
		"  -H 'X-Access-Token: example-header-token' \\\n" +
		"  --data-raw '{\"recordId\":\"example-record-id\"}' \\\n" +
		"  --insecure"
	h.D.SetClipboard(cmd)
	h.pump()
	clickClipboardNewTab(h)
	h.pump()
	r := h.App.Active().Request
	if h.App.importer.open || r.Method != model.MethodPost || r.URL != "https://api.example.test:38886/v1/records/search" || !strings.Contains(r.Body.Text, "recordId") {
		t.Fatalf("new tab did not fill the copied curl: open=%t req=%#v", h.App.importer.open, r)
	}
}

func TestNewTabImportsChromeCurlWithCookieAndJSONBody(t *testing.T) {
	h := newClipboardMonitorHarness(t, i18n.Zh)
	cmd := "curl --url 'https://example.test/sections' \\\n" +
		"  -H 'accept: application/json, text/plain, */*' \\\n" +
		"  -H 'content-type: application/json' \\\n" +
		"  -b 'X-Access-Token=example-access-cookie; token=example-session-cookie' \\\n" +
		"  -H 'sec-ch-ua: \"Chromium\";v=\"158\", \"Not.A/Brand\";v=\"24\"' \\\n" +
		"  -H 'sec-ch-ua-mobile: ?0' \\\n" +
		"  --data-raw '{\"orgCode\":\"example-org\",\"departCode\":\"example-department\"}'"
	h.D.SetClipboard(cmd)
	h.pump()
	clickClipboardNewTab(h)
	h.pump()
	r := h.App.Active().Request
	wantBody := "{\n  \"orgCode\": \"example-org\",\n  \"departCode\": \"example-department\"\n}"
	if h.App.importer.open || r.Method != model.MethodPost || r.URL != "https://example.test/sections" || r.Body.Mode != model.BodyJSON || r.Body.Text != wantBody {
		t.Fatalf("new tab did not import chrome curl with formatted json: open=%t req=%#v", h.App.importer.open, r)
	}
	found := false
	for _, header := range r.Headers {
		if strings.EqualFold(header.Key, "Cookie") && header.Value == "X-Access-Token=example-access-cookie; token=example-session-cookie" {
			found = true
		}
	}
	if !found {
		t.Fatalf("cookie header = %#v", r.Headers)
	}
}

func TestNewTabStripsChatAroundClipboardCurl(t *testing.T) {
	h := newClipboardMonitorHarness(t, i18n.Zh)
	cmd := "示例请求使用 orgCode 和 departCode:\n" +
		"curl --url 'https://example.test/sections' \\\n" +
		"  -H 'content-type: application/json' \\\n" +
		"  -b 'X-Access-Token=example-access-cookie; token=example-session-cookie' \\\n" +
		"  --data-raw '{\"orgCode\":\"example-org\",\"departCode\":\"example-department\"}'\n" +
		"示例接口返回错误"
	h.D.SetClipboard(cmd)
	h.pump()
	clickClipboardNewTab(h)
	h.pump()
	r := h.App.Active().Request
	if h.App.importer.open || r.Method != model.MethodPost || r.URL != "https://example.test/sections" || !strings.Contains(r.Body.Text, "departCode") {
		t.Fatalf("chat around curl was not imported: open=%t req=%#v err=%q", h.App.importer.open, r, h.App.importer.err)
	}
}

func TestNewTabReportsInvalidClipboardCurl(t *testing.T) {
	h := newClipboardMonitorHarness(t, i18n.Zh)
	h.D.SetClipboard("curl https://example.test ; echo hi")
	h.pump()
	clickClipboardNewTab(h)
	h.pump()
	explained := false
	for _, toast := range h.App.toasts {
		if toast.title == h.App.S.Import.ClipboardCurl && strings.Contains(toast.detail, h.App.S.Import.InvalidCurl) {
			explained = true
		}
	}
	if h.App.Active().Request.URL != "" || !explained {
		t.Fatalf("invalid curl was imported or not explained: url=%q toasts=%+v", h.App.Active().Request.URL, h.App.toasts)
	}
}

func TestNewTabClipboardImportDeduplication(t *testing.T) {
	h := newClipboardMonitorHarness(t, i18n.Zh)
	cmd := `curl -X 'GET' 'http://127.0.0.1:8787/health'`
	h.D.SetClipboard(cmd)
	clickClipboardNewTab(h)
	h.pump()
	if h.App.Active().Request.URL != "http://127.0.0.1:8787/health" {
		t.Fatal("new tab did not import clipboard curl")
	}

	// Creating another tab with the same clipboard content must not import again.
	clickClipboardNewTab(h)
	h.pump()
	if h.App.Active().Request.URL != "" {
		t.Fatalf("same clipboard curl imported twice: %q", h.App.Active().Request.URL)
	}

	// Copying unrelated text clears last-seen curl so copying the same curl again imports.
	h.D.SetClipboard("plain text")
	clickClipboardNewTab(h)
	h.pump()
	if h.App.Active().Request.URL != "" {
		t.Fatal("plain text was imported as a request")
	}

	h.D.SetClipboard(cmd)
	clickClipboardNewTab(h)
	h.pump()
	if h.App.Active().Request.URL != "http://127.0.0.1:8787/health" {
		t.Fatal("re-copied curl was not imported")
	}
}

func TestNewTabClipboardWarningsOpenReviewDialog(t *testing.T) {
	h := newClipboardMonitorHarness(t, i18n.En)
	h.D.SetClipboard(`curl --compressed -H 'Accept-Encoding: br' https://example.test/encoded`)
	h.pump()
	clickClipboardNewTab(h)
	h.waitFor("warned clipboard curl review", func() bool { return !h.App.importer.parsing && h.App.importer.preview != nil })
	h.pump()
	if !h.App.importer.open || len(h.App.importer.preview.Warnings) == 0 {
		t.Fatalf("warned curl should open review dialog: open=%t warnings=%d", h.App.importer.open, len(h.App.importer.preview.Warnings))
	}
}

func TestNewTabClipboardIgnoresOwnCopyCurlAndInvalidText(t *testing.T) {
	h := newClipboardMonitorHarness(t, i18n.Zh)

	// Non-executable prose starting with "curl" must not be imported.
	h.D.SetClipboard("curl is a command line tool")
	clickClipboardNewTab(h)
	h.pump()
	if h.App.importer.open || h.App.Active().Request.URL != "" {
		t.Fatalf("invalid curl text was imported: open=%t url=%q", h.App.importer.open, h.App.Active().Request.URL)
	}

	// Copying a request as cURL from apix itself must not re-import it.
	col, err := h.Svc.Collections.Create("Clipboard test")
	if err != nil {
		t.Fatal(err)
	}
	req := model.NewRequest("req-health")
	req.Name = "Health check"
	req.Method = model.MethodGet
	req.URL = "http://127.0.0.1:8787/health"
	saved, err := h.Svc.Collections.SaveRequest(col.ID, "", req)
	if err != nil {
		t.Fatal(err)
	}
	h.App.OpenRequest(saved, col.ID)
	collectionsPaint(h)
	collectionsContext(h, "Health check", h.App.S.Request.CopyCURL)
	clickClipboardNewTab(h)
	h.pump()
	if h.App.importer.open || h.App.Active().Request.URL != "" {
		t.Fatalf("apix's own Copy as cURL was imported: open=%t url=%q", h.App.importer.open, h.App.Active().Request.URL)
	}
}

func TestClipboardReadOnlyOnUserNewTab(t *testing.T) {
	origRead := readClipboardText
	reads := 0
	readClipboardText = func() (string, error) { reads++; return "curl https://example.test/request", nil }
	t.Cleanup(func() { readClipboardText = origRead })
	h := newClipboardMonitorHarness(t, i18n.En)
	if err := h.D.ActivateWindow(); err != nil {
		t.Fatal(err)
	}
	h.App.NewTab()
	h.pump()
	if reads != 0 || h.App.Active().Request.URL != "" {
		t.Fatalf("unexpected clipboard read before user action: %d", reads)
	}
	if _, err := h.D.ShortcutChord(ui.Primary, 't'); err != nil {
		t.Fatal(err)
	}
	h.pump()
	if reads != 1 || h.App.Active().Request.URL != "https://example.test/request" {
		t.Fatalf("new-tab shortcut: reads=%d, url=%q", reads, h.App.Active().Request.URL)
	}
}

func TestNewTabCurlAutoFormatsRawJSONAndKeepsNonJSONRaw(t *testing.T) {
	t.Run("raw json formatted", func(t *testing.T) {
		h := newClipboardMonitorHarness(t, i18n.Zh)
		h.D.SetClipboard(`curl -X POST 'https://example.test/page' -H 'Content-Type: application/json' --data-raw '{"pageNo":1,"pageSize":200}'`)
		clickClipboardNewTab(h)
		h.pump()

		tab := h.App.Active()
		want := "{\n  \"pageNo\": 1,\n  \"pageSize\": 200\n}"
		if tab.Request.Body.Mode != model.BodyJSON || tab.Request.Body.Text != want || tab.Dirty {
			t.Fatalf("body=%#v dirty=%t want=%q", tab.Request.Body, tab.Dirty, want)
		}
	})

	t.Run("non json raw unchanged", func(t *testing.T) {
		h := newClipboardMonitorHarness(t, i18n.Zh)
		h.D.SetClipboard(`curl -X POST 'https://example.test/xml' -H 'Content-Type: application/xml' --data-raw '<root><a>1</a></root>'`)
		clickClipboardNewTab(h)
		h.pump()

		body := h.App.Active().Request.Body
		if body.Mode != model.BodyRaw || body.Text != "<root><a>1</a></root>" {
			t.Fatalf("non-json raw body changed: %#v", body)
		}
	})

	t.Run("warned curl json formatted after review", func(t *testing.T) {
		h := newClipboardMonitorHarness(t, i18n.Zh)
		h.D.SetClipboard(`curl --compressed -H 'Accept-Encoding: br' -H 'Content-Type: application/json' 'https://example.test/warn' --data-raw '{"pageNo":1,"pageSize":200}'`)
		clickClipboardNewTab(h)
		h.waitFor("warned curl review", func() bool { return !h.App.importer.parsing && h.App.importer.preview != nil })
		h.pump()
		h.click(h.App.S.Import.Acknowledge)
		h.click(h.App.S.Import.Submit)
		h.pump()

		body := h.App.Active().Request.Body
		want := "{\n  \"pageNo\": 1,\n  \"pageSize\": 200\n}"
		if body.Mode != model.BodyJSON || body.Text != want {
			t.Fatalf("warned curl body = %#v, want %q", body, want)
		}
	})
}

func TestImportedCurlSelectsBodyOnlyWithoutQueryParameters(t *testing.T) {
	for _, variant := range []struct {
		lang  i18n.Lang
		theme string
	}{{i18n.Zh, "light"}, {i18n.En, "dark"}} {
		for _, route := range []string{"new tab", "review"} {
			for _, tc := range []struct {
				name, command string
				section       requestSection
			}{
				{"json", `curl 'https://example.test/body' --data-raw '{"pageNo":1}'`, requestBody},
				{"raw", `curl 'https://example.test/body' --data-raw '<root>value</root>'`, requestBody},
				{"urlencoded", `curl 'https://example.test/body' -d 'name=book'`, requestBody},
				{"multipart", `curl 'https://example.test/body' -F 'name=book'`, requestBody},
				{"binary", `curl 'https://example.test/body' --data-binary '@/never-read/body.bin'`, requestBody},
				{"query and body", `curl 'https://example.test/body?q=active' --data-raw '{"pageNo":1}'`, requestParams},
				{"empty query value and body", `curl 'https://example.test/body?q=' --data-raw '{"pageNo":1}'`, requestParams},
				{"no body", `curl 'https://example.test/body'`, requestParams},
				{"empty body", `curl 'https://example.test/body' --data-raw ''`, requestParams},
			} {
				t.Run(string(variant.lang)+"/"+route+"/"+tc.name, func(t *testing.T) {
					h := newClipboardMonitorHarness(t, variant.lang)
					settings := h.Svc.Settings.Get()
					settings.Theme = variant.theme
					h.App.ApplySettings(settings)
					if route == "new tab" {
						h.D.SetClipboard(tc.command)
						clickClipboardNewTab(h)
					} else {
						h.App.openImportCurl(tc.command)
						settingsRepaint(t, h)
					}
					if h.App.importer.open {
						h.waitFor("curl review", func() bool { return !h.App.importer.parsing && h.App.importer.preview != nil })
						if len(h.App.importer.preview.Warnings) > 0 {
							h.click(h.App.S.Import.Acknowledge)
						}
						h.click(h.App.S.Import.Submit)
					}
					h.pump()
					tab := h.App.Active()
					if h.App.importer.open || tab.Request.URL == "" || h.App.requestTab(tab).section != tc.section {
						t.Fatalf("imported URL=%q section=%v, want %v", tab.Request.URL, h.App.requestTab(tab).section, tc.section)
					}
					label := h.App.requestSectionLabel(tc.section)
					selected := false
					for _, hit := range h.D.Snapshot().Hits {
						selected = selected || (hit.Label == label || strings.HasPrefix(hit.Label, label+" ")) && hit.Selected
					}
					if !selected {
						t.Fatalf("default section %q is not selected in the UI", label)
					}
					h.click(h.App.S.Request.Params)
					h.pump()
					if h.App.requestTab(tab).section != requestParams {
						t.Fatal("import default overrode a manual section change")
					}
				})
			}
		}
	}
}
