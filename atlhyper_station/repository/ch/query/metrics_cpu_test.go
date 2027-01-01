package query

import "testing"

func TestSafeDivPct(t *testing.T) {
	got := safeDivPct(3, 4)
	if got != 75 {
		t.Errorf("expected 75, got %f", got)
	}
	got = safeDivPct(1, 0)
	if got != 0 {
		t.Errorf("expected 0, got %f", got)
	}
}
