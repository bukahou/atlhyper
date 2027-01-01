package snapshot

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/model/cluster"
)

type fakeIntake struct {
	intake *cluster.TelemetryIntake
	err    error
}

func (f *fakeIntake) RecentTelemetryIntake(context.Context) (*cluster.TelemetryIntake, error) {
	return f.intake, f.err
}

// 采集器收与写的情况随概览带上；命中缓存的轮次、这一轮查不到时沿用上一份，标出来
func TestGetOTelSnapshot_TelemetryIntake(t *testing.T) {
	s := newDedupService(&dedupCounters{}, nil, nil)
	if snap := s.getOTelSnapshot(t.Context()); snap.Intake != nil {
		t.Errorf("没接上时不带：%+v", snap.Intake)
	}
	f := &fakeIntake{intake: &cluster.TelemetryIntake{QueuePct: 3}}
	WithTelemetryIntake(f)(s)
	s.otelDashboardCacheTime = time.Time{}
	for _, name := range []string{"刚查的", "命中缓存", "这一轮查不到"} {
		if name == "这一轮查不到" {
			f.err, s.otelDashboardCacheTime = errors.New("timeout"), time.Time{}
		}
		snap := s.getOTelSnapshot(t.Context())
		if _, reused := snap.ReusedFrom(cluster.OTelSignalIntake); snap.Intake != f.intake || reused != (f.err != nil) {
			t.Errorf("%s：%+v %+v", name, snap.Intake, snap.StaleSignals)
		}
	}
}
