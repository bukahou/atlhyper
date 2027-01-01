package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/severity"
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

// 确定全断的不看风险到没到升级那条线：只有「没就绪」一个信号的，风险凑不到
func TestAllDown_EscalatesWhateverTheRisk(t *testing.T) {
	f := newFixture(t)
	for range 14 { // 两分多钟
		f.evaluate(allDownRisk(0.3))
		f.clock.Advance(10 * time.Second)
	}
	f.wantKinds(aiops.TransitionCreated, aiops.TransitionEscalated)
	low := newFixture(t)
	for range 40 { // 没确定全断的照旧不升级
		low.evaluate(selfRisk("shop/deployment/cart", 0.3))
		low.clock.Advance(10 * time.Second)
	}
	low.wantKinds(aiops.TransitionCreated)
}
