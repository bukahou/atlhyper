package query

import (
	"testing"
	"time"
)

func TestComputeRateSeries_Normal(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	points := []rawPoint{
		{Time: base, Value: 100},
		{Time: base.Add(10 * time.Second), Value: 200},
		{Time: base.Add(20 * time.Second), Value: 400},
	}

	result := computeRateSeries(points)

	if len(result) != 2 {
		t.Fatalf("expected 2 result points, got %d", len(result))
	}
	// (200-100)/10 = 10
	if result[0].Value != 10 {
		t.Errorf("expected rate 10, got %f", result[0].Value)
	}
	// (400-200)/10 = 20
	if result[1].Value != 20 {
		t.Errorf("expected rate 20, got %f", result[1].Value)
	}
}

func TestComputeRateSeries_CounterReset(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	points := []rawPoint{
		{Time: base, Value: 500},
		{Time: base.Add(10 * time.Second), Value: 50}, // counter reset
	}

	result := computeRateSeries(points)

	if len(result) != 1 {
		t.Fatalf("expected 1 result point, got %d", len(result))
	}
	// delta < 0, use 50 as delta -> 50/10 = 5
	if result[0].Value != 5 {
		t.Errorf("expected rate 5, got %f", result[0].Value)
	}
}

func TestComputeRateSeries_TooFewPoints(t *testing.T) {
	result := computeRateSeries(nil)
	if result != nil {
		t.Error("expected nil for nil input")
	}

	result = computeRateSeries([]rawPoint{{Time: time.Now(), Value: 1}})
	if result != nil {
		t.Error("expected nil for single point")
	}
}

func TestComputeRateSeries_SameTimestamp(t *testing.T) {
	now := time.Now()
	points := []rawPoint{
		{Time: now, Value: 100},
		{Time: now, Value: 200}, // dt=0, should skip
	}

	result := computeRateSeries(points)

	if len(result) != 0 {
		t.Errorf("expected 0 points for same timestamp, got %d", len(result))
	}
}
