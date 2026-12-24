package netlog

import (
	"testing"
	"time"

	"github.com/apix/apix/internal/model"
)

func TestLogBoundedAndCategorization(t *testing.T) {
	l := New(2)
	l.Add(Event{Method: model.MethodGet, URL: "https://a.test", StatusCode: 200, Duration: 10 * time.Millisecond})
	l.Add(Event{Method: model.MethodPost, URL: "https://b.test", Error: "context deadline exceeded"})
	l.Add(Event{Method: model.MethodGet, URL: "https://c.test", StatusCode: 502})

	list := l.List()
	if len(list) != 2 {
		t.Fatalf("len = %d, want 2", len(list))
	}
	if list[0].URL != "https://c.test" || list[0].ErrorCategory != "http_5xx" {
		t.Fatalf("newest = %+v", list[0])
	}
	if list[1].URL != "https://b.test" || list[1].ErrorCategory != "timeout" {
		t.Fatalf("second = %+v", list[1])
	}

	if got := CategorizeError(0, "x509: certificate signed by unknown authority"); got != "tls" {
		t.Fatalf("tls category = %q", got)
	}
	if got := CategorizeError(0, "dial tcp: lookup bad.invalid: no such host"); got != "dns" {
		t.Fatalf("dns category = %q", got)
	}
	if got := CategorizeError(0, "connect: connection refused"); got != "refused" {
		t.Fatalf("refused category = %q", got)
	}
	if got := CategorizeError(404, ""); got != "http_4xx" {
		t.Fatalf("4xx category = %q", got)
	}

	l.Clear()
	if len(l.List()) != 0 {
		t.Fatal("Clear did not empty log")
	}
}
