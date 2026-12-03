package query

import (
	"regexp"
	"strings"
	"testing"
)

// dev 与 prod 共用 ClickHouse：容量的三条查询都必须带时间窗与 LIMIT，指标名只用统一名清单里的
func TestCapacityQueries_BoundedAndCatalogued(t *testing.T) {
	queries := map[string]string{
		"节点内存":      nodeMemoryDailyQuery(),
		"PVC":       volumeDailyQuery(),
		"容器用量":      containerUsageQuery(),
		"PVC 现在":    volumeNowQuery(),
		"PVC 曲线":    volumeSeriesQuery(false),
		"一个 PVC 曲线": volumeSeriesQuery(true),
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

// 套了子查询的：外层的别名不能与子查询的列同名（同名时 ClickHouse 先用同层别名，max(capacity - avail) 成了聚合套聚合，错误 184）
func TestCapacityQueries_OuterAliasesDoNotShadow(t *testing.T) {
	alias := regexp.MustCompile(`AS (\w+)`)
	for name, q := range map[string]string{
		"节点内存": nodeMemoryDailyQuery(), "PVC": volumeDailyQuery(), "PVC 现在": volumeNowQuery(),
		"PVC 曲线": volumeSeriesQuery(false),
	} {
		cut := strings.Index(q, "FROM (")
		if cut < 0 {
			t.Fatalf("%s 没有子查询", name)
		}
		inner := map[string]bool{}
		for _, m := range alias.FindAllStringSubmatch(q[cut:], -1) {
			inner[m[1]] = true
		}
		for _, m := range alias.FindAllStringSubmatch(q[:cut], -1) {
			if inner[m[1]] {
				t.Errorf("%s 的外层别名 %s 与子查询的列同名", name, m[1])
			}
		}
	}
}
