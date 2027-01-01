package correlator

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 选择器要求某个键为空值：带这个键且为空的 Pod 连 selects 边，没有这个键的不连
func TestBuildFromSnapshot_SelectorEmptyValueNeedsKey(t *testing.T) {
	for _, present := range []bool{false, true} {
		labels := map[string]string{"app": "checkout"}
		if present {
			labels["canary"] = ""
		}
		snap := &cluster.ClusterSnapshot{
			Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-1"}, Labels: labels}},
			Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"},
				Selector: map[string]string{"canary": ""}}},
		}
		g := BuildFromSnapshot("cluster-a", snap, nil, nil)
		linked := false
		for _, e := range g.Edges {
			if e.Type == "selects" && e.From == aiops.EntityKey("shop", "service", "checkout") && e.To == aiops.EntityKey("shop", "pod", "checkout-1") {
				linked = true
			}
		}
		if linked != present {
			t.Errorf("label present=%v: selects edge=%v", present, linked)
		}
	}
}
