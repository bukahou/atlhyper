package snapshot

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

type fakeDrops struct {
	drops *metrics.PacketDrops
	err   error
}

func (f *fakeDrops) RecentPacketDrops(context.Context) (*metrics.PacketDrops, error) {
	return f.drops, f.err
}

// 各节点的丢包随概览带上；这一轮查不到时沿用上一份、标出来；命中缓存的轮次也带着
func TestGetOTelSnapshot_PacketDrops(t *testing.T) {
	s := newDedupService(&dedupCounters{}, nil, nil)
	if snap := s.getOTelSnapshot(t.Context()); snap.PacketDrops != nil {
		t.Errorf("没接上时不带：%+v", snap.PacketDrops)
	}
	f := &fakeDrops{drops: &metrics.PacketDrops{Nodes: []metrics.NodeDrops{{Node: "node-1", Known: true}}}}
	WithPacketDrops(f)(s)
	for name, prepare := range map[string]func(){
		"命中缓存": func() {}, "这一轮查不到": func() { f.err, s.otelDashboardCacheTime = errors.New("timeout"), time.Time{} },
	} {
		f.err, s.otelDashboardCacheTime = nil, time.Time{}
		if snap := s.getOTelSnapshot(t.Context()); snap.PacketDrops != f.drops {
			t.Fatalf("%+v", snap.PacketDrops)
		}
		prepare()
		snap := s.getOTelSnapshot(t.Context())
		if _, reused := snap.ReusedFrom(cluster.OTelSignalPacketDrops); snap.PacketDrops != f.drops || reused != (f.err != nil) {
			t.Errorf("%s：%+v %+v", name, snap.PacketDrops, snap.StaleSignals)
		}
	}
}
