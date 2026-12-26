package k8s

import (
	"testing"

	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/cluster"
)

// 有几个容器的 Pod 各记各的内存；只有一个容器的不重复带（就是 Pod 的用量）；metrics 里没有的那个留空
func TestSetContainerMemory(t *testing.T) {
	metrics := []sdk.ContainerMetrics{{Name: "proxy", Memory: "30Mi"}, {Name: "app", Memory: "400Mi"}}
	several := []cluster.PodContainerDetail{{Name: "app"}, {Name: "proxy"}, {Name: "just-started"}}
	setContainerMemory(several, metrics)
	if several[0].MemoryUsage != "400Mi" || several[1].MemoryUsage != "30Mi" || several[2].MemoryUsage != "" {
		t.Errorf("各容器的内存：%+v", several)
	}
	one := []cluster.PodContainerDetail{{Name: "app"}}
	setContainerMemory(one, metrics[1:])
	if one[0].MemoryUsage != "" {
		t.Errorf("只有一个容器的不带：%+v", one)
	}
}
