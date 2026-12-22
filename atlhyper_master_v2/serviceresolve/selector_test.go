package serviceresolve

import (
	"testing"

	k8slabels "k8s.io/apimachinery/pkg/labels"

	"AtlHyper/model_v3/cluster"
)

// 选择器的取值与 K8s 一致：每一项要求 Pod 带这个键且值相等（值为空串也要有这个键）；空选择器不选任何 Pod
var selectorCases = []struct {
	name     string
	selector map[string]string
	labels   map[string]string
	want     bool
}{
	{"有键且为空", map[string]string{"canary": ""}, map[string]string{"app": "checkout", "canary": ""}, true},
	{"没有这个键", map[string]string{"canary": ""}, map[string]string{"app": "checkout"}, false},
	{"有键但值不为空", map[string]string{"canary": ""}, map[string]string{"canary": "yes"}, false},
	{"Pod 没有标签", map[string]string{"canary": ""}, nil, false},
	{"普通键值相等", map[string]string{"app": "checkout"}, map[string]string{"app": "checkout", "pod-template-hash": "abc"}, true},
	{"普通键值不等", map[string]string{"app": "checkout"}, map[string]string{"app": "gateway"}, false},
	{"多项都满足", map[string]string{"app": "checkout", "tier": ""}, map[string]string{"app": "checkout", "tier": ""}, true},
	{"多项缺一项", map[string]string{"app": "checkout", "tier": ""}, map[string]string{"app": "checkout"}, false},
	{"空选择器", map[string]string{}, map[string]string{"app": "checkout"}, false},
	{"没有选择器", nil, map[string]string{"app": "checkout"}, false},
}

func TestPodsSelectedBy_SelectorSemantics(t *testing.T) {
	for _, c := range selectorCases {
		t.Run(c.name, func(t *testing.T) {
			snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
				{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-1"}, Labels: c.labels},
				{Summary: cluster.PodSummary{Namespace: "other", Name: "checkout-1"}, Labels: c.labels},
			}}
			got := Of(snap).PodsSelectedBy("shop", c.selector)
			if (len(got) == 1) != c.want || len(got) > 1 {
				t.Fatalf("selected %d pods, want match=%v", len(got), c.want)
			}
		})
	}
}

// 独立对照：非空选择器与 K8s 库的匹配器（Service 选择器即等值选择器）结果相同；空选择器按 ServiceSpec 的约定不选 Pod
func TestPodsSelectedBy_AgreesWithKubernetesMatcher(t *testing.T) {
	for _, c := range selectorCases {
		if len(c.selector) == 0 {
			continue
		}
		want := k8slabels.SelectorFromSet(c.selector).Matches(k8slabels.Set(c.labels))
		if want != c.want {
			t.Fatalf("%s: case expectation %v disagrees with kubernetes matcher %v", c.name, c.want, want)
		}
		snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "p"}, Labels: c.labels}}}
		if got := len(Of(snap).PodsSelectedBy("shop", c.selector)) == 1; got != want {
			t.Errorf("%s: selected=%v, kubernetes matcher=%v", c.name, got, want)
		}
	}
}
