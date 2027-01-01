package query

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/common/metricnames"
)

// 探测查询都带 ServiceName（走主键）、时间范围与 LIMIT
func TestProbeQueries_Bounded(t *testing.T) {
	where, args := probeWhere(metricnames.ProbeMetricStatus, "c1", 15*time.Minute)
	if len(args) != 3 || args[0] != metricnames.ProbeServiceName || args[2] != "c1" {
		t.Errorf("参数：%v", args)
	}
	for name, q := range map[string]string{
		"attempts": buildProbeAttemptsQuery(where, 5),
		"phases":   buildProbePhasesQuery(where),
		"cert":     buildProbeCertQuery(where),
		"buckets":  buildProbeBucketCountQuery(where, 1800),
		"bphases":  buildProbeBucketPhaseQuery(where, 1800),
		"resp":     buildProbeResponsesQuery(where),
	} {
		for _, must := range []string{"ServiceName = ?", "MetricName = ?", "TimeUnix >= now() - INTERVAL 900 SECOND", "LIMIT"} {
			if !strings.Contains(q, must) {
				t.Errorf("%s 缺 %q：%s", name, must, q)
			}
		}
	}
	if w, a := probeWhere(metricnames.ProbeMetricStatus, "", time.Hour); strings.Contains(w, metricnames.ProbeResourceCluster.Name) || len(a) != 2 {
		t.Errorf("不分集群时不带集群条件：%s", w)
	}
}

// 累计 → 每桶，最后一格是超出最后边界的
func TestPerBucket(t *testing.T) {
	got := perBucket([]uint64{3, 3, 10}, 12)
	if len(got) != 4 || got[0] != 3 || got[1] != 0 || got[2] != 7 || got[3] != 2 {
		t.Errorf("%v", got)
	}
}

// 按集群取时新旧集群属性都认：新写的 k8s.cluster.name 优先，旧数据（改版前写的 atlhyper.cluster_id）照样认得出，集群只占一个参数
func TestProbeWhere_ClusterAttrNewAndOld(t *testing.T) {
	const want = "if(ResourceAttributes['k8s.cluster.name'] != '', ResourceAttributes['k8s.cluster.name'], ResourceAttributes['atlhyper.cluster_id']) = ?"
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	w1, a1 := probeWhere(metricnames.ProbeMetricStatus, "cluster-a", time.Hour)
	w2, a2 := probeRangeWhere(metricnames.ProbeMetricStatus, "cluster-a", repository.ProbeRange{From: from, To: from.Add(time.Hour)})
	for i, where := range []string{w1, w2} {
		args := [][]any{a1, a2}[i]
		if !strings.Contains(where, want) {
			t.Errorf("新旧集群属性都认、新的优先：%s", where)
		}
		if strings.Count(where, "?") != len(args) || args[len(args)-1] != "cluster-a" {
			t.Errorf("参数与占位对不上：%s %v", where, args)
		}
	}
	// 阳性对照：不分集群时两种属性都不带
	if w, _ := probeWhere(metricnames.ProbeMetricStatus, "", time.Hour); strings.Contains(w, "k8s.cluster.name") || strings.Contains(w, "atlhyper.cluster_id") {
		t.Errorf("不分集群：%s", w)
	}
}

// 探测给了起止就按这一段取（外部一行只取事件那一段），没给照旧最近 since
func TestProbeRangeWhere(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	where, args := probeRangeWhere(metricnames.ProbeMetricStatus, "c1", repository.ProbeRange{From: from, To: from.Add(time.Hour)})
	if !strings.Contains(where, "TimeUnix >= ? AND TimeUnix < ?") || strings.Contains(where, "now()") || len(args) != 5 || strings.Count(where, "?") != len(args) {
		t.Errorf("按起止：%s %v", where, args)
	}
	where, args = probeRangeWhere(metricnames.ProbeMetricStatus, "c1", repository.ProbeRange{Since: time.Hour})
	if !strings.Contains(where, "now() - INTERVAL 3600 SECOND") || strings.Count(where, "?") != len(args) {
		t.Errorf("按 since：%s %v", where, args)
	}
}
