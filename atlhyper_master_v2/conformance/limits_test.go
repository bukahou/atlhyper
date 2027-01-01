package conformance

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 页面说法里的几个数（多久自查一次、每组名字最多几个、不认识的名字最多列几个）随体检给，取自后端的常量；
// 没有结果时（Agent 不支持、结果没到）也给，页面写「每几分钟自查一次」要用
func TestViews_CarryLimits(t *testing.T) {
	want := model.ConformanceLimits{IntervalMinutes: int(apm.ConformanceInterval / time.Minute), KeysLimit: apm.ConformanceKeysLimit, UnrecognizedLimit: UnrecognizedLimit}
	if want.IntervalMinutes <= 0 || want.KeysLimit <= 0 || want.UnrecognizedLimit <= 0 {
		t.Fatalf("常量：%+v", want)
	}
	pending := &cluster.OTelSnapshot{Conformance: &apm.ConformanceReport{WindowMinutes: 15}}
	full := &cluster.OTelSnapshot{Conformance: &apm.ConformanceReport{CheckedAt: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC), WindowMinutes: 15, Full: true,
		Services: []apm.ServiceConformance{{Namespace: "shop", Name: "gateway", Environment: "dev"}}}}
	for name, got := range map[string]model.ConformanceLimits{
		"服务：结果没到": ServiceView(pending, "shop", "gateway", nil, true, nil).Limits,
		"服务：有结果":  ServiceView(full, "shop", "gateway", nil, true, nil).Limits,
		"一览：结果没到": ListView(pending, nil, nil).Limits,
		"一览：有结果":  ListView(full, nil, nil).Limits,
	} {
		if got != want {
			t.Errorf("%s：%+v，应为 %+v", name, got, want)
		}
	}
}
