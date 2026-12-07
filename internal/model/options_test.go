package model

import "testing"

func TestRequestOptionsResolveNoTimeout(t *testing.T) {
	s := DefaultSettings()
	s.RequestTimeoutSec = NoTimeout

	inherited := (RequestOptions{}).Resolve(s)
	if inherited.TimeoutMs != NoTimeout {
		t.Fatalf("inherited TimeoutMs = %d, want %d", inherited.TimeoutMs, NoTimeout)
	}

	explicit := (RequestOptions{TimeoutMs: 2500}).Resolve(s)
	if explicit.TimeoutMs != 2500 {
		t.Fatalf("explicit TimeoutMs = %d, want 2500", explicit.TimeoutMs)
	}

	legacy := (RequestOptions{}).Resolve(Settings{RequestTimeoutSec: 0})
	if legacy.TimeoutMs != 60_000 {
		t.Fatalf("legacy TimeoutMs = %d, want 60000", legacy.TimeoutMs)
	}
}

func TestPingIntervalResolveClampsToSafeRange(t *testing.T) {
	settings := Settings{}
	for _, tc := range []struct{ in, want int }{
		{in: -1, want: 0},
		{in: 0, want: 0},
		{in: 40, want: MinPingIntervalMs},
		{in: MinPingIntervalMs, want: MinPingIntervalMs},
		{in: MaxPingIntervalMs + 1, want: MaxPingIntervalMs},
		{in: 1 << 62, want: MaxPingIntervalMs},
	} {
		if got := (RequestOptions{PingIntervalMs: tc.in}).Resolve(settings).PingIntervalMs; got != tc.want {
			t.Errorf("PingIntervalMs %d resolved to %d, want %d", tc.in, got, tc.want)
		}
	}
}
