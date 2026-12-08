package gui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/request"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	maxSSEEvents = 64
	maxSSEBytes  = 128 << 10
)

func (t *Tab) isSSE() bool {
	if t.Request.URL != "" && t.Request.URL == t.sseURL {
		return true
	}
	for _, header := range t.Request.Headers {
		if header.Disabled || !strings.EqualFold(strings.TrimSpace(header.Key), "Accept") {
			continue
		}
		for value := range strings.SplitSeq(header.Value, ",") {
			mediaType, _, _ := strings.Cut(value, ";")
			if strings.EqualFold(strings.TrimSpace(mediaType), "text/event-stream") {
				return true
			}
		}
	}
	return false
}

type sseSender interface {
	SendSSE(context.Context, model.Request, []model.KV, request.SSEObserver) (model.Response, error)
}

type ssePlanSender struct {
	sender  sseSender
	stream  *sseMailbox
	partial *model.Response
}

func (s *ssePlanSender) Send(ctx context.Context, req model.Request, vars []model.KV) (model.Response, error) {
	opened := false
	response, err := s.sender.SendSSE(ctx, req, vars, request.SSEObserver{
		Opened: func(statusCode int) {
			opened = true
			s.stream.open(statusCode)
		},
		Event: s.stream.push,
	})
	if opened && err != nil {
		s.partial = &response
	}
	return response, err
}

type sseRowKind uint8

const (
	sseData sseRowKind = iota
	sseOpened
	sseCanceled
	sseEnded
	sseWarning
)

type sseRow struct {
	request.SSEEvent
	kind     sseRowKind
	number   int
	at       time.Time
	interval time.Duration
}

func (e sseRow) size() int { return len(e.Type) + len(e.ID) + len(e.Data) }

type sseBatch struct {
	status   int
	events   []sseRow
	overflow bool
	lastID   string
	openedAt time.Time
	lastAt   time.Time
}

// sseMailbox retains a rolling window, even if the worker outpaces the UI.
// The ring and single pending wake are updated under the same lock as snapshots.
type sseMailbox struct {
	mu                 sync.Mutex
	ready              chan struct{}
	rows               [maxSSEEvents]sseRow
	head, count, bytes int
	number, status     int
	lastID             string
	openedAt, lastAt   time.Time
	overflow, closed   bool
}

func (m *sseMailbox) notify() {
	select {
	case m.ready <- struct{}{}:
	default:
	}
}

func (m *sseMailbox) open(statusCode int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed {
		m.status = statusCode
		m.openedAt = time.Now()
		m.lastAt = m.openedAt
		m.notify()
	}
}

func (m *sseMailbox) push(event request.SSEEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	m.number++
	row := sseRow{SSEEvent: event, number: m.number, at: time.Now()}
	if !m.lastAt.IsZero() {
		row.interval = row.at.Sub(m.lastAt)
	}
	m.lastAt = row.at
	size := row.size()
	if size > maxSSEBytes {
		// The parser has a lower per-event limit; guard alternate senders too.
		m.overflow = true
		m.notify()
		return
	}
	for m.count == maxSSEEvents || size > maxSSEBytes-m.bytes {
		m.bytes -= m.rows[m.head].size()
		m.rows[m.head] = sseRow{}
		m.head = (m.head + 1) % maxSSEEvents
		m.count--
		m.overflow = true
	}
	m.lastID = row.ID
	m.rows[(m.head+m.count)%maxSSEEvents] = row
	m.bytes += size
	m.count++
	m.notify()
}

func (m *sseMailbox) snapshot(reuse []sseRow, closed bool) sseBatch {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case <-m.ready:
	default:
	}
	// Copy in arrival order, without sharing mutable ring storage with the UI.
	clear(reuse)
	end := min(m.head+m.count, maxSSEEvents)
	rows := append(reuse[:0], m.rows[m.head:end]...)
	rows = append(rows, m.rows[:m.count-(end-m.head)]...)
	if closed {
		m.closed = true
		clear(m.rows[:])
		m.head, m.count, m.bytes = 0, 0, 0
	}
	return sseBatch{status: m.status, events: rows, overflow: m.overflow, lastID: m.lastID, openedAt: m.openedAt, lastAt: m.lastAt}
}

func (m *sseMailbox) clearLog() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.rows[:])
	m.head, m.count, m.bytes = 0, 0, 0
	m.overflow = false
	m.openedAt, m.lastAt = time.Time{}, time.Time{}
	return m.lastID
}

type sseState struct {
	mailbox    *sseMailbox
	wake       *ui.EffectState[struct{}, int]
	sequence   int
	status     int
	events     []sseRow
	lastID     string
	filter     string
	search     string
	matchCase  bool
	wholeWord  bool
	types      []string
	rows       ui.TableRows
	visible    []sseRow
	table      ui.TableState
	detail     sseRow
	detailOpen bool
	overflow   bool
	draftURL   string
	openedAt   time.Time
	lastAt     time.Time
	canceledAt time.Time
	finishedAt time.Time
	err        error
}

func newSSEState() *sseState {
	mailbox := &sseMailbox{ready: make(chan struct{}, 1)}
	return &sseState{mailbox: mailbox, wake: ui.NewEffect[struct{}, int](func(ctx context.Context) (struct{}, error) {
		select {
		case <-ctx.Done():
			return struct{}{}, ctx.Err()
		case <-mailbox.ready:
			return struct{}{}, nil
		}
	})}
}

func (a *App) declareSSE(c ui.C, t *Tab) *sseMailbox {
	if t.sse == nil {
		if _, ok := a.Svc.Requests.(sseSender); !ok {
			return nil
		}
		t.sse = newSSEState()
		t.sse.draftURL = t.Request.URL
	}
	stream := t.sse
	if _, _, ok := stream.wake.Take(); ok {
		stream.adopt(stream.mailbox.snapshot(stream.events, false))
		stream.sequence++
	}
	if stream.status != 0 {
		t.sseURL = stream.draftURL
	}
	ui.Effect(c.Part("sse"), stream.wake, stream.sequence)
	return stream.mailbox
}

func (s *sseState) adopt(batch sseBatch) {
	if batch.status != 0 {
		s.status = batch.status
	}
	s.events, s.lastID = batch.events, batch.lastID
	s.openedAt, s.lastAt = batch.openedAt, batch.lastAt
	s.overflow = s.overflow || batch.overflow
}

func (s *sseState) clearLog() {
	if s.mailbox != nil {
		s.lastID = s.mailbox.clearLog()
	}
	s.events, s.visible, s.rows = nil, nil, nil
	s.detail, s.detailOpen = sseRow{}, false
	s.overflow = false
	s.openedAt, s.lastAt, s.canceledAt, s.finishedAt = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	s.table.Select(-1)
	s.table.Scroll.ScrollTo(0)
}

func (s *sseState) release() {
	if s.mailbox != nil {
		s.adopt(s.mailbox.snapshot(s.events, true))
		s.mailbox, s.wake = nil, nil
	}
}

func (s *sseState) finish(err error) {
	s.release()
	s.overflow = s.overflow || errors.Is(err, request.ErrSSELimit)
	s.finishedAt, s.err = time.Now(), err
}

// sseReconnect resends the stream, forwarding the last event ID so the server
// can resume from where the previous connection stopped.
func (a *App) sseReconnect(t *Tab) {
	lastID := t.sse.lastID
	if lastID == "" {
		a.Send(t)
		return
	}
	for _, row := range t.Request.Headers {
		if !row.Disabled && strings.EqualFold(strings.TrimSpace(row.Key), "Last-Event-ID") {
			a.Send(t)
			return
		}
	}
	t.Request.Headers = append(t.Request.Headers, model.KV{Key: "Last-Event-ID", Value: lastID})
	a.Send(t)
	t.Request.Headers = t.Request.Headers[:len(t.Request.Headers)-1]
}

func (a *App) responseSSE(c ui.C, t *Tab) {
	s := t.sse
	labels := a.S.Response
	a.sseLog(c.Part("sse-log"), t)
	if s.detailOpen {
		ui.ModalWith(c.Part("sse-detail"), &s.detailOpen, labels.SSEDetail, ui.ModalSpec{Width: 640}, func() {
			ui.Scroll(c).FillWidth().MaxHeight(Space6 * 16).Scrollbars().Children(func() {
				ui.Column(c).FillWidth().Gap(Space2).Children(func() {
					if s.detail.kind == sseData {
						ui.Wrap(c, fmt.Sprintf(labels.SSEEventType, s.detail.Type)).Muted()
					}
					if s.detail.ID != "" {
						ui.Wrap(c, fmt.Sprintf(labels.SSEEventID, s.detail.ID)).Muted()
					}
					ui.Wrap(c, s.detail.Data).Mono()
				})
			})
		}, func() {
			if ui.Button(c, labels.Copy).Icon(icons.Copy).Outline().Clicked() {
				a.responseCopy(c, s.detail.Data)
			}
			if ui.Button(c, a.S.WebSocket.Close).Clicked() {
				s.detailOpen = false
			}
		})
	}
}

func (a *App) prepareSSERows(s *sseState) {
	labels := a.S.Response
	marker := func(kind sseRowKind, at, previous time.Time, text string) sseRow {
		row := sseRow{kind: kind, number: -int(kind), at: at, SSEEvent: request.SSEEvent{Data: text}}
		if !previous.IsZero() {
			row.interval = max(0, at.Sub(previous))
		}
		return row
	}
	selected := 0
	if row := s.table.Selected(); row >= 0 && row < len(s.visible) {
		selected = s.visible[row].number
	}
	query := strings.TrimSpace(s.search)
	clear(s.visible)
	clear(s.rows)
	s.visible, s.rows = s.visible[:0], s.rows[:0]
	appendRow := func(event sseRow) {
		if s.filter != "" && s.filter != event.Type {
			return
		}
		if query != "" && len(editorMatchBytes(event.Data, query, s.matchCase, s.wholeWord)) == 0 &&
			len(editorMatchBytes(event.ID, query, s.matchCase, s.wholeWord)) == 0 &&
			len(editorMatchBytes(event.Type, query, s.matchCase, s.wholeWord)) == 0 {
			return
		}
		interval := "—"
		if event.interval >= time.Second {
			interval = fmt.Sprintf("+%.2f s", event.interval.Seconds())
		} else if event.interval > 0 {
			interval = "+" + strconv.FormatInt(event.interval.Milliseconds(), 10) + " ms"
		}
		preview := strings.ReplaceAll(strings.ReplaceAll(event.Data, "\r", ""), "\n", " ")
		if len(preview) > 240 {
			preview = strings.ToValidUTF8(preview[:240], "") + "…"
		}
		s.rows = append(s.rows, []string{"", event.at.Format("15:04:05.000"), interval, preview})
		s.visible = append(s.visible, event)
	}
	if !s.openedAt.IsZero() {
		appendRow(marker(sseOpened, s.openedAt, time.Time{}, labels.SSEConnected))
	}
	for _, event := range s.events {
		appendRow(event)
	}
	if !s.canceledAt.IsZero() {
		appendRow(marker(sseCanceled, s.canceledAt, s.lastAt, labels.SSECanceled))
	} else if !s.finishedAt.IsZero() {
		kind, text := sseEnded, labels.SSEEnded
		switch {
		case errors.Is(s.err, context.DeadlineExceeded):
			kind, text = sseWarning, labels.SSETimedOut
		case s.err != nil:
			kind, text = sseWarning, fmt.Sprintf(labels.SSEError, s.err.Error())
		}
		appendRow(marker(kind, s.finishedAt, s.lastAt, text))
	}
	s.table.Select(slices.IndexFunc(s.visible, func(event sseRow) bool { return event.number == selected }))
}

func (a *App) sseLog(c ui.C, t *Tab) {
	s := t.sse
	labels, columns, theme := a.S.Response, a.S.WebSocket, c.Theme()
	clear(s.types)
	s.types = append(s.types[:0], "")
	if s.filter != "" {
		s.types = append(s.types, s.filter)
	}
	for _, event := range s.events {
		if !slices.Contains(s.types, event.Type) {
			s.types = append(s.types, event.Type)
		}
	}
	slices.Sort(s.types[1:])
	ui.Row(c).FillWidth().Shrink(0).Gap(Space2).Items(ui.Center).Children(func() {
		if ui.Select(c, &s.filter, s.types, func(kind string) string {
			if kind == "" {
				return columns.All
			}
			return kind
		}).Label(labels.SSETypeFilter).Width(Space6 * 5).Changed() {
			s.table.Select(-1)
		}
		if ui.TextField(c, &s.search, labels.SSESearch, labels.SSESearch).Grow(1).MaxWidth(Space6 * 11).MinWidth(Space6 * 4).Changed() {
			s.table.Select(-1)
		}
		a.editorFindToggle(c, "Cc", a.S.P3.EditorCase, s.matchCase, func() {
			s.matchCase = !s.matchCase
			s.table.Select(-1)
		})
		a.editorFindToggle(c, "W", a.S.P3.EditorWord, s.wholeWord, func() {
			s.wholeWord = !s.wholeWord
			s.table.Select(-1)
		})
		if ui.Button(c, labels.SSEClear).Icon(icons.Trash2).Ghost().IconOnly().Tooltip(labels.SSEClear).Disabled(len(s.events) == 0 && s.openedAt.IsZero() && s.canceledAt.IsZero() && s.finishedAt.IsZero()).Clicked() {
			s.clearLog()
		}
		ui.Spacer(c)
		if t.Sending && ui.Button(c, labels.SSEDisconnect).Ghost().Clicked() {
			a.Cancel(t)
		} else if !t.Sending && s.err != nil && ui.Button(c, labels.SSEReconnect).Ghost().Icon(icons.RefreshCw).Clicked() {
			c.After(func() { a.sseReconnect(t) })
		}
	})
	if s.overflow {
		ui.Paragraph(c, labels.SSEOverflow, 0).Color(a.palette.Warning)
	}
	a.prepareSSERows(s)
	followMessageTable(&s.table, len(s.rows), theme.Metrics.ControlHeight)
	table := ui.Table(c, &s.table, ui.TableSpec{
		Rows: ui.ID(c.Part("rows")).Scope(), Headers: []string{columns.Type, columns.Time, columns.Interval, columns.Content},
		Columns:     []components.TableColumn{{Width: Space6 * 2}, {Width: Space6 * 5}, {Width: Space6 * 4}, {}},
		FitHeadings: true,
		Source:      &s.rows, RowHeight: theme.Metrics.ControlHeight, FontSize: theme.Metrics.FontSizeS, CellPadding: Space2,
		Scrollbar: ui.ID(c.Part("scroll")), ScrollbarLabel: labels.SSEEvents,
		HorizontalScrollbar: ui.ID(c.Part("columns")), HorizontalScrollbarLabel: columns.Content,
	}).FillWidth().Basis(0).Grow(1).MinHeight(0).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Clip()
	if row, ok := table.RowClicked(); ok && row >= 0 && row < len(s.visible) {
		s.table.Select(row)
		s.detail, s.detailOpen = s.visible[row], true
	}
	table = table.Hit(ui.ID(c.Part("menu")), labels.SSEDetail).DrawOver(func(d *ui.DrawContext) {
		body := d.Rect
		body.Y += theme.Metrics.ControlHeight
		body.Height -= theme.Metrics.ControlHeight
		d.Canvas.Clip(body)
		defer d.Canvas.Unclip()
		for i, event := range s.visible {
			rect, ok := s.table.CellRect(i, 0)
			if !ok {
				continue
			}
			icon, color := icons.Download, theme.Success
			switch event.kind {
			case sseOpened:
				icon, color = icons.CircleCheck, theme.Success
			case sseCanceled, sseEnded:
				icon, color = icons.CircleX, theme.MutedForeground
			case sseWarning:
				icon, color = icons.TriangleAlert, a.palette.Warning
			}
			size := float32(compactIconSize)
			d.Canvas.DrawIcon(icon, gfx.Rect{X: rect.X + (rect.Width-size)/2, Y: rect.Y + (rect.Height-size)/2, Width: size, Height: size}, d.Fade(color))
		}
	})
	ui.ContextMenu(c, table, func(menu *ui.MenuItems) {
		row := s.table.Selected()
		valid := row >= 0 && row < len(s.visible)
		if menu.Item(labels.Copy).Disabled(!valid).Clicked() {
			a.responseCopy(c, s.visible[row].Data)
		}
		if menu.Item(labels.SSEDetail).Disabled(!valid).Clicked() {
			s.detail, s.detailOpen = s.visible[row], true
		}
	})
	ui.Row(c).FillWidth().Shrink(0).Gap(Space2).Items(ui.Center).Children(func() {
		if len(s.visible) == 0 {
			empty := labels.SSEEmpty
			if len(s.events) > 0 || !s.openedAt.IsZero() || !s.canceledAt.IsZero() || !s.finishedAt.IsZero() {
				empty = labels.NoMatches
			}
			ui.Text(c, empty).Muted().FontSize(theme.Metrics.FontSizeS)
		}
		ui.Spacer(c)
		ui.Textf(c, labels.SSECount, len(s.visible), len(s.events)).Muted().FontSize(theme.Metrics.FontSizeS)
	})
}
