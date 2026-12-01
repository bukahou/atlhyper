package query

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/slo"
)

func TestSubtractProbeResponses(t *testing.T) {
	items := []slo.IngressSLO{
		{ServiceKey: "shop.example.com", TotalRequests: 1000, TotalErrors: 10, StatusCodes: []slo.StatusCodeCount{{Code: "2xx", Count: 990}, {Code: "5xx", Count: 10}}},
		{ServiceKey: "api/api", TotalRequests: 200, StatusCodes: []slo.StatusCodeCount{{Code: "2xx", Count: 200}}},
		{ServiceKey: "multi/a", TotalRequests: 50},
		{ServiceKey: "multi/b", TotalRequests: 50},
		{ServiceKey: "quiet.example.com", TotalRequests: 120, StatusCodes: []slo.StatusCodeCount{{Code: "2xx", Count: 120}}},
	}
	counts := map[string]repository.ProbeResponses{
		"shop.example.com":  {Class2: 115, Class5: 5}, // 按域名统计的入口
		"api.example.com":   {Class2: 120},            // 按后端统计：经路由对上 api/api
		"multi.example.com": {Class2: 120},            // 对上两个条目：不扣
		"quiet.example.com": {Class2: 120},            // 只有探测在访问
	}
	backends := map[string][]string{"api.example.com": {"api/api"}, "multi.example.com": {"multi/a", "multi/b"}}
	SubtractProbeResponses(items, counts, backends, time.Hour)

	shop := items[0]
	if shop.TotalRequests != 880 || shop.TotalErrors != 5 || shop.StatusCodes[0].Count != 875 || shop.StatusCodes[1].Count != 5 {
		t.Errorf("域名入口：%+v", shop)
	}
	if shop.ErrorRate != 0.57 || shop.SuccessRate != 99.43 {
		t.Errorf("比率重算：%v %v", shop.ErrorRate, shop.SuccessRate)
	}
	if items[1].TotalRequests != 80 {
		t.Errorf("后端入口经路由对上：%+v", items[1])
	}
	if items[2].TotalRequests != 50 || items[3].TotalRequests != 50 {
		t.Error("对上两个条目时不扣")
	}
	if q := items[4]; q.TotalRequests != 0 || q.SuccessRate != 0 || q.RPS != 0 {
		t.Errorf("只有探测在访问的入口扣到 0：%+v", q)
	}
}

// 探测查询都带 ServiceName（走主键）、时间范围与 LIMIT
func TestProbeQueries_Bounded(t *testing.T) {
	where, args := probeWhere(ProbeMetricStatus, "c1", 15*time.Minute)
	if len(args) != 3 || args[0] != ProbeServiceName || args[2] != "c1" {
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
	if w, a := probeWhere(ProbeMetricStatus, "", time.Hour); strings.Contains(w, ProbeResourceCluster) || len(a) != 2 {
		t.Errorf("不分集群时不带集群条件：%s", w)
	}
}
