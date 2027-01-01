package alertcond

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

type fakeHardware struct{ troubles fakeTroubles }

func (f *fakeHardware) HardwareTroubles() aiops.MachineTroubles { return &f.troubles }

func failingHardware(sev string, codes ...string) aiops.MachineTrouble {
	h := &aiops.HardwareTrouble{Host: "nas-1", Outside: true}
	for _, code := range codes {
		h.Findings = append(h.Findings, aiops.HardwareFact{Part: "disk", Name: "sda", Code: code})
	}
	return aiops.MachineTrouble{Detector: aiops.DetectorHardwareFailing, ClusterID: "c1", Kind: aiops.EntityMachineHardware, Target: "nas-1", Value: len(codes), Severity: sev, Hardware: h}
}

// 一台一件：又多一样不另开，更要紧了升一次；说不出现在怎样时不当成好了；关掉之后不开新的
func TestHardwareFailing_Lifecycle(t *testing.T) {
	h, _, gate := machineHarness(t)
	disks := &fakeHardware{}
	h.svc.SetHardware(disks)
	disks.troubles.now = []aiops.MachineTrouble{failingHardware(severity.Medium, "wear_high")}
	h.advance(0)
	k := h.sink.kinds()
	if len(k) != 2 || k[1] != aiops.TransitionEscalated {
		t.Fatalf("要开事件：%v", k)
	}
	if tr := h.sink.transitions[1]; tr.Severity != severity.Medium || tr.SubjectKey != "_cluster/machine_hardware/nas-1" || tr.Detector.HardwareOf().Findings[0].Code != "wear_high" {
		t.Errorf("变化 %+v，检测 %+v", tr, tr.Detector)
	}
	disks.troubles.now = []aiops.MachineTrouble{failingHardware(severity.High, "failing", "wear_high")}
	h.advance(30 * time.Second)
	if tr := h.sink.transitions; len(tr) != 3 || tr[2].Kind != aiops.TransitionSeverityRaised || tr[2].IncidentID != tr[1].IncidentID {
		t.Fatalf("更要紧了只升一次：%v", h.sink.kinds())
	}
	disks.troubles = fakeTroubles{blind: true}
	h.advance(10 * time.Minute)
	if len(h.sink.kinds()) != 3 {
		t.Fatalf("看不到不当成好了：%v", h.sink.kinds())
	}
	disks.troubles = fakeTroubles{}
	h.advance(30 * time.Second)
	h.advance(machineBackHold)
	if k = h.sink.kinds(); len(k) < 4 || k[3] != aiops.TransitionRecoveryStarted {
		t.Fatalf("好了：%v", k)
	}
	gate.off[model.DetectorHardwareFailing] = true
	n := len(h.sink.kinds())
	disks.troubles.now = []aiops.MachineTrouble{{Detector: aiops.DetectorHardwareFailing, ClusterID: "c1", Kind: aiops.EntityNodeHardware, Target: "node-9", Value: 1, Severity: severity.High, Hardware: &aiops.HardwareTrouble{Host: "node-9"}}}
	h.advance(30 * time.Second)
	for _, tr := range h.sink.transitions[n:] {
		if tr.SubjectKey == "_cluster/node_hardware/node-9" {
			t.Errorf("关掉之后不开新的：%+v", tr)
		}
	}
}
