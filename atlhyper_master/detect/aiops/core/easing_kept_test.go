package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
)

// 错误日志正在回落时，这一路有一份查询失败、沿用上一份：之前记的留着，照样看得出在好转
func TestWindowAmounts_KeptWhenNotCollected(t *testing.T) {
	for name, middle := range map[string]func(*cluster.OTelSnapshot){
		"采到了": func(*cluster.OTelSnapshot) {},
		"沿用上一份": func(o *cluster.OTelSnapshot) {
			o.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalLogs}}
		},
		"没采到": func(o *cluster.OTelSnapshot) { o.LogsSummary = nil },
	} {
		var w windowAmounts
		at := linkT0
		step := func(errors int64, change func(*cluster.OTelSnapshot)) {
			otel := &cluster.OTelSnapshot{LogsSummary: &logmodel.Summary{SeverityCounts: map[string]int64{"ERROR": errors}}}
			change(otel)
			w.observe("c1", otel, at)
			at = at.Add(30 * time.Second)
		}
		for range 6 {
			step(2000, func(*cluster.OTelSnapshot) {})
		}
		step(2000, middle)
		step(700, func(*cluster.OTelSnapshot) {})
		if !w.easing("c1", "_cluster/logs/global", baseline.LogErrorMetric) {
			t.Errorf("%s：该看得出在好转", name)
		}
	}
}
