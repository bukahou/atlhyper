package sqlpart

import (
	"math"
	"testing"
)

func TestClamp(t *testing.T) {
	if Clamp(5, 0, 10) != 5 {
		t.Error("in range value should be unchanged")
	}
	if Clamp(-1, 0, 10) != 0 {
		t.Error("below min should return min")
	}
	if Clamp(15, 0, 10) != 10 {
		t.Error("above max should return max")
	}
}

func TestRoundTo(t *testing.T) {
	v := RoundTo(3.14159, 2)
	if math.Abs(v-3.14) > 0.001 {
		t.Errorf("expected 3.14, got %f", v)
	}
}
