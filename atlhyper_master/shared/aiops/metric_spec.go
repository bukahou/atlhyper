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
	// level 现在的数怎么写；不写的写不出数
	level levelSpec
	// sigmaFloor σ 的下限（见 UsualSigma）；不写的按平时值的比例（UsualSigmaFloorRatio），平时值是 0 的（计数类）下限也是 0，一变就算异常
	sigmaFloor func(ema float64) float64
	// onlyHigherIsWorse 只有比平时高才算不好；不写的比平时高、比平时低都算
	onlyHigherIsWorse bool
	// limit 固定的线，与读数同一个单位：达到就算异常，不看平时（见 AbsoluteThreshold）；不写的没有这条线
	limit float64
	// weights 在哪种实体上算局部风险时的权重与通道（算法见 detect/aiops/risk）；不写的按那里的缺省
	weights metricWeights
}

// metricWeights 实体类型 → 权重与通道
type metricWeights map[string]MetricWeight

// MetricWeight 一项指标在一种实体上算局部风险时的权重与通道
type MetricWeight struct {
	// Weight 在统计通道的加权和里占多少；只走确定性通道的取最高那条的分数、不看权重，不写
	Weight  float64
	Channel MetricChannel
}

// MetricChannel 指标算局部风险时走哪个通道
type MetricChannel int

const (
	ChannelStatistical   MetricChannel = iota // 统计通道（EMA 连续指标）
	ChannelDeterministic                      // 确定性通道（确定性直注指标）
	ChannelBoth                               // 双通道（同时参与统计和确定性）
)

// levelSpec 一项指标现在的数怎么写：单位，与读数换成这个单位要乘的倍数；fixed 是按固定的线判的（那时的「基线」是那条线，不是平时）
type levelSpec struct {
	unit  UsualUnit
	times float64
	fixed bool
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

// MetricWeights 各种实体上每项指标的权重与通道（实体类型 → 指标名 → 权重）
func MetricWeights() map[string]map[string]MetricWeight {
	byEntity := map[string]map[string]MetricWeight{}
	for metric, spec := range metricSpecs {
		for entityType, weight := range spec.weights {
			if byEntity[entityType] == nil {
				byEntity[entityType] = map[string]MetricWeight{}
			}
			byEntity[entityType][metric] = weight
		}
	}
	return byEntity
}
