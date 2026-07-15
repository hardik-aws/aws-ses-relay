package ratelimit

import "testing"

func TestNilLimiterAllows(t *testing.T) {
	var l *Limiter
	if !l.Allow("1.2.3.4") {
		t.Errorf("nil limiter should always allow")
	}
}

func TestDisabledWhenRateNonPositive(t *testing.T) {
	if l := New(0, 5); l != nil {
		t.Errorf("expected nil limiter for rate <= 0")
	}
	if l := New(-1, 5); l != nil {
		t.Errorf("expected nil limiter for negative rate")
	}
}

func TestBurstThenBlock(t *testing.T) {
	// rate 1/sec, burst 2: first two immediate calls allowed, third blocked.
	l := New(1, 2)
	if !l.Allow("10.0.0.1") {
		t.Errorf("first call should be allowed")
	}
	if !l.Allow("10.0.0.1") {
		t.Errorf("second call (within burst) should be allowed")
	}
	if l.Allow("10.0.0.1") {
		t.Errorf("third immediate call should be blocked")
	}
}

func TestPerIPIsolation(t *testing.T) {
	l := New(1, 1)
	if !l.Allow("10.0.0.1") {
		t.Errorf("first IP first call should be allowed")
	}
	// A different IP has its own bucket and is unaffected.
	if !l.Allow("10.0.0.2") {
		t.Errorf("second IP should have its own bucket")
	}
}

func TestBurstClampedToOne(t *testing.T) {
	l := New(1, 0)
	if l.burst != 1 {
		t.Errorf("burst < 1 should clamp to 1, got %d", l.burst)
	}
}
