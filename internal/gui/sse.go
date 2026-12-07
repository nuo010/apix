package gui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/request"
	"github.com/vivaui/viva/ui"
)

const (
	maxSSEEvents = 64
	maxSSEBytes  = 128 << 10
)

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

type sseRow struct {
	request.SSEEvent
	number int
}

func (e sseRow) size() int { return len(e.Type) + len(e.ID) + len(e.Data) }

type sseBatch struct {
	status   int
	events   []sseRow
	overflow bool
}

// sseMailbox retains a rolling window, even if the worker outpaces the UI.
// The ring and single pending wake are updated under the same lock as snapshots.
type sseMailbox struct {
	mu                 sync.Mutex
	ready              chan struct{}
	rows               [maxSSEEvents]sseRow
	head, count, bytes int
	number, status     int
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
	row := sseRow{SSEEvent: event, number: m.number}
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
	return sseBatch{status: m.status, events: rows, overflow: m.overflow}
}

type sseState struct {
	mailbox      *sseMailbox
	wake         *ui.EffectState[struct{}, int]
	sequence     int
	status       int
	events       []sseRow
	selected     int // pinned event number; zero follows the newest event
	overflow     bool
	disconnected bool
	failed       bool
	timedOut     bool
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
	}
	stream := t.sse
	if _, _, ok := stream.wake.Take(); ok {
		stream.adopt(stream.mailbox.snapshot(stream.events, false))
		stream.sequence++
	}
	ui.Effect(c.Part("sse"), stream.wake, stream.sequence)
	return stream.mailbox
}

func (s *sseState) adopt(batch sseBatch) {
	if batch.status != 0 {
		s.status = batch.status
	}
	s.events = batch.events
	if len(s.events) > 0 && s.selected < s.events[0].number {
		s.selected = 0
	}
	s.overflow = s.overflow || batch.overflow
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
	s.failed = err != nil && !errors.Is(err, request.ErrSSELimit)
	s.timedOut = errors.Is(err, context.DeadlineExceeded)
}

// sseReconnect resends the stream, forwarding the last event ID so the server
// can resume from where the previous connection stopped.
func (a *App) sseReconnect(t *Tab) {
	lastID := ""
	if t.sse != nil && len(t.sse.events) > 0 {
		lastID = t.sse.events[len(t.sse.events)-1].ID
	}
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
	theme := c.Theme()
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		if t.Response == nil {
			ui.Text(c, strconv.Itoa(s.status)).Bold().Color(a.palette.StatusColor(theme, s.status))
			ui.Text(c, labels.SSEEvents).Bold()
		}
		switch {
		case t.Sending:
			ui.Text(c, labels.SSEConnected).Color(theme.Primary)
			ui.Spacer(c)
			if ui.Button(c, labels.SSEDisconnect).Ghost().Clicked() {
				a.Cancel(t)
			}
		case s.disconnected:
			ui.Text(c, labels.SSEDisconnected).Muted()
		case s.timedOut:
			ui.Text(c, labels.SSETimedOut).Color(a.palette.Warning)
		case s.failed:
			ui.Text(c, labels.SSEFailed).Color(theme.Danger)
		default:
			ui.Text(c, labels.SSEEnded).Muted()
		}
		if s.failed || s.timedOut {
			ui.Spacer(c)
			if ui.Button(c, labels.SSEReconnect).Ghost().Icon(icons.RefreshCw).Clicked() {
				c.After(func() { a.sseReconnect(t) })
			}
		}
	})
	if s.overflow {
		ui.Paragraph(c, labels.SSEOverflow, 0).Color(a.palette.Warning)
	}
	if len(s.events) == 0 {
		ui.Text(c, labels.SSEEmpty).Muted()
		return
	}
	ui.Row(c).FillWidth().Grow(1).Gap(Space2).Children(func() {
		latest := s.events[len(s.events)-1]
		event := latest
		ui.Scroll(c).Width(Space6 * 6).FillHeight().Scrollbars().Children(func() {
			for i := len(s.events) - 1; i >= 0; i-- {
				row := s.events[i]
				label := fmt.Sprintf(labels.SSEEventNumber, row.number)
				button := ui.Button(c.KeyInt(row.number), label).FillWidth()
				if row.number != s.selected && (s.selected != 0 || row.number != latest.number) {
					button.Ghost()
				}
				if button.Clicked() {
					s.selected = row.number
					if row.number == latest.number {
						s.selected = 0
					}
					event = row
				} else if row.number == s.selected {
					event = row
				}
			}
		})
		ui.Divider(c).Vertical()
		ui.Scroll(c.KeyInt(event.number)).Grow(1).FillHeight().Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Gap(Space2).Children(func() {
				ui.Paragraph(c, fmt.Sprintf(labels.SSEEventType, event.Type), 0).FillWidth().Muted()
				if event.ID != "" {
					ui.Paragraph(c, fmt.Sprintf(labels.SSEEventID, event.ID), 0).FillWidth().Muted()
				}
				ui.Paragraph(c, event.Data, 0).FillWidth().Mono()
			})
		})
	})
}
