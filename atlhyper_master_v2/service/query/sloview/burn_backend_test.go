package sloview

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	slomodel "AtlHyper/model_v3/slo"
)

// 一个入口多个后端：按请求数从多到少，一样多按名字（结果固定，燃烧率不再随遍历顺序跳）
func TestKeysByRequests(t *testing.T) {
	services := []model.ServiceSLO{{ServiceKey: "shop/b"}, {ServiceKey: "shop/a"}, {ServiceKey: "shop/c"}, {ServiceKey: "shop/d"}}
	ingress := map[string]slomodel.IngressSLO{"shop/b": {TotalRequests: 10}, "shop/a": {TotalRequests: 10}, "shop/c": {TotalRequests: 99}}
	for i := 0; i < 20; i++ {
		if got := keysByRequests(services, ingress); !slices.Equal(got, []string{"shop/c", "shop/a", "shop/b", "shop/d"}) {
			t.Fatalf("顺序：%v", got)
		}
	}
}
