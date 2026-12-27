package gui

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// A Pump applies only pending effect wakes. Resize explicitly repaints fixture
// changes made by a test, without requiring any change to the shared harness.
func responsePaint(h *harness) {
	h.t.Helper()
	if err := h.D.Resize(1280, 800); err != nil {
		h.t.Fatal(err)
	}
}

// Request and response sections can share a translated label. The response
// pane is declared after the request editor, so its exact match is the last hit.
func responseClickTab(h *harness, label string) ui.Rect {
	h.t.Helper()
	hits := h.D.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		if hits[i].Label == label {
			bounds := hits[i].Bounds
			if err := h.D.Click(bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2); err != nil {
				h.t.Fatal(err)
			}
			return bounds
		}
	}
	h.t.Fatalf("no response tab named %q on screen; have %q", label, h.hitLabels())
	return ui.Rect{}
}

func responseHarness(t *testing.T, response model.Response, sendErr error) *harness {
	t.Helper()
	svc := fake.New()
	svc.Requests.(*fake.Requests).Fn = func(context.Context, model.Request) (model.Response, error) {
		return response, sendErr
	}
	h := newHarness(t, svc)
	h.App.S = i18n.For(i18n.En)
	h.App.Active().Request.URL = "https://example.test/response"
	responsePaint(h)
	h.click(h.App.S.Request.Send)
	h.waitFor("send completion", func() bool { return !h.App.Active().Sending })
	h.pump()
	return h
}

func TestResponseShortcutHintMatchesPlatform(t *testing.T) {
	for _, language := range []i18n.Lang{i18n.Zh, i18n.En} {
		for platform, shortcut := range map[string]string{"darwin": "⌘+Enter", "windows": "Ctrl+Enter", "linux": "Ctrl+Enter"} {
			h := newHarness(t)
			h.App.Platform = platform
			h.App.S = i18n.For(language)
			responsePaint(h)
			if !(h.shows(h.App.S.Response.EmptyTitle) && h.shows(h.App.S.Response.EmptyHint) && h.shows(shortcut)) {
				t.Fatalf("%s/%s: incorrect shortcut hint", language, platform)
			}
		}
	}
}

func TestResponseTabsStayVisibleThroughSendStates(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	labels := h.App.S.Response
	responsePaint(h)
	initial := responseClickTab(h, labels.Headers)
	tabLabels := []string{labels.Body, labels.Headers, labels.Tests, labels.Netlog.Title, labels.Timeline, labels.Cookies, labels.Events}
	initialBounds := make(map[string]gfx.Rect)
	for _, hit := range h.D.Snapshot().Hits {
		if slices.Contains(tabLabels, hit.Label) && hit.Bounds.Y == initial.Y {
			initialBounds[hit.Label] = hit.Bounds
		}
	}
	finish := make(chan struct{})
	h.Svc.Requests.(*fake.Requests).Fn = func(ctx context.Context, _ model.Request) (model.Response, error) {
		select {
		case <-finish:
			return model.Response{}, fmt.Errorf("connection refused")
		case <-ctx.Done():
			return model.Response{}, ctx.Err()
		}
	}
	for _, state := range []struct {
		name    string
		sending bool
		err     string
		result  *model.Response
	}{
		{name: "idle"},
		{name: "sending", sending: true},
		{name: "failed", err: "connection refused"},
		{name: "canceled", err: context.Canceled.Error()},
		{name: "complete", result: &model.Response{StatusCode: 200, Status: "200 OK", Headers: []model.KV{{Key: "X-Test", Value: "ready"}}}},
	} {
		if state.sending {
			tab.Request.URL = "https://example.test/response"
			h.App.Send(tab)
		} else {
			if tab.Sending {
				close(finish)
				h.waitFor("send to fail", func() bool { return !tab.Sending })
			}
			tab.Err, tab.Response = state.err, state.result
		}
		responsePaint(h)
		for _, label := range tabLabels {
			found := false
			for _, hit := range h.D.Snapshot().Hits {
				if hit.Label == label && hit.Bounds == initialBounds[label] {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s: tab %q missing from the response bar", state.name, label)
			}
		}
		if h.App.response.views[tab.ID].section != responseHeaders {
			t.Fatalf("%s: selected response tab changed", state.name)
		}
	}
	if !h.shows("X-Test") || !h.shows("200 OK") {
		t.Fatal("completed response did not populate the selected tab")
	}
}

func TestResponseStatusDurationAndSizeAfterSend(t *testing.T) {
	h := responseHarness(t, model.Response{StatusCode: 200, Status: "200 OK", Duration: 12 * time.Millisecond, Size: 1536}, nil)
	for _, label := range []string{"200 OK", "12 ms", "1.50 KB"} {
		if !h.shows(label) {
			t.Errorf("response does not show %q", label)
		}
	}
}

func TestResponseToolbarKeepsStatusAndActionsOnSeparateRows(t *testing.T) {
	h := responseHarness(t, model.Response{StatusCode: 200, Status: "200 OK", Body: []byte(`{"result":true}`)}, nil)
	for _, width := range []int{1280, 960} {
		if err := h.D.Resize(width, 600); err != nil {
			t.Fatal(err)
		}
		snapshot := h.D.Snapshot()
		hit := func(label string) ui.Rect {
			for _, hit := range snapshot.Hits {
				if hit.Label == label {
					return hit.Bounds
				}
			}
			t.Fatalf("width %d: missing control %q; hits: %v", width, label, snapshot.Hits)
			return ui.Rect{}
		}
		labels := h.App.S.Response
		mode, enc, search, download := hit(labels.ViewMode), hit(labels.Encoding), hit(labels.Search), hit(labels.Download)
		if hit(labels.Body).Y >= mode.Y || mode.X+mode.Width > enc.X || enc.X+enc.Width > search.X || search.X >= download.X || download.X+download.Width > float32(width) {
			t.Fatalf("width %d: response toolbar is clipped or out of order", width)
		}
		statusFound := false
		for _, label := range snapshot.Labels {
			statusFound = statusFound || label.Value == "200 OK" && label.Bounds.Y < mode.Y && label.Bounds.X > mode.X
		}
		if !statusFound {
			t.Fatalf("width %d: status is not on the upper row", width)
		}
		h.click(labels.Wrap)
		if v := h.App.response.views[h.App.Active().ID]; v.wrap != (width == 1280) {
			t.Fatal("wrap button did not toggle word wrapping")
		}
	}
}

func TestResponseInspectorKeepsNarrowAndErrorBodiesVisible(t *testing.T) {
	h := responseHarness(t, model.Response{StatusCode: 200, Status: "200 OK", Body: []byte(`{"result":true}`)}, nil)
	studioResize(t, h, 1586, 992)
	h.click(h.App.S.Snippets.InfoPanel)
	details := h.App.S.Request.Details
	if !h.shows(details) || !h.shows("200 OK") || !h.shows("JSON") {
		t.Fatal("wide successful JSON response is missing its status or format")
	}
	if err := h.D.Resize(960, 600); err != nil {
		t.Fatal(err)
	}
	if h.shows(details) || !h.shows("result") || !h.shows("200 OK") {
		t.Fatal("narrow response did not keep its body and status without the side panel")
	}
	h.App.Active().Response = &model.Response{StatusCode: 404, Status: "404 Not Found", Body: []byte("missing resource")}
	responsePaint(h)
	if !h.shows("missing resource") || !h.shows("404 Not Found") {
		t.Fatal("error response should show its own status and body, not the success panel")
	}
}

func TestResponseStatusColorsInBothThemes(t *testing.T) {
	h := newHarness(t)
	for _, theme := range []string{"light", "dark"} {
		h.App.ApplySettings(model.Settings{Language: "en", Theme: theme})
		for _, tt := range []struct {
			code   int
			status string
			color  ui.Color
		}{
			{200, "200 OK", h.App.theme.Success},
			{302, "302 Found", h.App.palette.Options},
			{404, "404 Not Found", h.App.palette.Warning},
			{500, "500 Internal Server Error", h.App.theme.Danger},
		} {
			h.App.Active().Response = &model.Response{StatusCode: tt.code, Status: tt.status, Duration: 1234 * time.Millisecond}
			responsePaint(h)
			found := false
			for _, label := range h.D.Snapshot().Labels {
				if label.Value == tt.status {
					found = true
					if label.Color != tt.color {
						t.Errorf("%s: %s color = %v, want %v", theme, tt.status, label.Color, tt.color)
					}
				}
			}
			if !found || !h.shows("1.23 s") {
				t.Errorf("%s: missing status %q or duration", theme, tt.status)
			}
		}
	}
}

func TestResponseHeaderTableScrollsInsideFixedViewport(t *testing.T) {
	headers := make([]model.KV, 30)
	for i := range headers {
		headers[i] = model.KV{Key: fmt.Sprintf("X-Header-%02d", i), Value: fmt.Sprintf("value-%02d", i)}
	}
	h := responseHarness(t, model.Response{StatusCode: 200, Status: "200 OK", Headers: headers}, nil)
	labels := h.App.S.Response
	tabBounds := responseClickTab(h, labels.Headers)
	x, y := tabBounds.X+Space6, tabBounds.Y+tabBounds.Height+3*Space6
	authMust(t, h.D.Move(x, y))
	var scrollbar gfx.Rect
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == labels.Headers && hit.Bounds.X > tabBounds.X+tabBounds.Width {
			scrollbar = hit.Bounds
		}
	}
	if scrollbar.Height == 0 {
		t.Fatalf("overflowing header table has no scrollbar: tab=%+v, viewport=%v, hits=%v", tabBounds, h.App.response.views[h.App.Active().ID].headerTable.Scroll.Viewport, h.hitLabels())
	}
	if !h.shows("X-Header-00") || h.shows("X-Header-29") {
		t.Fatal("header table did not constrain its visible rows")
	}
	authMust(t, h.D.Scroll(gfx.ScrollEvent{X: tabBounds.X + Space6, Y: scrollbar.Y + scrollbar.Height/2, DeltaY: 1200, Precise: true}))
	if !h.shows("X-Header-29") {
		t.Fatal("header table did not scroll to the last row")
	}
	bodyBounds := responseClickTab(h, labels.Body)
	if bodyBounds.Y != tabBounds.Y {
		t.Fatalf("response tabs moved from y=%v to y=%v", tabBounds.Y, bodyBounds.Y)
	}
}

func TestResponsePrettyRawAndHeaders(t *testing.T) {
	body := `{"z":1,"a":2}`
	h := responseHarness(t, model.Response{
		StatusCode: 200, Status: "200 OK", Body: []byte(body),
		Headers: []model.KV{{Key: "Content-Type", Value: "application/json"}, {Key: "X-Trace", Value: "trace-123"}},
	}, nil)
	if !h.shows(`  "z": 1,`) || !h.shows(`  "a": 2`) {
		t.Fatal("Pretty did not show indented JSON")
	}
	if !h.shows("1") || !h.shows("4") {
		t.Fatal("Pretty is missing line numbers")
	}
	h.click("Copy body")
	if got := h.D.Clipboard(); got != body {
		t.Fatalf("Copy body = %q, want full original body %q", got, body)
	}
	h.click(h.App.S.Response.ViewMode)
	h.click("Raw")
	if !h.shows(body) {
		t.Fatal("Raw did not show compact response")
	}
	headersTab := responseClickTab(h, h.App.S.Response.Headers)
	var foundName, foundValue bool
	for _, label := range h.D.Snapshot().Labels {
		if label.Bounds.Y >= headersTab.Y+headersTab.Height {
			foundName = foundName || label.Value == "X-Trace"
			foundValue = foundValue || label.Value == "trace-123"
		}
	}
	if !foundName || !foundValue {
		t.Fatal("Headers did not show name and value")
	}
	responseClickTab(h, h.App.S.Response.Body)
	if !h.shows(body) {
		t.Fatal("switching sections lost Raw selection")
	}
	h.click(h.App.S.Response.ViewMode)
	h.click("JSON")
	if !h.shows(`  "z": 1,`) {
		t.Fatal("switching back to Pretty did not show indentation")
	}
}

func TestResponseExamplePinsWithTheRequest(t *testing.T) {
	body := []byte(`{"ok":true}`)
	h := responseHarness(t, model.Response{StatusCode: 200, Status: "200 OK", Body: body, Size: int64(len(body))}, nil)
	labels := h.App.S.Response
	h.click(labels.More)
	h.click(labels.ExampleSave)
	tab := h.App.Active()
	if tab.Request.Example == nil || string(tab.Request.Example.Body) != string(body) || tab.Request.Example.StatusCode != 200 || !tab.Dirty {
		t.Fatalf("unsaved request did not keep the example: %#v dirty=%t", tab.Request.Example, tab.Dirty)
	}
	copied := tab.Request.Clone()
	copied.Example.Body[0] = 'X'
	if tab.Request.Example.Body[0] == 'X' {
		t.Fatal("cloning the request shared the example body")
	}
	responseClickTab(h, labels.Example)
	if !h.shows(`"ok": true`) {
		t.Fatal("example tab did not show the saved body")
	}
	responseClickTab(h, labels.Body)
	h.click(labels.More)
	h.click(labels.ExampleClear)
	if tab.Request.Example != nil {
		t.Fatal("second click did not remove the example")
	}

	col, err := h.Svc.Collections.Create("Examples")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := h.Svc.Collections.SaveRequest(col.ID, "", tab.Request.Clone())
	if err != nil {
		t.Fatal(err)
	}
	tab.Request, tab.CollectionID, tab.Dirty = saved, col.ID, false
	responsePaint(h)
	h.click(labels.More)
	h.click(labels.ExampleSave)
	if tab.Dirty || tab.Request.Example == nil || string(tab.Request.Example.Body) != string(body) {
		t.Fatalf("saved request did not persist the example: dirty=%t example=%#v", tab.Dirty, tab.Request.Example)
	}
	stored, ok := h.Svc.Collections.Get(col.ID)
	if !ok {
		t.Fatal("collection missing")
	}
	var found bool
	model.WalkRequests(stored.Items, func(r *model.Request) {
		if r.ID == tab.Request.ID && r.Example != nil && string(r.Example.Body) == string(body) {
			found = true
		}
	})
	if !found {
		t.Fatal("example was not stored with the request")
	}
}

func TestResponseJSONContextMenuFitsShortLabels(t *testing.T) {
	h := responseHarness(t, model.Response{StatusCode: 200, Status: "200 OK", Body: []byte(`{"value":"hello"}`)}, nil)
	settings := h.Svc.Settings.Get()
	settings.Language = string(i18n.Zh)
	h.App.ApplySettings(settings)
	responsePaint(h)
	for _, label := range h.D.Snapshot().Labels {
		if !strings.Contains(label.Value, `"hello"`) {
			continue
		}
		at := label.Bounds
		authMust(t, h.D.ClickButton(at.X+at.Width/2, at.Y+at.Height/2, gfx.PointerButtonSecondary))
		h.pump()
		row := titlebarPopupHit(t, h, h.App.S.Response.CopyJSONKey)
		const defaultWidth = 144
		if width := titlebarPopupPanelWidth(t, h, row.Layer); width >= defaultWidth || row.Bounds.Width >= defaultWidth-2*Space1 {
			t.Fatalf("context menu retained default width: panel=%g row=%g", width, row.Bounds.Width)
		}
		return
	}
	t.Fatal("response value was not rendered")
}

func TestResponseJSONContextMenuCopiesKeyValueObjectAndArray(t *testing.T) {
	body := []byte(`{"data":{"records":[{"constructionId":"c4ee","inspectStatus":"正常"},"array-entry"],"sibling":true}}`)
	h := responseHarness(t, model.Response{StatusCode: 200, Status: "200 OK", Body: body}, nil)
	labels := h.App.S.Response
	rightClick := func(substr string) {
		t.Helper()
		var at gfx.Rect
		for _, label := range h.D.Snapshot().Labels {
			if strings.Contains(label.Value, substr) {
				at = label.Bounds
				break
			}
		}
		if at.Width == 0 {
			t.Fatalf("no code line containing %q", substr)
		}
		if err := h.D.ClickButton(at.X+at.Width/2, at.Y+at.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.pump()
	}
	choose := func(item string) {
		t.Helper()
		if !h.shows(item) {
			t.Fatalf("menu missing %q; hits=%v", item, h.hitLabels())
		}
		h.click(item)
		h.pump()
	}
	rightClick(`"constructionId"`)
	snapshot := h.D.Snapshot()
	row := titlebarPopupHit(t, h, labels.CopyJSONKey)
	text := titlebarPopupText(t, h, row.Layer, labels.CopyJSONKey)
	if text.Bounds.X-row.Bounds.X < Space6 {
		t.Fatal("JSON context menu label did not leave space for its icon")
	}
	if !slices.ContainsFunc(snapshot.Primitives, func(p app.Primitive) bool {
		return p.Layer == row.Layer && p.Kind == app.TrianglePrimitive &&
			p.Points[0].X > row.Bounds.X && p.Points[0].X < text.Bounds.X &&
			p.Points[0].Y > row.Bounds.Y && p.Points[0].Y < row.Bounds.Bottom()
	}) {
		t.Fatal("JSON context menu did not draw a leading icon")
	}
	choose(labels.CopyJSONKey)
	if h.D.Clipboard() != "constructionId" {
		t.Fatalf("key clipboard = %q", h.D.Clipboard())
	}
	selected := responseCodeSelection(h)
	if selected != `"constructionId"` {
		t.Fatalf("copied key was not selected, selection = %q", selected)
	}
	rightClick(`"constructionId"`)
	choose(labels.CopyJSONValue)
	if h.D.Clipboard() != "c4ee" {
		t.Fatalf("value clipboard = %q", h.D.Clipboard())
	}
	rightClick(`"constructionId"`)
	choose(labels.CopyJSONObject)
	if !strings.Contains(h.D.Clipboard(), `"inspectStatus"`) || strings.Contains(h.D.Clipboard(), `"records"`) || !strings.HasPrefix(h.D.Clipboard(), "{") || !strings.Contains(h.D.Clipboard(), "\n}") {
		t.Fatalf("object clipboard = %q", h.D.Clipboard())
	}
	rightClick(`"records"`)
	choose(labels.CopyJSONArray)
	if !strings.HasPrefix(strings.TrimSpace(h.D.Clipboard()), "[") || !strings.Contains(h.D.Clipboard(), "c4ee") {
		t.Fatalf("array clipboard = %q", h.D.Clipboard())
	}
	rightClick(`"constructionId"`)
	choose(labels.CopyJSONAll)
	if !strings.Contains(h.D.Clipboard(), `"data"`) || !strings.Contains(h.D.Clipboard(), `"constructionId"`) || !strings.Contains(h.D.Clipboard(), `"records"`) {
		t.Fatalf("full clipboard = %q", h.D.Clipboard())
	}
	rightClick(`"constructionId"`)
	choose(labels.FoldJSONObject)
	if h.shows(`"constructionId"`) {
		t.Fatal("collapsing the current object left its fields visible")
	}
	var marker gfx.Rect
	for _, hit := range h.D.Snapshot().Hits {
		if strings.Contains(hit.Label, "Expand") && strings.Contains(hit.Label, "line 4") {
			marker = hit.Bounds
			break
		}
	}
	if marker.Width == 0 {
		t.Fatal("folded object marker is not visible")
	}
	var brace gfx.Rect
	for _, label := range h.D.Snapshot().Labels {
		if strings.TrimSpace(label.Value) == "{" && abs32(label.Bounds.Y-marker.Y) < 4 {
			brace = label.Bounds
		}
	}
	if brace.Width == 0 {
		t.Fatal("folded object header is not visible")
	}
	// the line label includes the indent; the brace itself is at the right edge.
	if err := h.D.ClickButton(brace.X+brace.Width-4, brace.Y+brace.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.pump()
	choose(labels.UnfoldJSONObject)
	if !h.shows(`"constructionId"`) {
		t.Fatal("expanding the current object did not restore its fields")
	}
	rightClick(`"array-entry"`)
	choose(labels.FoldJSONArray)
	if h.shows(`"array-entry"`) || h.shows(`"constructionId"`) || !h.shows(`"sibling"`) {
		t.Fatal("collapsing the current array should hide its entries and keep sibling fields visible")
	}
	rightClick(`"records"`)
	choose(labels.UnfoldJSONArray)
	if !h.shows(`"array-entry"`) || !h.shows(`"constructionId"`) {
		t.Fatal("expanding the current array did not restore its entries")
	}
}

func responseCodeSelection(h *harness) string {
	view := h.App.response.views[h.App.Active().ID]
	editor := view.code.editor
	if editor == nil {
		return ""
	}
	sel := editor.Selection()
	start, end := editor.ByteOffset(sel.Start), editor.ByteOffset(sel.End)
	if start > end {
		start, end = end, start
	}
	value := view.code.snapshot.Value
	if start < 0 || end > len(value) || start > end {
		return ""
	}
	return value[start:end]
}

func TestResponseJSONToolsAndCopyFeedback(t *testing.T) {
	const original = `{ "n": 9007199254740993, "text": "a  b" }`
	h := responseHarness(t, model.Response{Body: []byte(original)}, nil)
	labels := h.App.S.Response
	h.click(labels.More)
	h.click(labels.CompactJSON)
	if !h.shows(`{"n":9007199254740993,"text":"a  b"}`) {
		t.Fatal("compact view changed JSON tokens or left whitespace between them")
	}
	h.click(labels.FormatJSON)
	if !h.shows(`  "n": 9007199254740993,`) {
		t.Fatal("format action did not restore indentation")
	}
	h.click(labels.Copy)
	if h.D.Clipboard() != original || !h.shows(labels.Netlog.Copied) {
		t.Fatal("copy did not preserve the received body or confirm success")
	}
}

func TestResponseSortKeysTogglePreservesRawAndCopy(t *testing.T) {
	body := `{"z":[{"z":2,"a":1},{"z":4,"a":3}],"a":{"z":6,"a":5}}`
	want := "{\n    \"a\": {\n        \"a\": 5,\n        \"z\": 6\n    },\n    \"z\": [\n        {\n            \"a\": 1,\n            \"z\": 2\n        },\n        {\n            \"a\": 3,\n            \"z\": 4\n        }\n    ]\n}"
	h := responseHarness(t, model.Response{Body: []byte(body)}, nil)
	v := h.App.response.views[h.App.Active().ID]
	pretty, raw := v.pretty, v.raw
	if v.sortKeys || v.sortedReady {
		t.Fatal("sorting should be off and lazy by default")
	}
	h.click(h.App.S.Response.SortKeys)
	if !v.sortKeys || v.code.snapshot.Value != want || !reflect.DeepEqual(v.code.tokens, format.TokenizeJSON(want)) {
		t.Fatalf("sorted display or highlighting is incorrect: %q", v.code.snapshot.Value)
	}
	if v.pretty != pretty || v.raw != raw || string(h.App.Active().Response.Body) != body {
		t.Fatal("sorting changed Pretty, Raw or the received body")
	}
	h.click(h.App.S.Response.Copy)
	if got := h.D.Clipboard(); got != body {
		t.Fatalf("sorted view copied %q, want original %q", got, body)
	}
	cachedTokens := &v.sortedTokens[0][0]
	responsePaint(h)
	h.click(h.App.S.Response.ViewMode)
	h.click(h.App.S.Response.Raw)
	if v.code.snapshot.Value != raw {
		t.Fatal("sorting affected Raw view")
	}
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == h.App.S.Response.SortKeys {
			t.Fatal("Raw view should not offer JSON sorting")
		}
	}
	h.click(h.App.S.Response.Copy)
	if h.D.Clipboard() != body {
		t.Fatal("Raw view did not copy the original body")
	}
	h.click(h.App.S.Response.ViewMode)
	h.click("JSON")
	if v.code.snapshot.Value != want || &v.sortedTokens[0][0] != cachedTokens {
		t.Fatal("returning to Pretty did not reuse sorted text and tokens")
	}
	h.click(h.App.S.Response.SortKeys)
	if v.sortKeys || v.code.snapshot.Value != pretty {
		t.Fatal("turning sorting off did not restore original key order")
	}
	h.click(h.App.S.Response.SortKeys)
	if &v.sortedTokens[0][0] != cachedTokens {
		t.Fatal("enabling sorting again retokenized the immutable response")
	}
	h.click(h.App.S.Response.ViewMode)
	h.click(h.App.S.Response.BodyHex)
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == h.App.S.Response.SortKeys {
			t.Fatal("Hex view should not offer JSON sorting")
		}
	}
}

func TestResponseSortKeysUpdatesSearchAndClearsFolds(t *testing.T) {
	h := responseHarness(t, model.Response{Body: []byte(`{"z":{"value":1},"a":{"value":2}}`)}, nil)
	v := h.App.response.views[h.App.Active().ID]
	h.click(h.App.S.Response.Search)
	h.typeInto(h.App.S.Response.SearchHint, `"a": {`)
	originalOffset := v.matches[0].Start
	v.code.structure.toggleAll()
	if !v.code.structure.hasCollapsed() {
		t.Fatal("fixture did not collapse JSON containers")
	}
	h.click(h.App.S.Response.SortKeys)
	wantOffset := strings.Index(v.sorted, v.query)
	if len(v.matches) != 1 || v.matches[0].Start != wantOffset || wantOffset == originalOffset || v.searchBody != v.sorted {
		t.Fatal("search retained offsets from the unsorted body")
	}
	if v.code.structure.source != v.sorted || v.code.structure.hasCollapsed() {
		t.Fatal("sorting retained old fold regions or collapsed state")
	}
	if v.code.selectedText() != v.query {
		t.Fatal("search did not select the match in the currently displayed text")
	}
	v.code.structure.toggleAll()
	h.click(h.App.S.Response.SortKeys)
	if v.code.structure.hasCollapsed() || v.matches[0].Start != originalOffset || v.searchBody != v.pretty {
		t.Fatal("restoring Pretty retained sorted folds or search offsets")
	}
	// Even when sorting leaves the text unchanged, old folds must be discarded.
	h.App.Active().Response = &model.Response{Body: []byte(`{"a":{"a":1,"z":2},"z":3}`)}
	responsePaint(h)
	v.code.structure.toggleAll()
	h.click(h.App.S.Response.SortKeys)
	if v.code.structure.hasCollapsed() {
		t.Fatal("sorting already ordered keys retained old collapsed state")
	}
}

func TestResponseJSONIndentSettingUpdatesExistingResponse(t *testing.T) {
	const original = `{"z":{"b":2,"a":1}}`
	h := responseHarness(t, model.Response{Body: []byte(original)}, nil)
	response := h.App.Active().Response
	view := h.App.response.views[h.App.Active().ID]
	if !strings.Contains(view.pretty, "\n        \"b\": 2,") {
		t.Fatal("default indentation is not four spaces per level")
	}
	h.click(h.App.S.Settings.Title)
	h.click(h.App.S.Settings.Appearance)
	settingsAssertSelected(t, h, fmt.Sprintf(h.App.S.Settings.JSONIndentSpaces, 4))
	h.click(fmt.Sprintf(h.App.S.Settings.JSONIndentSpaces, 2))
	if got := h.Svc.Settings.Get().JSONIndent; got != 2 {
		t.Fatalf("saved indent = %d, want 2", got)
	}
	settingsAssertSelected(t, h, fmt.Sprintf(h.App.S.Settings.JSONIndentSpaces, 2))
	h.click(h.App.S.Shell.APIs)
	if h.App.Active().Response != response || !strings.Contains(view.pretty, "\n    \"b\": 2,") {
		t.Fatal("existing response did not pick up two-space indentation")
	}
	h.click(h.App.S.Response.SortKeys)
	if !strings.Contains(view.sorted, "\n    \"a\": 1,") {
		t.Fatal("sorted response did not use two-space indentation")
	}
	h.click(h.App.S.Response.Copy)
	if h.D.Clipboard() != original {
		t.Fatal("indent setting altered the original response")
	}
}

func TestResponseSortKeysCacheResetsForNewResponse(t *testing.T) {
	var v responseView
	r := &model.Response{Body: []byte(`{"z":1,"a":2}`)}
	v.prepare(r, responseDisplayLimit, 2)
	v.sortKeys = true
	first, tokens, _ := v.displayedBody()
	// Same-pointer repaint must reuse the prepared immutable body and tokens.
	r.Body = []byte(`{"changed":true}`)
	v.prepare(r, responseDisplayLimit, 2)
	got, cachedTokens, _ := v.displayedBody()
	if got != first || &cachedTokens[0][0] != &tokens[0][0] {
		t.Fatal("same response pointer invalidated sorting cache")
	}
	v.prepare(&model.Response{Body: []byte(`{"y":3,"b":4}`)}, responseDisplayLimit, 2)
	if v.sortedReady || v.sorted != "" || v.sortedTokens != nil {
		t.Fatal("new response retained sorted cache")
	}
	got, _, _ = v.displayedBody()
	if got != "{\n  \"b\": 4,\n  \"y\": 3\n}" {
		t.Fatalf("new response sorting = %q", got)
	}
	v.prepare(&model.Response{Body: []byte("plain")}, responseDisplayLimit, 2)
	got, _, _ = v.displayedBody()
	if got != "plain" || v.sortedReady {
		t.Fatal("sorting should not process non-JSON bodies")
	}
	v.prepare(&model.Response{Body: []byte(`{"unfinished":`), Headers: []model.KV{{Key: "Content-Type", Value: "application/json"}}}, responseDisplayLimit, 2)
	got, _, _ = v.displayedBody()
	if got != v.pretty || !v.sortedReady {
		t.Fatal("invalid JSON should cache the original display fallback")
	}
}

func TestResponseSortKeysSizeLimitAndTooltip(t *testing.T) {
	for _, extra := range []int{0, 1} {
		t.Run(fmt.Sprintf("limit+%d", extra), func(t *testing.T) {
			body := `{"z":1,"a":2}`
			body += strings.Repeat(" ", responseSortLimit-len(body)+extra)
			h := responseHarness(t, model.Response{Body: []byte(body)}, nil)
			v := h.App.response.views[h.App.Active().ID]
			var sortHit gfx.Hit
			for _, hit := range h.D.Snapshot().Hits {
				if hit.Label == h.App.S.Response.SortKeys {
					sortHit = hit
					break
				}
			}
			if sortHit.ID.IsZero() || sortHit.Disabled != (extra > 0) {
				t.Fatalf("sort button disabled = %v at %d bytes", sortHit.Disabled, len(body))
			}
			if extra > 0 {
				if sortHit.Hint != h.App.S.Response.SortKeysLimit {
					t.Fatal("large response is missing its sorting limit tooltip")
				}
				b := sortHit.Bounds
				if err := h.D.Move(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
					t.Fatal(err)
				}
				if err := h.D.Advance(time.Second); err != nil {
					t.Fatal(err)
				}
				var tooltipLines []string
				for _, label := range h.D.Snapshot().Labels {
					if label.Layer == ui.TooltipLayer {
						tooltipLines = append(tooltipLines, label.Value)
					}
				}
				if strings.Join(tooltipLines, " ") != h.App.S.Response.SortKeysLimit {
					t.Fatalf("disabled sort button tooltip = %q", tooltipLines)
				}
			}
			h.click(h.App.S.Response.SortKeys)
			if extra == 0 {
				if !v.sortedReady || v.code.snapshot.Value != "{\n    \"a\": 2,\n    \"z\": 1\n}" {
					t.Fatal("body at exactly 500 KiB should sort")
				}
			} else {
				if v.sortKeys || v.sortedReady || v.code.snapshot.Value != v.pretty {
					t.Fatal("disabled button sorted an oversized body")
				}
				v.sortKeys = true // A preference retained from a smaller response.
				responsePaint(h)
				if v.sortedReady || v.code.snapshot.Value != v.pretty {
					t.Fatal("retained sorting preference bypassed the size limit")
				}
			}
			h.click(h.App.S.Response.Copy)
			if h.D.Clipboard() != body || string(h.App.Active().Response.Body) != body {
				t.Fatal("size limit or sorting changed the original body or clipboard")
			}
		})
	}
}

func TestResponseSearchCountsStepsWrapsAndReveals(t *testing.T) {
	body := "first needle\n" + strings.Repeat("filler\n", 200) + "last needle"
	h := responseHarness(t, model.Response{Body: []byte(body)}, nil)
	code := collectionLayoutHit(t, h, h.App.S.Response.CodeBody).Bounds
	h.click(h.App.S.Response.Search)
	field := requestField(h, h.App.S.Response.SearchHint, 0).Bounds
	if opened := collectionLayoutHit(t, h, h.App.S.Response.CodeBody).Bounds; opened != code || field.X <= code.X || field.Y < code.Y {
		t.Fatalf("search should float over the right of the editor: field=%+v, editor=%+v, opened=%+v", field, code, opened)
	}
	h.typeInto(h.App.S.Response.SearchHint, "needle")
	v := h.App.response.views[h.App.Active().ID]
	if len(v.matches) != 2 || !h.shows("1 / 2") {
		t.Fatalf("search count = %d; labels = %v", len(v.matches), h.D.Snapshot().Labels)
	}
	h.click(h.App.S.Response.NextMatch)
	responsePaint(h)
	if v.match != 1 || !h.shows("2 / 2") || !h.shows("last needle") || v.code.view.ScrollY() <= 0 {
		t.Fatal("Next did not select and reveal the last match")
	}
	h.click(h.App.S.Response.NextMatch)
	if v.match != 0 || !h.shows("first needle") {
		t.Fatal("Next did not wrap to first match")
	}
	h.click(h.App.S.Response.PreviousMatch)
	if v.match != 1 {
		t.Fatal("Previous did not wrap to last match")
	}
	h.click(h.App.S.Response.CloseSearch)
	h.click(h.App.S.Response.CodeBody)
	if _, err := h.D.ShortcutChord(ui.Primary, 'f'); err != nil {
		t.Fatal(err)
	}
	if !v.find || !h.shows("2 / 2") {
		t.Fatal("Ctrl+F in body did not reopen find")
	}
}

func TestResponseFloatingSearchOptions(t *testing.T) {
	h := responseHarness(t, model.Response{Body: []byte("cat Cat catalog dog2 dog3")}, nil)
	labels := h.App.S.Response
	h.click(labels.Search)
	requestType(h, labels.SearchHint, "cat", true)
	if !h.shows("1 / 3") {
		t.Fatal("case-insensitive search did not match all three occurrences")
	}
	h.click(h.App.S.P3.EditorCase)
	if !h.shows("1 / 2") {
		t.Fatal("case-sensitive search did not exclude the uppercase occurrence")
	}
	h.click(h.App.S.P3.EditorWord)
	if !h.shows("1 / 1") {
		t.Fatal("whole-word search did not exclude the longer word")
	}
	h.click(labels.SearchRegex)
	requestType(h, labels.SearchHint, `dog\d`, true)
	if !h.shows("1 / 2") {
		t.Fatal("regular expression did not match both words")
	}
	requestType(h, labels.SearchHint, "[", true)
	if !h.shows(labels.InvalidSearchRegex) {
		t.Fatal("invalid regex was not reported")
	}
}

func TestResponseSizeHoverShowsGzipSavings(t *testing.T) {
	h := responseHarness(t, model.Response{StatusCode: 200, Size: 400,
		HTTPSize: &model.HTTPSize{ResponseHeaders: 70, RequestHeaders: 110, GzipBody: 100}}, nil)
	labels := h.App.S.Response
	bounds := collectionLayoutHit(t, h, labels.Size).Bounds
	authMust(t, h.D.Move(bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2))
	authMust(t, h.D.Advance(250*time.Millisecond))
	for _, text := range []string{labels.GzipBodySize, labels.DecodedBodySize, labels.GzipRate, labels.GzipSaved,
		"100 B", "400 B", "300 B", "75.0%", "0 B"} {
		if !h.shows(text) {
			t.Errorf("gzip size popup missing %q", text)
		}
	}
}

func TestResponseSummaryHoverShowsDetails(t *testing.T) {
	h := responseHarness(t, model.Response{
		StatusCode: 200, Status: "200 OK",
		Duration: 125 * time.Millisecond,
		Timeline: []model.Phase{{Kind: model.PhaseDNS, Duration: 5 * time.Millisecond}},
		Headers:  []model.KV{{Key: "X-Test", Value: "abc"}},
		Body:     []byte("hello"), Size: 20, Truncated: true,
		Proto:    "HTTP/2.0",
		HTTPSize: &model.HTTPSize{ResponseHeaders: 13, RequestHeaders: 129, RequestBody: 8},
		Conn: model.ConnFacts{
			LocalAddr: "127.0.0.1:54321", RemoteAddr: "192.0.2.1:443", TLSVersion: "TLS 1.3",
			TLSCipher: "TLS_AES_128_GCM_SHA256", CertCN: "example.test", CertIssuer: "Test CA",
			CertNotAfter: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC),
		},
	}, nil)
	labels := h.App.S.Response
	hover := func(label string) {
		b := collectionLayoutHit(t, h, label).Bounds
		authMust(t, h.D.Move(b.X+b.Width/2, b.Y+b.Height/2))
		authMust(t, h.D.Advance(250*time.Millisecond))
	}
	hover("200 OK")
	for _, label := range []string{labels.OtherStatusCodes, "The request succeeded.", "The requested resource was not found."} {
		if !h.shows(label) {
			t.Errorf("status hover missing %q", label)
		}
	}
	var descBounds gfx.Rect
	for _, label := range h.D.Snapshot().Labels {
		if label.Value == "The request succeeded." {
			descBounds = label.Bounds
			break
		}
	}
	if descBounds.Width == 0 || descBounds.Width >= Space6*12 {
		t.Fatalf("unexpected English status hover width: %+v", descBounds)
	}
	zh := responseHarness(t, model.Response{StatusCode: 200, Status: "200 OK"}, nil)
	zh.App.S = i18n.For(i18n.Zh)
	responsePaint(zh)
	zhBadge := collectionLayoutHit(t, zh, "200 OK").Bounds
	authMust(t, zh.D.Move(zhBadge.X+zhBadge.Width/2, zhBadge.Y+zhBadge.Height/2))
	authMust(t, zh.D.Advance(250*time.Millisecond))
	var zhDescBounds gfx.Rect
	for _, label := range zh.D.Snapshot().Labels {
		if label.Value == i18n.HTTPStatusDescription(i18n.Zh, 200) {
			zhDescBounds = label.Bounds
			break
		}
	}
	if zhDescBounds.Width == 0 || zhDescBounds.Width >= Space6*9 {
		t.Fatalf("expected compact Chinese status hover width, got %+v", zhDescBounds)
	}
	hover(labels.Duration)
	if h.shows(labels.OtherStatusCodes) {
		t.Fatal("status popup stayed open after moving to duration")
	}
	if !h.shows(labels.PhaseDNS) || !h.shows("5.0ms") {
		t.Fatal("duration hover did not show phase breakdown")
	}
	var nameRight, valueLeft float32
	for _, label := range h.D.Snapshot().Labels {
		switch label.Value {
		case labels.PhaseDNS:
			nameRight = label.Bounds.X + label.Bounds.Width
		case "5.0ms":
			valueLeft = label.Bounds.X
		}
	}
	minBarSpan := responseDurationBarWidth + 2*Space2
	if gap := valueLeft - nameRight; nameRight == 0 || valueLeft == 0 || gap < minBarSpan-2 || gap > minBarSpan+Space3 {
		t.Fatalf("unexpected spacing for duration waterfall bar: %v (want around %v)", gap, minBarSpan)
	}
	var hasPhaseBar bool
	phaseColor := h.App.phaseColor(model.PhaseDNS)
	for _, p := range h.D.Snapshot().Primitives {
		if p.Color == phaseColor && p.Bounds.X >= nameRight && p.Bounds.X+p.Bounds.Width <= valueLeft+1 &&
			p.Bounds.Height == responseDurationBarHeight {
			hasPhaseBar = true
			break
		}
	}
	if !hasPhaseBar {
		t.Fatal("duration hover did not draw a phase waterfall bar between label and value")
	}
	hover(labels.Size)
	for _, label := range []string{labels.HeaderSizeEstimate, labels.BodySize, labels.KeptBody,
		labels.RequestHeaderSize, labels.RequestBodySize, "13 B", "5 B", "129 B", "8 B"} {
		if !h.shows(label) {
			t.Errorf("size hover missing %q", label)
		}
	}
	var reqHeaderRight, reqHeaderValueLeft float32
	for _, label := range h.D.Snapshot().Labels {
		switch label.Value {
		case labels.RequestHeaderSize:
			reqHeaderRight = label.Bounds.X + label.Bounds.Width
		case "129 B":
			reqHeaderValueLeft = label.Bounds.X
		}
	}
	if gap := reqHeaderValueLeft - reqHeaderRight; reqHeaderRight == 0 || reqHeaderValueLeft == 0 || gap < Space2 || gap > Space4+Space1 {
		t.Fatalf("expected compact English size hover spacing, got %v", gap)
	}
	zhSize := responseHarness(t, model.Response{
		StatusCode: 200, Status: "200 OK", Body: []byte("hello"), Size: 173,
		HTTPSize: &model.HTTPSize{ResponseHeaders: 718, RequestHeaders: 699, RequestBody: 88},
	}, nil)
	zhSize.App.S = i18n.For(i18n.Zh)
	responsePaint(zhSize)
	zhSizeHit := collectionLayoutHit(t, zhSize, zhSize.App.S.Response.Size).Bounds
	authMust(t, zhSize.D.Move(zhSizeHit.X+zhSizeHit.Width/2, zhSizeHit.Y+zhSizeHit.Height/2))
	authMust(t, zhSize.D.Advance(250*time.Millisecond))
	var zhLabelRight, zhValueLeft float32
	for _, label := range zhSize.D.Snapshot().Labels {
		switch label.Value {
		case zhSize.App.S.Response.HeaderSizeEstimate:
			zhLabelRight = label.Bounds.X + label.Bounds.Width
		case "718 B":
			zhValueLeft = label.Bounds.X
		}
	}
	if gap := zhValueLeft - zhLabelRight; zhLabelRight == 0 || zhValueLeft == 0 || gap < Space2 || gap > Space4+Space1 {
		t.Fatalf("expected compact Chinese size hover spacing, got %v", gap)
	}
	zhTiming := responseHarness(t, model.Response{
		StatusCode: 200, Status: "200 OK", Duration: 1710 * time.Millisecond,
		Timeline: []model.Phase{
			{Kind: model.PhaseDNS, Start: 0, Duration: 32 * time.Millisecond},
			{Kind: model.PhaseConnect, Start: 32 * time.Millisecond, Duration: 21100 * time.Microsecond},
			{Kind: model.PhaseTLS, Start: 53100 * time.Microsecond, Duration: 27900 * time.Microsecond},
			{Kind: model.PhaseSend, Start: 81 * time.Millisecond, Duration: 0},
			{Kind: model.PhaseWait, Start: 81 * time.Millisecond, Duration: 1629 * time.Millisecond},
			{Kind: model.PhaseDownload, Start: 1710 * time.Millisecond, Duration: 0},
		},
	}, nil)
	zhTiming.App.S = i18n.For(i18n.Zh)
	responsePaint(zhTiming)
	zhDurHit := collectionLayoutHit(t, zhTiming, zhTiming.App.S.Response.Duration).Bounds
	authMust(t, zhTiming.D.Move(zhDurHit.X+zhDurHit.Width/2, zhDurHit.Y+zhDurHit.Height/2))
	authMust(t, zhTiming.D.Advance(250*time.Millisecond))
	var dnsLabel, waitValue, dnsValue, zeroValue gfx.Rect
	for _, label := range zhTiming.D.Snapshot().Labels {
		switch label.Value {
		case zhTiming.App.S.Response.PhaseDNS:
			dnsLabel = label.Bounds
		case "32.0ms":
			dnsValue = label.Bounds
		case "1.63s":
			waitValue = label.Bounds
		case "0ms":
			zeroValue = label.Bounds
		}
	}
	if dnsLabel.Width == 0 || dnsValue.Width == 0 || waitValue.Width == 0 || zeroValue.Width == 0 {
		t.Fatalf("Chinese timing hover missing expected labels: dns=%+v dnsVal=%+v waitVal=%+v zeroVal=%+v", dnsLabel, dnsValue, waitValue, zeroValue)
	}
	if !(dnsValue.X < waitValue.X && waitValue.X < zeroValue.X) {
		t.Fatalf("shorter duration values are not right-aligned: dns=%+v wait=%+v zero=%+v", dnsValue, waitValue, zeroValue)
	}
	var dnsBar, waitBar gfx.Rect
	for _, p := range zhTiming.D.Snapshot().Primitives {
		if p.Bounds.Height != responseDurationBarHeight {
			continue
		}
		if p.Color == zhTiming.App.phaseColor(model.PhaseDNS) {
			dnsBar = p.Bounds
		}
		if p.Color == zhTiming.App.phaseColor(model.PhaseWait) {
			waitBar = p.Bounds
		}
	}
	if dnsBar.Width == 0 || waitBar.Width == 0 || waitBar.X <= dnsBar.X || waitBar.Width <= dnsBar.Width {
		t.Fatalf("unexpected waterfall bars in timing hover: dns=%+v wait=%+v", dnsBar, waitBar)
	}
	if rowWidth := (dnsValue.X + dnsValue.Width) - dnsLabel.X; rowWidth >= Space6*10 {
		t.Fatalf("Chinese timing hover row too wide: %v", rowWidth)
	}
	if h.shows(labels.PhaseDNS) {
		t.Fatal("duration popup stayed open after moving to size")
	}
	network := collectionLayoutHit(t, h, labels.ConnOverview).Bounds
	download := collectionLayoutHit(t, h, labels.Download).Bounds
	if edge := network.X + network.Width; edge < download.X || edge > download.X+download.Width+Space1 {
		t.Fatalf("network icon is not aligned with the right edge: network=%+v download=%+v", network, download)
	}
	hover(labels.ConnOverview)
	for _, value := range []string{"HTTP/2.0", "127.0.0.1:54321", "192.0.2.1:443", "TLS 1.3", "TLS_AES_128_GCM_SHA256", "example.test", "Test CA", "2027-01-02 03:04:05 UTC"} {
		if !h.shows(value) {
			t.Errorf("network hover missing %q", value)
		}
	}
	if h.shows(labels.HeaderSizeEstimate) {
		t.Fatal("size popup stayed open after moving to network")
	}
}

func TestResponseCookiesAndTimelineFixtures(t *testing.T) {
	h := responseHarness(t, model.Response{
		Duration: 125 * time.Millisecond,
		Cookies:  []model.Cookie{{Name: "session_id", Value: "abc123", Domain: "example.test", Path: "/api", Expires: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC), HTTPOnly: true, Secure: true}},
		Timeline: []model.Phase{{Kind: model.PhaseDNS, Duration: 5 * time.Millisecond}, {Kind: model.PhaseWait, Start: 5 * time.Millisecond, Duration: 120 * time.Millisecond}},
	}, nil)
	responseClickTab(h, h.App.S.Response.Cookies)
	for _, value := range []string{"session_id", "abc123", "example.test", "/api", "2027-01-02T03:04:05Z", "HttpOnly", "Secure", "Yes"} {
		if !h.shows(value) {
			t.Errorf("Cookie tab missing %q", value)
		}
	}
	responseClickTab(h, h.App.S.Response.Timeline)
	for _, value := range []string{"DNS lookup", "5.0ms", "Wait for response", "120.0ms", "125 ms"} {
		if !h.shows(value) {
			t.Errorf("Timeline missing %q", value)
		}
	}
	phases := h.App.Active().Response.Timeline
	_, shares := phaseGeometry(phases, timelineSpan(phases, 125*time.Millisecond))
	if shares[1]/shares[0] != 24 {
		t.Fatalf("bar shares are not proportional: %v", shares)
	}
}

func TestResponseCookiesAndTimelineEmpty(t *testing.T) {
	h := responseHarness(t, model.Response{}, nil)
	responseClickTab(h, h.App.S.Response.Cookies)
	if !h.shows(h.App.S.Response.NoCookies) {
		t.Fatal("missing cookie empty state")
	}
	responseClickTab(h, h.App.S.Response.Timeline)
	if !h.shows(h.App.S.Response.NoTimeline) {
		t.Fatal("missing timeline empty state")
	}
}

func TestResponseHTMLSourceAndBase64(t *testing.T) {
	body := []byte(`<h1>Hello &amp; welcome</h1><p>Visible <b>text</b></p><script>secret()</script>`)
	h := responseHarness(t, model.Response{Headers: []model.KV{{Key: "Content-Type", Value: "text/html; charset=utf-8"}}, Body: body}, nil)
	if h.App.response.views[h.App.Active().ID].mode != responseHTML || !h.shows("<h1>") || !h.shows("secret()") {
		t.Fatal("HTML response did not open as HTML source")
	}
	h.click(h.App.S.Response.ViewMode)
	h.click(h.App.S.Response.BodyBase64)
	if !h.shows(format.Base64Text(body)[:16]) || h.shows("<h1>") {
		t.Fatal("Base64 view did not replace the HTML source")
	}
}

func TestResponseErrorAfterSend(t *testing.T) {
	h := responseHarness(t, model.Response{}, errors.New("connection refused"))
	if !h.shows(h.App.S.Response.ErrorTitle) || !h.shows("connection refused") {
		t.Fatal("error title and transport error must be visible")
	}
	for _, label := range h.D.Snapshot().Labels {
		if label.Value == "connection refused" && label.Color != h.App.theme.Danger {
			t.Fatal("transport error must use the theme danger color")
		}
	}
}

func TestResponseCanceledIsNeutralAndLocalized(t *testing.T) {
	for _, language := range []i18n.Lang{i18n.Zh, i18n.En} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(string(language)+"/"+theme, func(t *testing.T) {
				svc := fake.New()
				svc.Requests.(*fake.Requests).Fn = func(ctx context.Context, _ model.Request) (model.Response, error) {
					<-ctx.Done()
					return model.Response{}, ctx.Err()
				}
				h := newHarness(t, svc)
				h.App.ApplySettings(model.Settings{Language: string(language), Theme: theme})
				h.App.Active().Request.URL = "https://example.test/response"
				responsePaint(h)
				h.click(h.App.S.Request.Send)
				if !h.shows(h.App.S.Response.Sending) {
					t.Fatal("request did not enter Sending")
				}
				h.click(h.App.S.Common.Cancel)
				responsePaint(h)
				tab := h.App.Active()
				if tab.Sending || tab.Err != context.Canceled.Error() {
					t.Fatal("cancel should preserve the shell's context.Canceled error")
				}
				if !h.shows(h.App.S.Response.Canceled) || h.shows(h.App.S.Response.ErrorTitle) || h.shows(context.Canceled.Error()) {
					t.Fatal("cancel was not rendered as a localized neutral state")
				}
				if language == i18n.Zh && h.App.S.Response.Canceled != "请求已取消" {
					t.Fatal("incorrect Chinese cancel message")
				}
				for _, label := range h.D.Snapshot().Labels {
					if label.Value == h.App.S.Response.Canceled && label.Color != h.App.theme.MutedForeground {
						t.Fatal("cancellation must use the theme's neutral foreground")
					}
				}
				// A stale response or error must not cover the cancel message.
				tab.Response = &model.Response{Status: "200 OK", Body: []byte("stale body")}
				responsePaint(h)
				if !h.shows(h.App.S.Response.Canceled) || h.shows("stale body") {
					t.Fatal("stale response covered the cancellation state")
				}
				// Sending has priority over the stored cancellation error.
				tab.Sending = true
				responsePaint(h)
				if !h.shows(h.App.S.Response.Sending) || h.shows(h.App.S.Response.Canceled) {
					t.Fatal("cancellation incorrectly took priority over Sending")
				}
				tab.Sending = false
			})
		}
	}
}

func TestResponseEmptyAndSending(t *testing.T) {
	svc := fake.New()
	gate := make(chan struct{})
	svc.Requests.(*fake.Requests).Fn = func(ctx context.Context, _ model.Request) (model.Response, error) {
		select {
		case <-gate:
			return model.Response{}, nil
		case <-ctx.Done():
			return model.Response{}, ctx.Err()
		}
	}
	h := newHarness(t, svc)
	defer close(gate)
	h.pump()
	shortcut := "Ctrl+Enter"
	if h.App.Platform == "darwin" {
		shortcut = "⌘+Enter"
	}
	if !(h.shows(h.App.S.Response.EmptyTitle) && h.shows(h.App.S.Response.EmptyHint) && h.shows(shortcut)) {
		t.Fatal("missing empty hint in default language")
	}
	h.click(h.App.S.Request.Send)
	if !h.shows(h.App.S.Response.Sending) {
		t.Fatal("missing sending text")
	}
	h.click(h.App.S.Common.Cancel)
}

func TestResponsePrettyCacheAcrossPaintsAndTabs(t *testing.T) {
	h := responseHarness(t, model.Response{Status: "200 OK", Body: []byte(`{"cached":true}`)}, nil)
	first := h.App.Active()
	v := h.App.response.views[first.ID]
	pretty := v.pretty
	// The shell treats installed responses as immutable. Deliberately mutate
	// this fixture to detect any formatting of the same pointer on repaint.
	first.Response.Body = []byte(`{"changed":true}`)
	responsePaint(h)
	responseClickTab(h, h.App.S.Response.Headers)
	responseClickTab(h, h.App.S.Response.Body)
	h.App.NewTab().Response = &model.Response{Body: []byte(`{"second":true}`)}
	responsePaint(h)
	h.App.active = 0
	responsePaint(h)
	if v.pretty != pretty || !h.shows(`  "cached": true`) {
		t.Fatal("same response was formatted again")
	}
	first.Response = &model.Response{Body: []byte(`{"fresh":true}`)}
	responsePaint(h)
	if !h.shows(`  "fresh": true`) {
		t.Fatal("new response did not invalidate pretty cache")
	}
}

func TestResponsePlainInvalidJSONAndSniffedJSON(t *testing.T) {
	for _, tt := range []struct {
		name, contentType, body, want string
	}{
		{"plain", "text/plain", "hello", "hello"},
		{"invalid JSON", "application/json", `{"unfinished":`, `{"unfinished":`},
		{"sniff JSON", "text/plain", `{"ok":true}`, `  "ok": true`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := responseHarness(t, model.Response{Body: []byte(tt.body), Headers: []model.KV{{Key: "Content-Type", Value: tt.contentType}}}, nil)
			if !h.shows(tt.want) {
				t.Fatalf("body did not show %q", tt.want)
			}
		})
	}
}

func TestResponseBinaryDisplayLimit(t *testing.T) {
	for _, body := range []string{"a\x00\xff中tail", strings.Repeat("\x00\xff\x80", 20), "中文tail"} {
		for _, limit := range []int{1, 4, len(body)} {
			var v responseView
			v.prepare(&model.Response{Body: []byte(body)}, limit, 2)
			if len(v.raw) > limit || strings.ContainsRune(v.raw, 0) || !utf8.ValidString(v.raw) {
				t.Fatalf("unsafe or oversized displayed text for limit=%d: %q", limit, v.raw)
			}
			if string(v.source.Body) != body {
				t.Fatal("display limit changed original binary bytes")
			}
			v.mode = responseHex
			if got, _, limited := v.displayedBody(); got != format.HexDump([]byte(body[:min(len(body), limit)])) || limited != (len(body) > limit) {
				t.Fatal("Hex did not preserve the original byte prefix")
			}
			v.mode = responseBase64
			if got, _, limited := v.displayedBody(); got != format.Base64Text([]byte(body[:min(len(body), limit)])) || limited != (len(body) > limit) {
				t.Fatal("Base64 did not preserve the original byte prefix")
			}
		}
	}
}

func TestResponseTruncationAndDisplayLimit(t *testing.T) {
	h := responseHarness(t, model.Response{Body: []byte("partial body"), Truncated: true}, nil)
	if !h.shows(h.App.S.Response.Truncated) {
		t.Fatal("missing server truncation notice")
	}
	tab := h.App.Active()
	tab.Response = &model.Response{Body: []byte(strings.Repeat("x", 1500))}
	responsePaint(h)
	view := h.App.response.views[tab.ID]
	settings := h.Svc.Settings.Get()
	settings.ResponseDisplayKB = 1
	authMust(t, h.Svc.Settings.Save(settings))
	responsePaint(h)
	if len(view.raw) != 1024 || !view.rawLimited {
		t.Fatal("response editor did not apply the global display limit")
	}
	tab.Request.Options.ResponseDisplayKB = 2
	responsePaint(h)
	if len(view.raw) != 1500 || view.rawLimited || len(tab.Response.Body) != 1500 {
		t.Fatal("per-request limit did not update the displayed body independently of the received bytes")
	}
	// Use a small visible prefix and long tail, so headless rendering need not
	// shape a two-megabyte paragraph to verify the cache's display boundary.
	var v responseView
	body := strings.Repeat("x", responseDisplayLimit-1) + "中tail"
	v.prepare(&model.Response{Body: []byte(body)}, responseDisplayLimit, 2)
	if !v.rawLimited || !v.prettyLimited || len(v.raw) != responseDisplayLimit-1 || !utf8.ValidString(v.raw) {
		t.Fatal("display limit split UTF-8 or failed to cap body")
	}
	if string(v.source.Body) != body {
		t.Fatal("display cap altered the received body")
	}
	// Indentation itself can push an otherwise small body over the limit.
	v.prepare(&model.Response{Body: []byte("[" + strings.Repeat("0,", 500000) + "0]")}, responseDisplayLimit, 2)
	if v.preparing == nil {
		t.Fatal("large JSON did not schedule background formatting")
	}
	v.installPreview(buildJSONPreview(context.Background(), jsonPreviewKey{v.source, v.displayLimit, v.jsonIndent, v.encoding}))
	if v.rawLimited || !v.prettyLimited || len(v.pretty) > responseDisplayLimit {
		t.Fatal("formatted expansion did not obey the display cap")
	}
	v.prepare(&model.Response{Body: []byte("[" + strings.Repeat("0,", responseDisplayLimit/2) + "0]")}, responseDisplayLimit, 2)
	if v.preparing == nil {
		t.Fatal("large JSON did not schedule background formatting")
	}
	v.installPreview(buildJSONPreview(context.Background(), jsonPreviewKey{v.source, v.displayLimit, v.jsonIndent, v.encoding}))
	if !v.rawLimited || !v.prettyLimited || !strings.HasPrefix(v.pretty, "[\n  0,") {
		t.Fatal("large JSON did not retain Pretty formatting within the cap")
	}
}

func TestResponseTestsCountAndCacheCleanup(t *testing.T) {
	h := responseHarness(t, model.Response{Body: []byte("first")}, nil)
	h.App.Active().Tests = []TestResult{{Name: "ok", Passed: true}}
	responsePaint(h)
	if !slices.Contains(h.hitLabels(), "Tests (1)") {
		t.Fatal("test count not shown")
	}
	h.click("Tests (1)")
	if h.App.response.views[h.App.Active().ID].section != responseTests {
		t.Fatal("Tests tab did not activate")
	}
	closedID := h.App.Active().ID
	h.App.NewTab().Response = &model.Response{Body: []byte("second")}
	responsePaint(h)
	h.App.CloseTab(0)
	responsePaint(h)
	if _, retained := h.App.response.views[closedID]; retained {
		t.Fatal("closed tab's response body remains cached")
	}
	closedID = h.App.Active().ID
	h.App.NewTab()
	h.App.CloseTab(0)
	responsePaint(h)
	if _, retained := h.App.response.views[closedID]; retained {
		t.Fatal("empty active tab retained closed tab's response body")
	}
}

func TestResponseHeaderTableKeepsSidebarWidth(t *testing.T) {
	h := responseHarness(t, model.Response{
		StatusCode: 200, Status: "200 OK", Body: []byte(`{"ok":true}`),
		Headers: []model.KV{{Key: "X-Long", Value: strings.Repeat("value-", 80)}},
	}, nil)
	sidebarEdge := func() float32 {
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Label == h.App.S.Shell.SidebarLabel {
				return hit.Bounds.X
			}
		}
		h.t.Fatal("missing sidebar splitter")
		return 0
	}
	before := sidebarEdge()
	responseClickTab(h, h.App.S.Response.Headers)
	if after := sidebarEdge(); after != before {
		t.Fatalf("sidebar edge moved from %v to %v when showing headers", before, after)
	}
	if !h.shows("X-Long") {
		t.Fatal("header table missing the header name")
	}
}

func TestResponseNetlogLogRequestResponse(t *testing.T) {
	h := responseHarness(t, model.Response{
		StatusCode: 200, Status: "200 OK", Proto: "HTTP/1.1",
		Duration: 20 * time.Millisecond, Size: 14, Body: []byte("received value"),
		NetworkRequest: &model.NetworkRequest{Method: "GET", URL: "https://example.test/response?actual=1", Body: []byte("sent value"), BodyBytes: 10, HeadersObserved: true,
			Headers: []model.KV{{Key: "X-Actual", Value: "expanded"}, {Key: "Authorization", Value: "private-token"}}},
		Headers:  []model.KV{{Key: "Content-Type", Value: "text/plain"}},
		Timeline: []model.Phase{{Kind: model.PhaseDNS, Duration: 2 * time.Millisecond}, {Kind: model.PhaseWait, Start: 2 * time.Millisecond, Duration: 15 * time.Millisecond}},
		Conn:     model.ConnFacts{DNSAddrs: []string{"93.184.216.34"}, RemoteAddr: "93.184.216.34:443", LocalAddr: "127.0.0.1:5555", TLSVersion: "TLS 1.3", TLSCipher: "TLS_AES_128_GCM_SHA256"},
	}, nil)
	responseClickTab(h, h.App.S.Response.Netlog.Title)
	for _, want := range []string{"[Request start]", "[DNS lookup done]", "93.184.216.34", "[Request finished]", "+2.0ms"} {
		if !h.shows(want) {
			t.Errorf("netlog missing %q", want)
		}
	}
	responseClickTab(h, h.App.S.Response.Netlog.Request)
	if !h.shows("actual=1") || !h.shows("X-Actual") || !h.shows("sent value") || h.shows("private-token") {
		t.Fatal("netlog request sub-view missing the sent details or exposing credentials")
	}
	responseClickTab(h, h.App.S.Response.Netlog.Response)
	if !h.shows("Content-Type") || !h.shows("text/plain") || !h.shows("received value") {
		t.Fatal("netlog response sub-view missing received headers or body")
	}
}

func TestResponseTimelineWaterfallOffsets(t *testing.T) {
	h := responseHarness(t, model.Response{
		Duration: 125 * time.Millisecond,
		Timeline: []model.Phase{{Kind: model.PhaseDNS, Duration: 5 * time.Millisecond}, {Kind: model.PhaseWait, Start: 5 * time.Millisecond, Duration: 120 * time.Millisecond}},
	}, nil)
	responseClickTab(h, h.App.S.Response.Timeline)
	phases := h.App.Active().Response.Timeline
	offsets, shares := phaseGeometry(phases, timelineSpan(phases, 125*time.Millisecond))
	if offsets[0] != 0 || offsets[1] != 5.0/125 {
		t.Fatalf("waterfall offsets = %v, want [0 0.04]", offsets)
	}
	if shares[1] != 120.0/125 {
		t.Fatalf("waterfall share = %v, want 0.96", shares[1])
	}
	if !h.shows("None") {
		t.Fatal("timeline without TLS facts did not fall back to the none placeholder")
	}
	labels := h.App.S.Response
	for _, label := range []string{labels.PhaseDNS, labels.PhaseConnect, labels.PhaseTLS, labels.PhaseSend, labels.PhaseWait} {
		if !h.shows(label) {
			t.Errorf("timeline missing standard row %q", label)
		}
	}
	authMust(t, h.D.Scroll(gfx.ScrollEvent{X: 900, Y: 735, DeltaY: 240, Precise: true}))
	if !h.shows(labels.PhaseDownload) {
		t.Fatal("download phase was not reachable by scrolling")
	}
}

func TestResponseLifecycleEventsTab(t *testing.T) {
	h := responseHarness(t, model.Response{
		StatusCode: 200, Status: "200 OK", Proto: "HTTP/1.1",
		Duration: 125 * time.Millisecond, StartedAt: time.Now().Add(-time.Second),
		Timeline: []model.Phase{{Kind: model.PhaseDNS, Duration: 5 * time.Millisecond}, {Kind: model.PhaseWait, Start: 5 * time.Millisecond, Duration: 120 * time.Millisecond}},
	}, nil)
	responseClickTab(h, h.App.S.Response.Events)
	text := h.App.S.History
	for _, want := range []string{
		text.EventSent, text.EventReceived, text.EventComplete,
		h.App.S.Response.PhaseDNS, h.App.S.Response.PhaseWait,
		"200 OK", "125.0ms", "https://example.test/response",
	} {
		if !h.shows(want) {
			t.Errorf("events tab missing %q", want)
		}
	}
	if h.shows(text.EventFailed) {
		t.Fatal("a successful send reported a failure event")
	}
	// The list is timestamped from the send's own start, not from the paint.
	clock := h.App.Active().Response.StartedAt.Local().Format(text.EventTimeFormat)
	if !h.shows(clock) {
		t.Fatalf("events tab missing the send clock %q", clock)
	}
}

func TestResponseTimelineConnPanel(t *testing.T) {
	h := responseHarness(t, model.Response{
		StatusCode: 200, Status: "200 OK", Proto: "HTTP/2.0",
		Duration: 125 * time.Millisecond,
		Timeline: []model.Phase{{Kind: model.PhaseDNS, Duration: 5 * time.Millisecond}, {Kind: model.PhaseWait, Start: 5 * time.Millisecond, Duration: 120 * time.Millisecond}},
		Conn: model.ConnFacts{
			LocalAddr: "192.0.2.10:55938", RemoteAddr: "198.51.100.20:443",
			TLSVersion: "TLS 1.3", TLSCipher: "TLS_AES_128_GCM_SHA256",
			CertCN: "example.test", CertIssuer: "CN=Example CA,O=Example Trust,C=US",
			CertNotAfter: time.Date(2030, 1, 15, 12, 0, 0, 0, time.UTC),
		},
	}, nil)
	responseClickTab(h, h.App.S.Response.Timeline)
	for _, want := range []string{
		"HTTP version", "HTTP/2.0", "192.0.2.10:55938", "198.51.100.20:443",
		"TLS_AES_128_GCM_SHA256", "CN=Example CA,O=Example Trust,C=US",
		"TLS 1.3", "example.test", "2030-01-15 12:00:00 UTC", "Phases total: 125.0ms",
	} {
		if !h.shows(want) {
			t.Errorf("timeline connection panel missing %q", want)
		}
	}
	if h.shows("WireMock") {
		t.Fatal("the removed WireMock export button is still offered")
	}
}

func BenchmarkResponseRepaint(b *testing.B) {
	a := New(fake.New())
	a.Active().Response = &model.Response{Status: "200 OK", StatusCode: 200, Body: []byte(`{"ok":true}`)}
	page := ui.NewPage(ui.PageConfig{View: a.Page, Theme: &a.theme})
	config := ui.Configure(page, app.Config{Width: 1280, Height: 800})
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(driver.Close)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		config.Invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkResponseRepaint5000Lines(b *testing.B) {
	benchmarkResponse5000Lines(b, false)
}

func BenchmarkResponsePane5000Lines(b *testing.B) {
	benchmarkResponse5000Lines(b, true)
}

func benchmarkResponse5000Lines(b *testing.B, paneOnly bool) {
	a := New(fake.New())
	// Brackets plus 4,998 array values make exactly 5,000 Pretty lines.
	a.Active().Response = &model.Response{Status: "200 OK", StatusCode: 200, Body: []byte("[" + strings.Repeat("1,", 4997) + "0]")}
	view := a.Page
	if paneOnly {
		view = func(c ui.C) { a.responsePane(c, a.Active()) }
	}
	page := ui.NewPage(ui.PageConfig{View: view, Theme: &a.theme})
	config := ui.Configure(page, app.Config{Width: 1280, Height: 800})
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(driver.Close)
	for range 5 {
		config.Invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		config.Invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			b.Fatal(err)
		}
	}
}

func TestJSONPreviewMatchesIndent(t *testing.T) {
	for _, input := range []string{`{ "a":[ {},[true,false,null], [],-1.01e+5],"a": "中\"文\\", "k": { "x" : 2} }`, " \r\n [1, 2,3]\t ", `"{{,}}"`, `{"\u0041":"[]", "n":9007199254740993}`} {
		for _, indent := range []int{0, 2, 4} {
			want, err := format.PrettyJSON([]byte(input), strings.Repeat(" ", indent))
			if err != nil {
				t.Fatal(err)
			}
			for n := 0; n <= len(want)+2; n++ {
				prefix, limited := responseDisplayText(want, n)
				got, short := indentedPrefix([]byte(input), indent, n)
				if got != prefix || limited != short {
					t.Fatalf("limit %d got %q (%t), want %q (%t)", n, got, short, prefix, limited)
				}
			}
		}
	}
}

func TestResponsePreviewDropsReplacedBody(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	set := func(id string) {
		body := []byte(`{"id":"` + id + `","payload":"` + strings.Repeat("x", 600*1024) + `"}`)
		tab.Response = &model.Response{Body: body, Headers: []model.KV{{Key: "Content-Type", Value: "application/json"}}}
		tab.Request.Options.ResponseDisplayKB = 4
		requestRepaint(h)
	}
	set("old")
	set("current")
	v := h.App.response.views[tab.ID]
	h.waitFor("background preview", func() bool { return v.preparing == nil })
	if !v.prettyLimited || !v.completeJSON || !strings.Contains(v.pretty, "current") || v.code.snapshot.Value != v.pretty || len(v.pretty) > 4096 {
		t.Fatal("wrong preview or display limit")
	}
	h.click(h.App.S.Response.Copy)
	if h.D.Clipboard() != string(tab.Response.Body) || len(h.App.toasts) > 0 {
		t.Fatal("copy should preserve all bytes and only confirm inline")
	}
}

func TestResponseOverflowNavigation(t *testing.T) {
	h := responseHarness(t, model.Response{StatusCode: 200, Status: "200 OK", Body: []byte("ok")}, nil)
	studioResize(t, h, 960, 600)
	labels := h.App.S.Response
	h.click(labels.MoreTabs)
	h.click(labels.Timeline)
	h.pump()
	if h.App.response.views[h.App.Active().ID].section != responseTimeline || !h.shows(labels.Timeline) {
		t.Fatal("overflow selection not visible")
	}
	studioResize(t, h, 1440, 900)
	if slices.Contains(h.hitLabels(), labels.MoreTabs) || !h.shows(labels.Timeline) {
		t.Fatal("wide response navigation lost active tab")
	}
}

func TestResponseGzipAutoDecompressAndHexRaw(t *testing.T) {
	plain := `{"city":"深圳","wea":"晴"}`
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(plain)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	compressed := buf.Bytes()

	h := responseHarness(t, model.Response{
		StatusCode: 200,
		Status:     "200 OK",
		Headers: []model.KV{
			{Key: "Content-Type", Value: "application/json"},
			{Key: "Content-Encoding", Value: "gzip"},
		},
		Body: compressed,
		Size: int64(len(compressed)),
	}, nil)

	v := h.App.response.views[h.App.Active().ID]
	if v.mode != responseJSON || !v.json || !strings.Contains(v.pretty, "深圳") {
		t.Fatalf("expected gzip JSON to decompress and format, got mode=%v json=%v pretty=%q", v.mode, v.json, v.pretty)
	}
	if !bytes.Equal(v.source.Body, compressed) {
		t.Fatal("decompression must not mutate original response bytes")
	}

	h.click(h.App.S.Response.Copy)
	if h.D.Clipboard() != plain {
		t.Fatalf("copy should copy decoded text %q, got %q", plain, h.D.Clipboard())
	}

	h.click(h.App.S.Response.ViewMode)
	h.click(h.App.S.Response.BodyHex)
	h.pump()
	hexBody, _, _ := v.displayedBody()
	if !strings.Contains(strings.ToLower(hexBody), "1f 8b") {
		t.Fatalf("Hex view must show raw gzip bytes, got %q", hexBody)
	}
}

func TestResponseEncodingSelectorSwitchesCharset(t *testing.T) {
	want := `{"city":"广州","msg":"天气晴朗"}`
	gbkBytes, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(want))
	if err != nil {
		t.Fatal(err)
	}
	// Declare utf-8 inaccurately so Auto follows the header, then verify switching to GBK fixes display.
	h := responseHarness(t, model.Response{
		StatusCode: 200,
		Status:     "200 OK",
		Headers:    []model.KV{{Key: "Content-Type", Value: "application/json; charset=utf-8"}},
		Body:       gbkBytes,
		Size:       int64(len(gbkBytes)),
	}, nil)

	v := h.App.response.views[h.App.Active().ID]
	if strings.Contains(v.pretty, "广州") {
		t.Fatalf("expected misdeclared charset=utf-8 to stay garbled before manual switch, got %q", v.pretty)
	}

	h.click(h.App.S.Response.Encoding)
	h.click("GBK")
	h.pump()
	if v.encoding != format.EncodingGBK || !strings.Contains(v.pretty, "广州") || !strings.Contains(v.pretty, "天气晴朗") {
		t.Fatalf("switching encoding to GBK did not decode body: enc=%s pretty=%q", v.encoding, v.pretty)
	}
	if !v.completeJSON || !strings.Contains(v.pretty, "\n") {
		t.Fatalf("decoded GBK JSON should be pretty-formatted, got %q", v.pretty)
	}

	h.click(h.App.S.Response.Copy)
	if h.D.Clipboard() != want {
		t.Fatalf("copy after switching to GBK got %q, want %q", h.D.Clipboard(), want)
	}

	// Installing a new response resets encoding back to Auto.
	h.App.Active().Response = &model.Response{
		StatusCode: 200,
		Status:     "200 OK",
		Headers:    []model.KV{{Key: "Content-Type", Value: "application/json"}},
		Body:       []byte(`{"ok":"中文"}`),
	}
	responsePaint(h)
	if v.encoding != format.EncodingAuto || !strings.Contains(v.pretty, "中文") {
		t.Fatalf("new response did not reset encoding to Auto: enc=%s pretty=%q", v.encoding, v.pretty)
	}
}
