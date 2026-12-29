package query

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/slo"
)

// 按格的计数：相邻两个样本之间的增量记在后一个样本所在的格，跨格的那一段不丢 ——
// 各格相加才等于整个窗口的计数（窗口的计数只丢第一个样本之前的那一段）
func TestIngressHistoryQuery_KeepsIncrementsAcrossBuckets(t *testing.T) {
	for name, q := range map[string]string{
		"快照的历史": buildIngressHistoryQuery("AND TimeUnix >= now() - INTERVAL 3600 SECOND", 300),
		"按起止取":  buildIngressHistoryQuery(ingressSeriesTimeFilter, 300),
	} {
		idx := strings.Index(q, "(PARTITION BY ResourceAttributes")
		if idx < 0 {
			t.Fatalf("%s：没有 PARTITION BY", name)
		}
		end := strings.Index(q[idx:], "ORDER BY")
		if end < 0 {
			t.Fatalf("%s：PARTITION BY 后没有 ORDER BY", name)
		}
		if clause := q[idx : idx+end]; strings.Contains(clause, "toStartOfInterval") {
			t.Errorf("%s：取前一个样本时按格分区，每格开头那一段增量丢了：\n%s", name, clause)
		}
	}
}

// 按状态码类别累加：5xx 记进错误，4xx 单独记（调用方的问题，不算错误），其余只算请求数
func TestHistoryCounts_ByStatusClass(t *testing.T) {
	var c historyCounts
	for _, row := range []struct {
		class string
		n     int64
	}{{"2", 10}, {"4", 3}, {"5", 2}, {"3", 1}, {"5", 0}, {"4", -1}} {
		c.add(row.class, row.n)
	}
	at := time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	p := c.point(at, "shop/web", 3600)
	if p.TotalRequests != 16 || p.TotalErrors != 2 || p.ClientErrors != 3 {
		t.Fatalf("请求 / 5xx / 4xx：%d / %d / %d，want 16 / 2 / 3", p.TotalRequests, p.TotalErrors, p.ClientErrors)
	}
	if p.ErrorRate != 12.5 || p.Availability != 87.5 || !p.Timestamp.Equal(at) || p.ServiceKey != "shop/web" {
		t.Errorf("错误率 / 可用性 / 时刻 / 键：%+v", p)
	}
}

// 历史的每一段按确切的 5xx 个数扣探测（不从四舍五入后的错误率反推），4xx 同样扣掉探测收到的 4xx
func TestSubtractProbeHistory_ExactCounts(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	items := []slo.IngressSLO{{ServiceKey: "shop.example.com"}}
	// 10 万个请求里 3 个 5xx：错误率四舍五入后是 0，反推会把这 3 个当成 0 个
	points := []slo.SLOHistoryPoint{{Timestamp: t0, ServiceKey: "shop.example.com", TotalRequests: 100000, TotalErrors: 3, ClientErrors: 50, ErrorRate: 0, Availability: 100}}
	slot := repository.ProbeSlot{Host: "shop.example.com", At: t0}
	got := SubtractProbeHistory(points, items, map[repository.ProbeSlot]repository.ProbeResponses{slot: {Class2: 10, Class4: 5, Class5: 1}}, nil, nil, 6*time.Hour)
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	p := got[0]
	if p.TotalRequests != 99984 || p.TotalErrors != 2 || p.ClientErrors != 45 {
		t.Errorf("扣完 请求 / 5xx / 4xx：%d / %d / %d，want 99984 / 2 / 45", p.TotalRequests, p.TotalErrors, p.ClientErrors)
	}
}
