package nodemetrics

import (
	"runtime/metrics"
	"slices"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"

	names "AtlHyper/model_v3/metrics"
)

// ownMemory 这个程序自己用着多少内存：Go 的运行时向系统要了、还没有还的。读一次不停程序，哪种系统上都是同一个意思。
// 运行时说不出来时为 0
func ownMemory() uint64 {
	samples := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(samples)
	if slices.ContainsFunc(samples, func(s metrics.Sample) bool { return s.Value.Kind() != metrics.KindUint64 }) {
		return 0
	}
	total, returned := samples[0].Value.Uint64(), samples[1].Value.Uint64()
	return total - min(returned, total)
}

// addOwnMemory 在已经写好的一份后面加一条
func addOwnMemory(out pmetric.Metrics, at pcommon.Timestamp) {
	used := ownMemory()
	if used == 0 {
		return
	}
	metric := out.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().AppendEmpty()
	metric.SetName(names.MetricAgentMemory)
	metric.SetDescription("Memory used by the AtlHyper Agent itself.")
	point := metric.SetEmptyGauge().DataPoints().AppendEmpty()
	point.SetTimestamp(at)
	point.SetDoubleValue(float64(used))
}
