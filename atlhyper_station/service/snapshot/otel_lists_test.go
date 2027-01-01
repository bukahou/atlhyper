package snapshot

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/model/cluster"
)

// 没查到是按名字记的：两路重名时，一路没查到会把另一路查到的也换成上一份
func TestOTelLists_NamesDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, list := range otelLists {
		if list.name == "" || list.logName == "" || list.query == nil || list.take == nil {
			t.Errorf("这一行没有写全：%q %q", list.name, list.logName)
		}
		if seen[list.name] {
			t.Errorf("重名：%s", list.name)
		}
		seen[list.name] = true
	}
}

// 没查到时标出来的是这几路，随快照送出去的先后也是这样。不标的只有本进程自己数的那一路：它没有查不到
func TestOTelLists_MarkedOnes(t *testing.T) {
	want := []string{
		cluster.OTelSignalAPMServices, cluster.OTelSignalLogs, cluster.OTelSignalRuntime,
		cluster.OTelSignalNodeMetrics, cluster.OTelSignalIngressSLO, cluster.OTelSignalTopology,
		cluster.OTelSignalAPMOperations, cluster.OTelSignalRecentTraces, cluster.OTelSignalVolumes,
		cluster.OTelSignalMachines, cluster.OTelSignalMachineScripts, cluster.OTelSignalMachineContainers,
		cluster.OTelSignalIntake, cluster.OTelSignalPacketDrops,
	}
	if !slices.Equal(trackedOTelSignals, want) {
		t.Errorf("标出来的几路 %v，要 %v", trackedOTelSignals, want)
	}
}

// 服务列表带着查到它的那一轮的时刻：沿用上一份、命中缓存时是上一份的，不是现在的
func TestGetOTelSnapshot_ServicesKeepTheirTime(t *testing.T) {
	s := newListsService(&listsRepo{found: true})
	first := s.getOTelSnapshot(t.Context()).APMServicesAt
	if first.IsZero() {
		t.Fatal("查到了的没有带时刻")
	}
	if cached := s.getOTelSnapshot(t.Context()).APMServicesAt; !cached.Equal(first) {
		t.Errorf("命中缓存的时刻 %v，要 %v", cached, first)
	}
	fresh := &cluster.OTelSnapshot{APMServicesAt: first.Add(time.Minute)}
	restoreFailedFromPrev(fresh, &cluster.OTelSnapshot{APMServicesAt: first}, map[string]bool{cluster.OTelSignalAPMServices: true})
	if !fresh.APMServicesAt.Equal(first) {
		t.Errorf("沿用的时刻 %v，要 %v", fresh.APMServicesAt, first)
	}
}
