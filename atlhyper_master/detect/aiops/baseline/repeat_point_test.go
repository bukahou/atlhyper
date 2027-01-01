package baseline

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 同一份读数再到（Repeat）：沿用上一次的判定、不学（计数与 EMA 不变）；从没学过的不出结果、也不建状态
func TestUpdate_RepeatPointKeepsLastVerdictWithoutLearning(t *testing.T) {
	m := NewStateManager(nil)
	const key = "shop/service/checkout"
	for i := 0; i < aiops.ColdStartMinCount+5; i++ {
		m.Update("cluster-a", []aiops.MetricDataPoint{{EntityKey: key, MetricName: "apm_rps", Value: 1}})
	}
	fresh := m.Update("cluster-a", []aiops.MetricDataPoint{{EntityKey: key, MetricName: "apm_rps", Value: 500}})
	if len(fresh) != 1 || !fresh[0].IsAnomaly {
		t.Fatalf("对照：突增应判为异常：%+v", fresh)
	}
	before := *m.GetStates("cluster-a", key).States[0]

	again := m.Update("cluster-a", []aiops.MetricDataPoint{{EntityKey: key, MetricName: "apm_rps", Value: 500, Repeat: true}})
	if len(again) != 1 || again[0] != fresh[0] {
		t.Errorf("重复的读数应沿用上一次的判定：%+v", again)
	}
	after := *m.GetStates("cluster-a", key).States[0]
	if after.Count != before.Count || after.EMA != before.EMA || after.Variance != before.Variance {
		t.Errorf("重复的读数不应学进基线：之前 %+v，之后 %+v", before, after)
	}

	if got := m.Update("cluster-a", []aiops.MetricDataPoint{{EntityKey: "shop/service/gateway", MetricName: "apm_rps", Value: 9, Repeat: true}}); len(got) != 0 {
		t.Errorf("没学过的重复读数不应出结果：%+v", got)
	}
	if b := m.GetStates("cluster-a", "shop/service/gateway"); b != nil && len(b.States) > 0 {
		t.Errorf("没学过的重复读数不应建状态：%+v", b.States)
	}
}
