// metric_spec.go 一项指标的说明有哪几样、各处怎么取；每项指标填了什么见 metric_table.go

package aiops

// metricSpec 一项指标的说明。除了 signal 都可以不写，不写的按各字段注释里的缺省
type metricSpec struct {
	// source 来自哪一路；不写的不归任何一路，按新证据算。aiops 下产出的指标名都要写（见 metric_sources_test.go）
	source EvidenceSource
	// signal 证据的信号类型（Signal*），每一项都要写
	signal string
	// category 确定性异常的类别名，有原文时写在原文前面；label 统计指标的叫法。一项只写其中一个，都不写的用指标名
	category, label string
}

// SourceOfMetric 指标来自哪一路；不认得的为空串
func SourceOfMetric(metric string) EvidenceSource { return metricSpecs[metric].source }

// SignalOfMetric 登记过的指标属于哪种信号；没登记的 ok 为 false（按名字猜见 incident.SignalOf）
func SignalOfMetric(metric string) (signal string, ok bool) {
	spec, ok := metricSpecs[metric]
	return spec.signal, ok
}

// MetricLabel 指标的叫法；没登记的原样返回
func MetricLabel(name string) string {
	spec := metricSpecs[name]
	switch {
	case spec.label != "":
		return spec.label
	case spec.category != "":
		return spec.category
	}
	return name
}
