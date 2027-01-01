package aiops

import "testing"

// 表里每一项都写了信号类型；类别名与叫法只写其中一个（两个都写时原文前面用一个、别处用另一个，同一项就有了两个名字）
func TestMetricSpecs_Filled(t *testing.T) {
	for name, spec := range metricSpecs {
		if spec.signal == "" {
			t.Errorf("%s 没写信号类型", name)
		}
		if spec.category != "" && spec.label != "" {
			t.Errorf("%s 同时写了类别名 %q 与叫法 %q", name, spec.category, spec.label)
		}
	}
}

// 只走确定性通道的取最高那条的分数，不看权重：写了权重会让人以为它有用
func TestMetricSpecs_DeterministicHasNoWeight(t *testing.T) {
	for entityType, metrics := range MetricWeights() {
		for name, w := range metrics {
			switch {
			case w.Channel == ChannelDeterministic && w.Weight != 0:
				t.Errorf("%s 在 %s 上只走确定性通道，不用写权重（写了 %v）", name, entityType, w.Weight)
			case w.Channel != ChannelDeterministic && w.Weight <= 0:
				t.Errorf("%s 在 %s 上要进加权和，没有写权重", name, entityType)
			}
		}
	}
}
