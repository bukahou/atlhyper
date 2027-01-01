package infra

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

func TestGetOTelSnapshot_Found(t *testing.T) {
	otel := &cluster.OTelSnapshot{
		MetricsNodes: make([]metrics.NodeMetrics, 5),
	}
	store := &querytest.MockStoreForOverview{
		Snapshots: map[string]*cluster.ClusterSnapshot{
			"cluster-1": {OTel: otel},
		},
	}
	svc := &OTelQuery{store: store}

	result, err := svc.GetOTelSnapshot(context.Background(), "cluster-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("expected OTelSnapshot, got nil")
	}
	if result != otel {
		t.Error("expected exact same OTelSnapshot pointer from snapshot")
	}
	if len(result.MetricsNodes) != 5 {
		t.Errorf("expected 5 nodes, got %d", len(result.MetricsNodes))
	}
}

func TestGetOTelSnapshot_NoOTel(t *testing.T) {
	store := &querytest.MockStoreForOverview{
		Snapshots: map[string]*cluster.ClusterSnapshot{
			"cluster-1": {
				// OTel = nil
				Nodes: []cluster.Node{{Summary: cluster.NodeSummary{Name: "n1"}}},
			},
		},
	}
	svc := &OTelQuery{store: store}

	result, err := svc.GetOTelSnapshot(context.Background(), "cluster-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != nil {
		t.Errorf("expected nil when OTel is nil, got %+v", result)
	}
}

func TestGetOTelSnapshot_NoSnapshot(t *testing.T) {
	store := &querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{}}
	svc := &OTelQuery{store: store}

	result, err := svc.GetOTelSnapshot(context.Background(), "unknown-cluster")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != nil {
		t.Errorf("expected nil for no-snapshot, got %+v", result)
	}
}

func TestGetOTelTimeline_Delegate(t *testing.T) {
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	entries := []cluster.OTelEntry{
		{
			Timestamp: now,
			Snapshot:  &cluster.OTelSnapshot{MetricsNodes: make([]metrics.NodeMetrics, 3)},
		},
		{
			Timestamp: now.Add(-5 * time.Minute),
			Snapshot:  &cluster.OTelSnapshot{MetricsNodes: make([]metrics.NodeMetrics, 2)},
		},
	}
	store := &querytest.MockStoreForOverview{OtelTimeline: entries}
	svc := &OTelQuery{store: store}

	result, err := svc.GetOTelTimeline(context.Background(), "cluster-1", now.Add(-10*time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(result))
	}
	if len(result[0].Snapshot.MetricsNodes) != 3 {
		t.Errorf("expected first entry to have 3 nodes, got %d", len(result[0].Snapshot.MetricsNodes))
	}
}

func TestGetOTelTimeline_Empty(t *testing.T) {
	store := &querytest.MockStoreForOverview{OtelTimeline: nil}
	svc := &OTelQuery{store: store}

	result, err := svc.GetOTelTimeline(context.Background(), "cluster-1", time.Now().Add(-1*time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 透传 store 返回的 nil
	if result != nil {
		t.Errorf("expected nil for empty timeline, got %d entries", len(result))
	}
}
