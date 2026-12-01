package query

import (
	"strings"
	"testing"
)

// dev 与 prod 共用 ClickHouse：容量的三条查询都必须带时间窗与 LIMIT，指标名只用统一名清单里的
func TestCapacityQueries_BoundedAndCatalogued(t *testing.T) {
	queries := map[string]string{
		"节点内存": nodeMemoryDailyQuery(),
		"PVC":  volumeDailyQuery(),
		"容器用量": containerUsageQuery(),
	}
	for name, q := range queries {
		if !strings.Contains(q, "TimeUnix >= now() - INTERVAL ? SECOND") {
			t.Errorf("%s 查询缺时间窗:\n%s", name, q)
		}
		if !strings.Contains(q, "LIMIT ") {
			t.Errorf("%s 查询缺 LIMIT:\n%s", name, q)
		}
	}
	for _, m := range []string{KubeletVolumeAvailable, KubeletVolumeCapacity} {
		if !strings.Contains(queries["PVC"], "'"+m+"'") {
			t.Errorf("PVC 查询没用 %s", m)
		}
	}
	for _, m := range []string{KubeletContainerCPU, KubeletContainerMemory} {
		if !strings.Contains(queries["容器用量"], "'"+m+"'") {
			t.Errorf("容器用量查询没用 %s", m)
		}
	}
	if !strings.Contains(queries["PVC"], "['"+kubeletAttrPVC+"'] != ''") {
		t.Error("PVC 查询要排除不是 PVC 的卷")
	}
	q := kubeletStatsCollectedQuery()
	for _, m := range KubeletStatsMetrics {
		if !strings.Contains(q, "'"+m+"'") {
			t.Errorf("自检漏了 %s", m)
		}
	}
}

func TestNodeNameOfHost(t *testing.T) {
	ips := map[string]string{"192.0.2.10": "worker-1"}
	if nodeNameOfHost("192.0.2.10", ips) != "worker-1" || nodeNameOfHost("worker-2", ips) != "worker-2" || nodeNameOfHost("worker-3", nil) != "worker-3" {
		t.Error("标识是 IP 时换成节点名，否则原样")
	}
}
