// Package netlog keeps a bounded in-memory log of HTTP network events
// (request/response headers, connection phase timelines, and error diagnostics).
package netlog

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
)

// DefaultCapacity is the maximum number of network events retained in memory.
const DefaultCapacity = 500

// Event records one HTTP transport exchange or failure.
type Event struct {
	ID                                          string
	At                                          time.Time
	Method                                      model.Method
	URL                                         string
	StatusCode                                  int
	Status                                      string
	Duration                                    time.Duration
	Size                                        int64
	ProxyUsed                                   string
	TLSVerified                                 bool
	ClientCertUsed                              bool
	CookieManaged                               bool
	RequestHeaders                              []model.KV
	ResponseHeaders                             []model.KV
	Timeline                                    []model.Phase
	Error                                       string
	ErrorCategory                               string
	Proto                                       string
	Conn                                        model.ConnFacts
	Options                                     model.RequestOptions
	BodyMode                                    model.BodyMode
	EnabledParams, TotalParams                  int
	RequestURL                                  string
	RequestMethod                               model.Method
	RequestBody, ResponseBody                   string
	RequestBodyBytes                            int64
	RequestBodyTruncated, ResponseBodyTruncated bool
	RequestBodyBinary, ResponseBodyBinary       bool
	RequestHeadersObserved                      bool
	Redirects                                   []model.RedirectHop
}

// Log is a thread-safe bounded ring buffer of network events, returned newest first.
type Log struct {
	mu       sync.RWMutex
	capacity int
	events   []Event
}

// New creates a Log retaining at most capacity events (DefaultCapacity if <= 0).
func New(capacity int) *Log {
	if capacity <= 0 {
		capacity = DefaultCapacity
	}
	return &Log{capacity: capacity}
}

// Add records an event, assigning ID, At, and ErrorCategory when empty, and
// returns the event's ID.
func (l *Log) Add(e Event) string {
	if l == nil {
		return ""
	}
	if e.ID == "" {
		e.ID = storage.NewID()
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	if e.ErrorCategory == "" {
		e.ErrorCategory = CategorizeError(e.StatusCode, e.Error)
	}
	e.RequestHeaders = slices.Clone(e.RequestHeaders)
	e.ResponseHeaders = slices.Clone(e.ResponseHeaders)
	e.Timeline = slices.Clone(e.Timeline)
	e.Redirects = slices.Clone(e.Redirects)
	e.Conn.DNSAddrs = slices.Clone(e.Conn.DNSAddrs)

	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append([]Event{e}, l.events...)
	if len(l.events) > l.capacity {
		l.events = l.events[:l.capacity]
	}
	return e.ID
}

// List returns a copy of all recorded events, newest first.
func (l *Log) List() []Event {
	if l == nil {
		return nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Clone(l.events)
}

// Get returns the retained event with id, if any.
func (l *Log) Get(id string) (Event, bool) {
	if l == nil || id == "" {
		return Event{}, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, e := range l.events {
		if e.ID == id {
			return e, true
		}
	}
	return Event{}, false
}

// Clear removes all recorded events.
func (l *Log) Clear() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = nil
}

// CategorizeError classifies a response status or transport error into a
// stable diagnostic category.
func CategorizeError(statusCode int, errMsg string) string {
	lower := strings.ToLower(strings.TrimSpace(errMsg))
	if lower != "" {
		switch {
		case strings.Contains(lower, "context canceled") || strings.Contains(lower, "canceled"):
			return "canceled"
		case strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out"):
			return "timeout"
		case strings.Contains(lower, "proxy") || strings.Contains(lower, "socks"):
			return "proxy"
		case strings.Contains(lower, "tls") || strings.Contains(lower, "x509") || strings.Contains(lower, "certificate"):
			return "tls"
		case strings.Contains(lower, "no such host") || strings.Contains(lower, "lookup ") || strings.Contains(lower, "dns"):
			return "dns"
		case strings.Contains(lower, "connection refused") || strings.Contains(lower, "actively refused"):
			return "refused"
		default:
			return "network"
		}
	}
	if statusCode >= 500 {
		return "http_5xx"
	}
	if statusCode >= 400 {
		return "http_4xx"
	}
	return ""
}
