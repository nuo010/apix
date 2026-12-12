package gui

import (
	"strings"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/gfx"
)

func TestRightRailButtonsSitBesideTheTabStrip(t *testing.T) {
	h := newHarness(t)
	studioResize(t, h, 1440, 900)
	var top float32 = -1
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == h.App.S.Snippets.InfoPanel && hit.Bounds.Width == railButtonSize {
			top = hit.Bounds.Y
			break
		}
	}
	if top < TitlebarHeight || top > TitlebarHeight+Space2+1 {
		t.Fatalf("info button starts at %v, want it just below the titlebar (%v)", top, TitlebarHeight+Space2)
	}
}

func TestRightRailInspectorTogglePersists(t *testing.T) {
	h := newHarness(t)
	studioResize(t, h, 1586, 992)
	details := h.App.S.Request.Details
	if h.shows(details) || h.App.showRequestInspector || h.Svc.Settings.Get().ShowRequestInspector {
		t.Fatal("inspector should start closed on a wide window")
	}
	h.click(h.App.S.Snippets.InfoPanel)
	h.pump()
	if !h.shows(details) || !h.Svc.Settings.Get().ShowRequestInspector || !h.App.showRequestInspector {
		t.Fatal("rail toggle did not open and persist the inspector")
	}
	h.click(h.App.S.Snippets.InfoPanel)
	h.pump()
	if h.shows(details) || h.Svc.Settings.Get().ShowRequestInspector || h.App.showRequestInspector {
		t.Fatal("rail toggle did not close the inspector")
	}
}

func TestRightRailRepeatClickClosesTheOpenPanel(t *testing.T) {
	h := newHarness(t)
	studioResize(t, h, 1586, 992)
	details := h.App.S.Request.Details
	h.click(h.App.S.Snippets.InfoPanel)
	h.pump()
	if !h.shows(details) {
		t.Fatal("info panel did not open")
	}
	h.click(h.App.S.VarPanel.Rail)
	h.pump()
	if !h.shows(h.App.S.VarPanel.Title) || h.shows(details) {
		t.Fatal("variables did not replace the info panel")
	}
	h.click(h.App.S.VarPanel.Rail)
	h.pump()
	if h.App.varPanelOpen || h.shows(h.App.S.VarPanel.Title) || h.shows(details) || h.App.showRequestInspector {
		t.Fatal("clicking the open variables panel restored the info panel")
	}
}

func TestSnippetsPanelGeneratesCopiesAndCloses(t *testing.T) {
	h := newHarness(t)
	studioResize(t, h, 1586, 992)
	tab := h.App.Active()
	tab.Request.URL = "https://example.test/items"
	tab.Request.Method = model.MethodPost
	tab.Request.Body = model.Body{Mode: model.BodyJSON, Text: `{"a":1}`}
	tab.Request.Headers = []model.KV{{Key: "X-Token", Value: "t"}}
	h.pump()
	l := h.App.S.Snippets
	h.click(l.CodePanel)
	h.pump()
	if !h.shows(l.Title) || !h.shows("curl -X POST") || !h.shows("X-Token: t") {
		t.Fatalf("cURL snippet missing; labels %v", h.hitLabels())
	}
	h.App.snippetLang = "Go"
	studioResize(t, h, 1586, 992)
	if !h.shows("http.NewRequest") || !h.shows(`strings.NewReader(`) {
		t.Fatal("Go snippet did not render")
	}
	if h.App.snippetWrap {
		t.Fatal("snippet wrap should start off")
	}
	h.click(l.Wrap)
	h.pump()
	if !h.App.snippetWrap {
		t.Fatal("wrap toggle did not turn on")
	}
	if !h.shows(l.Title) {
		t.Fatal("turning wrap off closed the snippet panel")
	}
	h.click(l.Copy)
	h.pump()
	if got, want := h.D.Clipboard(), strings.TrimSpace(h.App.buildSnippet(tab)); got != want {
		t.Fatalf("clipboard = %q, want %q", got, want)
	}
	h.click(l.CodePanel)
	h.pump()
	if h.App.snippetsOpen || h.shows("http.NewRequest") {
		t.Fatal("rail toggle did not close the snippets panel")
	}
	tab.Request.URL = ""
	h.click(l.CodePanel)
	h.pump()
	if !h.shows(l.Empty) {
		t.Fatal("empty URL did not show the snippet empty hint")
	}
}

func TestWorkbenchPanelsKeepEditorWidthAndDismiss(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh", "en"} {
			t.Run(theme+"/"+language, func(t *testing.T) {
				h := newHarness(t)
				h.App.ApplySettings(model.Settings{Language: language, Theme: theme})
				h.App.Active().Request.URL = "https://example.test/items"
				studioResize(t, h, 960, 600)
				urlWidth := func() float32 {
					for _, hit := range h.D.Snapshot().Hits {
						if hit.Label == h.App.S.Request.URL {
							return hit.Bounds.Width
						}
					}
					t.Fatal("URL field missing")
					return 0
				}
				before := urlWidth()
				for _, label := range []string{h.App.S.Snippets.CodePanel, h.App.S.VarPanel.Rail, h.App.S.Snippets.InfoPanel} {
					h.click(label)
					if width := urlWidth(); width != before || width < 200 {
						t.Fatalf("panel %s squeezed URL: %v -> %v", label, before, width)
					}
					if err := h.D.Key(gfx.KeyEscape, 0); err != nil {
						t.Fatal(err)
					}
					if h.App.snippetsOpen || h.App.varPanelOpen || h.App.inspectorOverlay {
						t.Fatalf("Escape did not dismiss %s", label)
					}
				}
				h.click(h.App.S.Snippets.CodePanel)
				h.click(h.App.S.VarPanel.Rail)
				if h.App.snippetsOpen || !h.App.varPanelOpen || !h.shows(h.App.S.VarPanel.Title) {
					t.Fatal("narrow drawer prevented switching panels")
				}
				h.click(h.App.S.VarPanel.Collapse)
				studioResize(t, h, 1586, 992)
				h.click(h.App.S.Snippets.CodePanel)
				h.click(h.App.S.VarPanel.Rail)
				if h.App.snippetsOpen || !h.App.varPanelOpen {
					t.Fatal("explicit panels must be mutually exclusive")
				}
				h.click(h.App.S.VarPanel.Collapse)
				if h.App.varPanelOpen {
					t.Fatal("variables close did not dismiss the panel")
				}
			})
		}
	}
}

func TestSnippetLanguagesRenderRunnableCode(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Request.URL = "https://example.test/x"
	tab.Request.Body = model.Body{Mode: model.BodyURLEncoded, URLEncoded: []model.KV{{Key: "a", Value: "1"}, {Key: "b", Value: "2", Disabled: true}}}
	for _, tt := range []struct{ lang, want string }{
		{"cURL", "curl -X GET 'https://example.test/x'"},
		{"Python", "requests.request(\"get\", url, data=data)"},
		{"JavaScript", "await fetch(\"https://example.test/x\""},
	} {
		h.App.snippetLang = tt.lang
		if got := h.App.buildSnippet(tab); !strings.Contains(got, tt.want) || strings.Contains(got, "b=2") {
			t.Errorf("%s snippet = %q, want %q without disabled pairs", tt.lang, got, tt.want)
		}
	}
}
