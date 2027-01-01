package alertcond

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

type fakeDisks struct {
	troubles fakeTroubles
	told     bool // 问过 node-1/data 时，答的是不是说过
}

func (f *fakeDisks) DiskTroubles(told func(clusterID, target string) bool) aiops.MachineTroubles {
	f.told = told("c1", "node-1/data")
	return &f.troubles
}

func fillingDisk(sev string) aiops.MachineTrouble {
	return aiops.MachineTrouble{Detector: aiops.DetectorDiskFilling, ClusterID: "c1", Kind: aiops.EntityNodeDisk, Target: "node-1/data", Value: 84, Severity: sev,
		Disk: &aiops.DiskTrouble{Host: "node-1", Mount: "/data", Role: "data", TotalBytes: 100, LeftBytes: 16, LeftPct: 16}}
}

// 快满了开一起，中；更要紧了升一次「高」，不另开；又松一点不降也不重复说；拔走了写明不是腾出来的
func TestDiskFilling_Lifecycle(t *testing.T) {
	h, source, _ := machineHarness(t)
	disks := &fakeDisks{}
	h.svc.SetDisks(disks)
	source.troubles.now = []aiops.MachineTrouble{failedScript("nightly-report", h.clock)} // 两处各看各的
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 2 || disks.told {
		t.Fatalf("只有脚本的事：%v", k)
	}
	disks.troubles.now = []aiops.MachineTrouble{fillingDisk(severity.Medium)}
	h.advance(30 * time.Second)
	k := h.sink.kinds()
	if len(k) != 4 || k[3] != aiops.TransitionEscalated {
		t.Fatalf("要开事件：%v", k)
	}
	if tr := h.sink.transitions[3]; tr.Severity != severity.Medium || tr.SubjectKey != "_cluster/node_disk/node-1/data" || tr.Detector.Disk == nil || tr.Detector.Disk.LeftBytes != 16 {
		t.Errorf("变化 %+v，检测 %+v", tr, tr.Detector)
	}
	id := h.sink.transitions[3].IncidentID
	disks.troubles.now = []aiops.MachineTrouble{fillingDisk(severity.High)}
	h.advance(30 * time.Second)
	h.advance(30 * time.Second)
	if tr := h.sink.transitions; len(tr) != 5 || tr[4].Kind != aiops.TransitionSeverityRaised || tr[4].Severity != severity.High || tr[4].PreviousSeverity != severity.Medium || tr[4].IncidentID != id || !disks.told {
		t.Fatalf("更要紧了只升一次：%v", h.sink.kinds())
	}
	disks.troubles.now = []aiops.MachineTrouble{fillingDisk(severity.Medium)}
	h.advance(30 * time.Second)
	if len(h.sink.kinds()) != 5 {
		t.Fatalf("松一点不降：%v", h.sink.kinds())
	}
	disks.troubles = fakeTroubles{blind: true}
	h.advance(10 * time.Minute)
	if len(h.sink.kinds()) != 5 {
		t.Fatalf("看不到读数时不当成好了：%v", h.sink.kinds())
	}
	disks.troubles = fakeTroubles{over: aiops.ItemOverGone}
	h.advance(30 * time.Second)
	h.advance(machineBackHold)
	tr := h.sink.transitions
	if last := tr[len(tr)-1]; len(tr) != 6 || last.Kind != aiops.TransitionRecoveryStarted || last.Detector.MachineItemOver() != aiops.ItemOverGone || last.Severity != severity.High {
		t.Fatalf("拔走了：%v", h.sink.kinds())
	}
}

// 关掉这一项检测时不开新的
func TestDiskFilling_SwitchedOff(t *testing.T) {
	h, _, gate := machineHarness(t)
	gate.off[model.DetectorDiskFilling] = true
	h.svc.SetDisks(&fakeDisks{troubles: fakeTroubles{now: []aiops.MachineTrouble{fillingDisk(severity.High)}}})
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 0 {
		t.Fatalf("关着：%v", k)
	}
}
