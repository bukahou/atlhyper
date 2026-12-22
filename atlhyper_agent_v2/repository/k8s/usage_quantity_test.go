package k8s

import (
	"testing"

	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3"
)

// Pod 用量是各容器之和：K8s 认的写法都算得上；有一个容器认不出时那一项不知道，不少算
func TestAggregateContainerMetrics_Quantities(t *testing.T) {
	cpu, mem := aggregateContainerMetrics([]sdk.ContainerMetrics{{CPU: "250000u", Memory: "65536k"}, {CPU: "1500000n", Memory: "64Ki"}})
	if cpu != "251m" || mem != "64064Ki" {
		t.Errorf("合计 %s / %s，应为 251m / 64064Ki", cpu, mem)
	}
	cpu, mem = aggregateContainerMetrics([]sdk.ContainerMetrics{{CPU: "250m", Memory: "64GB"}, {CPU: "1m", Memory: "64Ki"}})
	if cpu != "251m" || mem != "" {
		t.Errorf("一个容器的内存认不出：%s / %q，内存应为空", cpu, mem)
	}
}

// 节点用量的写法认不出时不带用量，不报 0%
func TestNodeResourceMetric_UnknownUsage(t *testing.T) {
	if m := nodeResourceMetric("2097152k", "4Gi", "8Gi", model_v3.ParseMemory); m.Usage != "2097152k" || m.UtilPct != 48.83 {
		t.Errorf("认得出的：%+v", m)
	}
	if m := nodeResourceMetric("2GB", "4Gi", "8Gi", model_v3.ParseMemory); m.Usage != "" || m.UtilPct != 0 || m.Allocatable != "4Gi" {
		t.Errorf("认不出的不带用量：%+v", m)
	}
}
