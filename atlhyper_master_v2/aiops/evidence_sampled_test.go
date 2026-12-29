package aiops

import (
	"testing"

	"AtlHyper/model_v3/apm"
)

// 一成链路的服务收到 18 个、一共约 180 个请求：不是低流量
func TestIsLowTrafficService_Sampled(t *testing.T) {
	for _, c := range []struct {
		row  apm.APMService
		want bool
	}{
		{apm.APMService{SpanCount: 18}, true},
		{apm.APMService{SpanCount: 18, Weight: 10}, false},
		{apm.APMService{SpanCount: 2, Weight: 10}, true},
		{apm.APMService{}, false},
	} {
		if got := IsLowTrafficService(c.row); got != c.want {
			t.Errorf("收到 %d 个、一个抵 %v 个：低流量 = %v", c.row.SpanCount, c.row.Weight, got)
		}
	}
}
