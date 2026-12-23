package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
)

func allDownRisk(r float64) *aiops.SubjectRisk {
	sr := selfRisk("shop/deployment/cart", r)
	sr.AllDown = true
	return sr
}

// 确定全断的：开立照旧等两分钟，开了之后不再等五分钟
func TestAllDown_EscalatesRightAfterOpening(t *testing.T) {
	f := newFixture(t)
	f.evaluate(allDownRisk(0.55))
	f.clock.Advance(time.Minute)
	f.evaluate(allDownRisk(0.55))
	f.wantKinds()
	f.clock.Advance(time.Minute)
	f.evaluate(allDownRisk(0.55))
	f.wantKinds(aiops.TransitionCreated)
	f.clock.Advance(10 * time.Second)
	f.evaluate(allDownRisk(0.55))
	f.wantKinds(aiops.TransitionCreated, aiops.TransitionEscalated)
	if e := f.sm.GetEntry(testCluster, "shop/deployment/cart"); e.Severity != severity.High {
		t.Errorf("严重度 %q，应为 high：全断至少是高", e.Severity)
	}
}

// 风险没到升级那条线的：照旧不升级
func TestAllDown_LowRiskStillWaits(t *testing.T) {
	f := newFixture(t)
	for range 40 { // 400 秒
		f.evaluate(allDownRisk(0.4))
		f.clock.Advance(10 * time.Second)
	}
	f.wantKinds(aiops.TransitionCreated)
}
