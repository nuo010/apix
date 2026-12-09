package gui

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/service/store"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func newSSEHarness(t *testing.T, handler http.HandlerFunc) (*harness, string) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	services := fake.New()
	services.Requests = request.New()
	h := newHarness(t, services)
	requestEnglish(h)
	return h, server.URL
}

func flushSSE(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	io.WriteString(w, body)
	w.(http.Flusher).Flush()
}

func clickSSEEvent(h *harness, row int) {
	h.t.Helper()
	bounds, ok := h.App.Active().sse.table.CellRect(row, 3)
	if !ok {
		h.t.Fatalf("SSE row %d not visible", row)
	}
	if err := h.D.Click(bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2); err != nil {
		h.t.Fatal(err)
	}
}

func TestNewHTTPRequestStreamsSSEAndDisconnects(t *testing.T) {
	closed := make(chan struct{})
	h, url := newSSEHarness(t, func(w http.ResponseWriter, r *http.Request) {
		defer close(closed)
		if r.Method != http.MethodGet || r.Header.Get("Accept") == "text/event-stream" {
			t.Errorf("request = %s, Accept = %q", r.Method, r.Header.Get("Accept"))
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		flushSSE(w, "data: subscribed from menu\n\n")
		<-r.Context().Done()
	})
	h.click(h.App.S.Collections.Add)
	collectionsOption(h, h.App.S.Collections.NewRequest)
	tab := h.App.Active()
	if len(h.App.Tabs()) != 2 || tab.CollectionID != "" || tab.Request.Method != model.MethodGet {
		t.Fatalf("HTTP draft = %+v", tab)
	}
	h.typeInto(h.App.S.Request.URL, url)
	h.click(h.App.S.Request.Send)
	h.waitFor("live SSE event", func() bool { return tab.Sending && h.shows("subscribed from menu") })
	disconnect := h.App.S.Response.SSEDisconnect
	split := historyHitBounds(h, h.App.S.Shell.SplitLabel, gfx.RoleSlider)
	buttons := 0
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role == gfx.RoleButton && hit.Label == disconnect {
			buttons++
			if hit.Bounds.Y+hit.Bounds.Height > split.Y {
				t.Fatal("disconnect button is below the request toolbar")
			}
		}
	}
	if buttons != 1 {
		t.Fatalf("disconnect buttons = %d, want 1", buttons)
	}
	h.click(disconnect)
	h.waitFor("stream disconnected", func() bool { return !tab.Sending && h.shows(h.App.S.Response.SSECanceled) })
	assertSSEClosed(t, closed)
}

func TestEventStreamRequestInFolderSavesAndReopens(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(storage.EnvHome, dir)
	disk, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc := fake.New()
	svc.Collections = disk.Collections()
	collection, err := svc.Collections.Create("API")
	if err != nil {
		t.Fatal(err)
	}
	folder, err := svc.Collections.AddFolder(collection.ID, "", "Streams")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, svc)
	label := h.App.S.Collections.NewRequest
	collectionsContext(h, folder.Name, label)
	first := h.App.Active()
	if first.CollectionID != collection.ID || first.Request.Auth.Type != model.AuthInherit {
		t.Fatalf("collection SSE request = %+v", first)
	}
	const url = "https://example.test/events"
	first.Request.Headers = []model.KV{{Key: "Accept", Value: "text/event-stream"}}
	h.typeInto(h.App.S.Request.URL, url)
	h.click(h.App.S.Request.Save)
	h.click(label)
	h.click(h.App.S.Collections.Add)
	collectionsOption(h, label)
	second := h.App.Active()
	if second.Request.ID == first.Request.ID {
		t.Fatal("creating an SSE request with a sibling selected reused the sibling")
	}
	h.D.Close()
	disk, err = store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc.Collections = disk.Collections()
	stored, ok := svc.Collections.Get(collection.ID)
	parent := model.FindItem(stored.Items, folder.ID)
	if !ok || parent == nil || len(parent.Items) != 2 {
		t.Fatalf("saved folder = %+v", parent)
	}
	h = newHarness(t, svc)
	h.click(label)
	reopened := h.App.Active().Request
	if reopened.ID != first.Request.ID || reopened.URL != url || reopened.Method != model.MethodGet || len(reopened.Headers) != 1 || reopened.Headers[0] != (model.KV{Key: "Accept", Value: "text/event-stream"}) {
		t.Fatalf("reopened SSE request = %+v", reopened)
	}
}

func TestResponseSSEEarlyThenFinalThroughExecution(t *testing.T) {
	more := make(chan struct{})
	finish := make(chan struct{})
	const first = "id: alpha\r\nevent: update\r\ndata: private-first\r\ndata: multiline\r\n\r\n"
	const second = "data: second-event\n\n"
	h, url := newSSEHarness(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/events", http.StatusTemporaryRedirect)
			return
		}
		if r.Header.Get("Authorization") != "Bearer runtime-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("X-Stream", "from-server")
		flushSSE(w, first)
		select {
		case <-more:
			io.WriteString(w, second)
			w.(http.Flusher).Flush()
		case <-r.Context().Done():
			return
		}
		select {
		case <-finish:
		case <-r.Context().Done():
		}
	})
	tab := h.App.Active()
	tab.Request.URL = url + "/draft"
	tab.Request.Auth = model.Auth{Type: model.AuthBearer, Token: "{{token}}"}
	tab.Request.PreScript = `pm.request.url = "` + url + `/redirect"; pm.variables.set("token", "runtime-token");`
	tab.Request.TestScript = `pm.test("stream response", function(){ pm.response.to.have.status(200); });`
	requestRepaint(h)
	h.click(h.App.S.Request.Send)
	h.waitFor("early stream event", func() bool { return h.shows("private-first multiline") })
	clickSSEEvent(h, 1)
	if !tab.Sending || tab.Response != nil || !h.shows("Type: update") || !h.shows("ID: alpha") || len(h.Svc.History.List()) != 0 || len(tab.Tests) != 0 {
		t.Fatal("live event or execution timing was incorrect")
	}
	close(more)
	h.waitFor("second live batch", func() bool { return len(tab.sse.events) == 2 && tab.Sending })
	if !h.shows("Type: update") || !h.shows("ID: alpha") || !h.shows("multiline") {
		t.Fatal("new events replaced the open details")
	}
	h.click(h.App.S.WebSocket.Close)
	clickSSEEvent(h, 2)
	if !h.shows("second-event") || !h.shows("ID: alpha") {
		t.Fatal("second event and effective ID are unavailable")
	}
	h.click(h.App.S.WebSocket.Close)
	close(finish)
	h.waitFor("final HTTP response", func() bool { return !tab.Sending && tab.Response != nil && h.shows("Stream ended") })
	if len(tab.Tests) != 1 || !tab.Tests[0].Passed || string(tab.Response.Body) != first+second || tab.Response.URL != url+"/events" {
		t.Fatalf("final body, URL, or tests incorrect: %#v, %#v", tab.Response, tab.Tests)
	}
	responseClickTab(h, h.App.S.Response.Headers)
	if !h.shows("from-server") {
		t.Fatal("final HTTP headers are unavailable")
	}
	history := h.Svc.History.List()
	if len(history) != 1 || history[0].StatusCode != 200 || history[0].Duration <= 0 || history[0].Error != "" ||
		history[0].Request.URL != url+"/draft" || history[0].Request.Auth.Token != "" || !history[0].CredentialsOmitted {
		t.Fatalf("history = %#v", history)
	}
}

func TestResponseSSETabOwnershipAndDisconnect(t *testing.T) {
	oldClosed, newClosed, otherClosed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	h, url := newSSEHarness(t, func(w http.ResponseWriter, r *http.Request) {
		closed := map[string]chan struct{}{"/old": oldClosed, "/new": newClosed, "/other": otherClosed}[r.URL.Path]
		defer close(closed)
		flushSSE(w, "data: marker"+r.URL.Path+"\n\n")
		<-r.Context().Done()
	})
	first := h.App.Active()
	first.Request.URL = url + "/old"
	h.App.Send(first)
	requestRepaint(h)
	h.waitFor("first tab event", func() bool { return h.shows("marker/old") })
	second := h.App.NewTab()
	second.Request.URL = url + "/other"
	h.App.Send(second)
	requestRepaint(h)
	h.waitFor("second tab event", func() bool { return h.shows("marker/other") })
	if h.shows("marker/old") || !first.Sending {
		t.Fatal("switching tabs moved or disconnected the old stream")
	}
	h.App.active = 0
	requestRepaint(h)
	if !h.shows("marker/old") || h.shows("marker/other") {
		t.Fatal("first tab did not retain its own event")
	}
	first.Request.URL = url + "/new"
	h.App.Send(first)
	requestRepaint(h)
	h.waitFor("new generation event", func() bool { return h.shows("marker/new") })
	assertSSEClosed(t, oldClosed)
	if h.shows("marker/old") || len(first.sse.events) != 1 || !second.Sending {
		t.Fatal("resend retained stale events or changed the other tab")
	}
	h.click("Disconnect")
	h.waitFor("disconnected state", func() bool { return h.shows(h.App.S.Response.SSECanceled) })
	assertSSEClosed(t, newClosed)
	if first.Sending || !h.shows("marker/new") || !second.Sending {
		t.Fatal("disconnect reset inspected events or changed the other tab")
	}
	h.App.CloseTab(1)
	requestRepaint(h)
	assertSSEClosed(t, otherClosed)
	if len(h.Svc.History.List()) != 0 {
		t.Fatal("canceled streams entered history")
	}
}

func assertSSEClosed(t *testing.T, closed <-chan struct{}) {
	t.Helper()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("underlying HTTP request did not close")
	}
}

func TestResponseSSERollsWhileConnected(t *testing.T) {
	more := make(chan struct{})
	burst := make(chan struct{})
	finish := make(chan struct{})
	const total = 10002
	h, url := newSSEHarness(t, func(w http.ResponseWriter, r *http.Request) {
		flushSSE(w, "data: first-event\n\ndata: second-event\n\n")
		select {
		case <-more:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "data: third-event\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-burst:
		case <-r.Context().Done():
			return
		}
		for i := 4; i < total; i++ {
			fmt.Fprint(w, "data: burst-event\n\n")
		}
		fmt.Fprint(w, "data: newest-event\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-finish:
		case <-r.Context().Done():
		}
	})
	tab := h.App.Active()
	tab.Request.URL = url
	h.App.Send(tab)
	requestRepaint(h)
	h.waitFor("initial latest event", func() bool { return tab.Sending && h.shows("second-event") })
	close(more)
	h.waitFor("third event is listed", func() bool { return h.shows("third-event") })
	close(burst)
	h.waitFor("latest event while streaming", func() bool { return tab.Sending && h.shows("newest-event") })
	if !h.shows(h.App.S.Response.SSEOverflow) || tab.sse.events[len(tab.sse.events)-1].number != total ||
		len(tab.sse.events) != maxSSEEvents || tab.sse.events[0].number != total-maxSSEEvents+1 {
		t.Fatal("live stream did not show the newest bounded events with stable numbering")
	}
	close(finish)
	h.waitFor("stream ended with latest event", func() bool { return !tab.Sending && h.shows("newest-event") })
	if tab.Err != "" || tab.sse.mailbox != nil || tab.Response == nil || !tab.Response.Truncated {
		t.Fatalf("HTTP result did not complete independently of display retention: error = %q", tab.Err)
	}
}

func TestResponseSSEParserLimitKeepsCompleteEvents(t *testing.T) {
	h, url := newSSEHarness(t, func(w http.ResponseWriter, _ *http.Request) {
		flushSSE(w, "data: first-kept\n\ndata:"+strings.Repeat("a", 32<<10)+"\n\ndata: after-limit\n\n")
	})
	tab := h.App.Active()
	tab.Request.URL = url
	h.App.Send(tab)
	requestRepaint(h)
	h.waitFor("parser limit", func() bool { return !tab.Sending && h.shows(h.App.S.Response.SSEOverflow) })
	if len(tab.sse.events) != 1 || tab.sse.mailbox != nil || !h.shows("first-kept") || tab.Response == nil || tab.Err == "" {
		t.Fatal("parser limit did not stop inspection and preserve the completed event and partial HTTP response")
	}
}

func TestResponseSSETimeoutKeepsPartialHTTPResponse(t *testing.T) {
	closed := make(chan struct{})
	h, url := newSSEHarness(t, func(w http.ResponseWriter, r *http.Request) {
		defer close(closed)
		flushSSE(w, "data: before-timeout\n\n")
		<-r.Context().Done()
	})
	tab := h.App.Active()
	tab.Request.URL = url
	tab.Request.Options.TimeoutMs = 500
	tab.Request.TestScript = `pm.test("requires successful completion", function(){});`
	h.App.Send(tab)
	requestRepaint(h)
	h.waitFor("timed out stream", func() bool { return !tab.Sending && h.shows("Stream timed out") })
	assertSSEClosed(t, closed)
	history := h.Svc.History.List()
	if !h.shows("before-timeout") || tab.Response == nil || tab.Response.StatusCode != 200 || len(tab.Tests) != 0 ||
		len(history) != 1 || history[0].Error == "" || history[0].StatusCode != 200 {
		t.Fatal("timeout did not preserve available events and HTTP metadata or ran response tests")
	}
}

func TestSSEMailboxRollsByBytesAcrossSnapshots(t *testing.T) {
	state := newSSEState()
	mailbox := state.mailbox
	value := strings.Repeat("x", maxSSEBytes/8)
	for range 4 {
		mailbox.push(request.SSEEvent{Type: value, ID: value})
	}
	if len(mailbox.ready) != 1 || mailbox.bytes != maxSSEBytes || mailbox.overflow {
		t.Fatal("exact metadata budget should fit and coalesce into one wake")
	}
	state.adopt(mailbox.snapshot(state.events, false))
	mailbox.push(request.SSEEvent{Data: "fresh"})
	if state.events[0].number != 1 || state.events[3].number != 4 {
		t.Fatal("worker publication mutated the UI snapshot")
	}
	state.adopt(mailbox.snapshot(state.events, false))
	if len(state.events) != 4 || state.events[0].number != 2 || state.events[3].Data != "fresh" ||
		!state.overflow || mailbox.bytes != 6*len(value)+len("fresh") {
		t.Fatal("byte budget did not evict only the oldest event")
	}
	mailbox.push(request.SSEEvent{Data: strings.Repeat("y", maxSSEBytes+1)})
	mailbox.push(request.SSEEvent{Data: "final"})
	state.release()
	mailbox.push(request.SSEEvent{Data: value})
	if len(state.events) != 5 || state.events[4].Data != "final" || state.events[4].number != 7 {
		t.Fatal("oversized event blocked later events or the final snapshot was lost")
	}
	if len(mailbox.ready) != 0 || mailbox.count != 0 || mailbox.bytes != 0 {
		t.Fatal("closed mailbox retained or accepted events")
	}
}

func TestResponseSSEPreservesOrdinarySend(t *testing.T) {
	h, url := newSSEHarness(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "ordinary-response")
	})
	tab := h.App.Active()
	tab.Request.URL = url
	requestRepaint(h)
	h.click(h.App.S.Request.Send)
	h.waitFor("ordinary body", func() bool { return h.shows("ordinary-response") })
	if tab.sse != nil || h.shows(h.App.S.Response.SSEEvents) {
		t.Fatal("ordinary send adopted an SSE view")
	}
}

func TestSSEAndWebSocketFollowOnlyAtBottom(t *testing.T) {
	for _, protocol := range []string{"SSE", "WebSocket"} {
		t.Run(protocol, func(t *testing.T) {
			h := newHarness(t)
			requestEnglish(h)
			tab := h.App.Active()
			var table *ui.TableState
			var appendRow func(string)
			column := 3
			if protocol == "SSE" {
				tab.sse = &sseState{status: http.StatusOK}
				table = &tab.sse.table
				appendRow = func(text string) {
					tab.sse.events = append(tab.sse.events, sseRow{SSEEvent: request.SSEEvent{Type: "message", Data: text}, number: len(tab.sse.events) + 1})
				}
			} else {
				h.App.newWebSocket(collectionNode{})
				s := h.App.websocketTab(h.App.Active())
				table, column = &s.table, 4
				appendRow = func(text string) { s.append(websocketMessage{kind: websocketReceived, text: text}) }
			}
			for i := range 30 {
				appendRow(fmt.Sprintf("stream-row-%02d", i))
			}
			requestRepaint(h)
			if table.Scroll.Max() <= 0 || !table.Scroll.AtEnd() || !h.shows("stream-row-29") {
				t.Fatalf("initial overflow did not show the newest row: scroll=%+v, hits=%v", table.Scroll, h.hitLabels())
			}
			cell, ok := table.CellRect(29, column)
			if !ok {
				t.Fatal("last row has no visible cell")
			}
			scroll := func(delta float32) {
				authMust(t, h.D.Scroll(gfx.ScrollEvent{X: cell.X + cell.Width/2, Y: cell.Y + cell.Height/2, DeltaY: delta, Precise: true}))
			}
			scroll(-200)
			offset := table.Scroll.Offset
			if table.Scroll.AtEnd() {
				t.Fatalf("scroll did not reach the table: cell=%v offset=%v max=%v", cell, offset, table.Scroll.Max())
			}
			appendRow("while-reading-old")
			requestRepaint(h)
			if table.Scroll.AtEnd() || table.Scroll.Offset != offset || h.shows("while-reading-old") {
				t.Fatalf("while reading: offset %v → %v (max %v), shows newest %t", offset, table.Scroll.Offset, table.Scroll.Max(), h.shows("while-reading-old"))
			}
			scroll(3000)
			appendRow("after-returning-to-bottom")
			requestRepaint(h)
			if !table.Scroll.AtEnd() || !h.shows("after-returning-to-bottom") {
				t.Fatal("did not resume following after scrolling back down")
			}
		})
	}
}

func TestSSEShowsOnlyStreamTabs(t *testing.T) {
	h, url := newSSEHarness(t, func(w http.ResponseWriter, r *http.Request) {
		flushSSE(w, "data: stream-tabs\n\n")
		<-r.Context().Done()
	})
	tab := h.App.Active()
	tab.Request.URL = url
	a, labels := h.App, h.App.S.Response
	s := a.requestTab(tab)
	s.section = requestAuth
	a.Send(tab)
	requestRepaint(h)
	h.waitFor("stream detected", func() bool { return h.shows("stream-tabs") })
	if s.section != requestParams || h.shows(a.S.Request.Auth) || h.shows(a.S.Request.Scripts) || h.shows(a.S.Common.Notes) || h.shows(labels.Cookies) {
		t.Fatal("stream displays unrelated request or response tabs")
	}
	for _, label := range []string{labels.SSEEvents, labels.SSETests, labels.Netlog.Title, labels.Timeline, labels.SSESettings} {
		if !h.shows(label) {
			t.Fatalf("missing stream tab %q", label)
		}
	}
	before := historyHitBounds(h, a.S.Shell.SplitLabel, gfx.RoleSlider)
	responseClickTab(h, labels.Timeline)
	if got := historyHitBounds(h, a.S.Shell.SplitLabel, gfx.RoleSlider); got != before {
		t.Fatalf("switching away from the stream moved the splitter: %v → %v", before, got)
	}
	if !h.shows(labels.NoTimeline) || h.shows("stream-tabs") {
		t.Fatal("timeline tab did not switch while streaming")
	}
	responseClickTab(h, labels.SSEEvents)
	h.click(labels.SSEDisconnect)
	if !h.shows(labels.SSECanceled) {
		t.Fatal("missing cancellation row")
	}
}

func TestSSELogFiltersAndClearsWhileConnected(t *testing.T) {
	more := make(chan struct{})
	h, url := newSSEHarness(t, func(w http.ResponseWriter, r *http.Request) {
		flushSSE(w, "id: alpha\nevent: update\ndata: Café\ndata: READY\n\nid: beta\nevent: update\ndata: already\n\nid: gamma\ndata: ready\n\n")
		select {
		case <-more:
			fmt.Fprint(w, "id: delta\nevent: update\ndata: ready again\n\n")
			w.(http.Flusher).Flush()
		case <-r.Context().Done():
			return
		}
		<-r.Context().Done()
	})
	tab := h.App.Active()
	tab.Request.URL = url
	h.App.Send(tab)
	requestRepaint(h)
	h.waitFor("three events in the log", func() bool { return h.shows("Café READY") && len(tab.sse.visible) == 4 })
	s := tab.sse
	if s.visible[0].kind != sseOpened || s.rows[0][2] != "—" || s.visible[1].Type != "update" || s.rows[1][3] != "Café READY" || s.rows[1][2] == "—" {
		t.Fatalf("wrong SSE columns: %v", s.rows)
	}
	h.click(h.App.S.Response.SSETypeFilter)
	collectionsOption(h, "update")
	h.typeInto(h.App.S.Response.SSESearch, "ready")
	if len(s.visible) != 2 || !h.shows("Showing 2 / 3") {
		t.Fatal("type filter and case-insensitive search did not intersect")
	}
	h.click(h.App.S.P3.EditorWord)
	if len(s.visible) != 1 || s.visible[0].ID != "alpha" {
		t.Fatal("whole-word search did not exclude partial matches")
	}
	h.click(h.App.S.P3.EditorCase)
	if len(s.visible) != 0 || !h.shows(h.App.S.Response.NoMatches) {
		t.Fatal("case-sensitive search did not exclude uppercase data")
	}
	h.click(h.App.S.Response.SSEClear)
	if len(s.events) != 0 || !tab.Sending || s.search != "ready" || s.filter != "update" || s.lastID != "gamma" {
		t.Fatal("clearing did not preserve the live connection, filters, or resume ID")
	}
	close(more)
	h.waitFor("new event after clear", func() bool { return h.shows("ready again") && h.shows("Showing 1 / 1") })
	if len(s.events) != 1 || s.events[0].ID != "delta" {
		t.Fatal("cleared events resurfaced")
	}
}

func TestSSEReconnectResumesFromLastEventID(t *testing.T) {
	resumed := make(chan string, 1)
	h, url := newSSEHarness(t, func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get("Last-Event-ID"); id != "" {
			resumed <- id
			flushSSE(w, "id: beta\ndata: resumed event\n\n")
			<-r.Context().Done()
			return
		}
		flushSSE(w, "id: alpha\ndata: first event\n\n")
		panic(http.ErrAbortHandler) // drop the connection after one event
	})
	h.click(h.App.S.Collections.Add)
	collectionsOption(h, h.App.S.Collections.NewRequest)
	h.typeInto(h.App.S.Request.URL, url)
	h.click(h.App.S.Request.Send)
	h.waitFor("stream failure", func() bool { return h.shows(fmt.Sprintf(h.App.S.Response.SSEError, "")) })
	h.click(h.App.S.Response.SSEClear)
	h.click(h.App.S.Response.SSEReconnect)
	select {
	case id := <-resumed:
		if id != "alpha" {
			t.Fatalf("Last-Event-ID = %q, want alpha", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reconnect did not resume the stream")
	}
	h.waitFor("resumed event", func() bool { return h.shows("resumed event") })
}
