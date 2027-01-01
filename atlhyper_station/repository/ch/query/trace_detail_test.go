package query

import "testing"

func TestParseDurationNanos(t *testing.T) {
	// 1 second = 1e9 nanos = 1000 ms
	v := parseDurationNanos(1_000_000_000)
	if v != 1000 {
		t.Errorf("expected 1000ms, got %f", v)
	}

	// 500 microseconds = 500000 nanos = 0.5 ms
	v = parseDurationNanos(500_000)
	if v != 0.5 {
		t.Errorf("expected 0.5ms, got %f", v)
	}
}
