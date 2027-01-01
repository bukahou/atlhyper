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
