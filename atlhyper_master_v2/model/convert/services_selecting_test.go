package convert

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

// 工作负载抽屉里「选中它的 Service」：选择器要求的键 Pod 模板上没有时不算选中，即使要求的值是空串
func TestServicesSelecting_EmptyValueNeedsKey(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Services: []cluster.Service{
		{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout-canary"}, Selector: map[string]string{"app": "checkout", "canary": ""}},
		{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}},
	}}
	names := func(labels map[string]string) []string {
		var out []string
		for _, r := range servicesSelecting(snap, "shop", labels) {
			out = append(out, r.Name)
		}
		return out
	}
	if got := names(map[string]string{"app": "checkout"}); len(got) != 1 || got[0] != "checkout" {
		t.Errorf("without the key: %v, want [checkout]", got)
	}
	if got := names(map[string]string{"app": "checkout", "canary": ""}); len(got) != 2 {
		t.Errorf("with the empty-valued key: %v, want both", got)
	}
}
