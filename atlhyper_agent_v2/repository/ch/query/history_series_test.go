package query

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/common/metricnames"
)

// 按一段绝对时间、指定格宽取历史：都带起止、格宽与行数上限（dev / prod 共用 ClickHouse），参数个数与占位符一致
func TestHistorySeriesQueries_Bounded(t *testing.T) {
	start, end := "2026-01-01T00:00:00Z", "2026-01-01T06:00:00Z"
	t1, args := traceTimeCondition("t1.Timestamp", 0, start, end)
	t2, _ := traceTimeCondition("t2.Timestamp", 0, start, end)
	conds, _ := traceTimeCondition("Timestamp", 0, start, end)
	queries := map[string]struct {
		sql  string
		args int
	}{
		"服务之间": {edgeSeriesServiceQuery(300, t1, t2), 2*len(args) + 2},
		"调用一侧": {edgeSeriesClientQuery(300, conds), len(args) + 2},
		"入口":   {buildIngressHistoryQuery(ingressSeriesTimeFilter, 300), len(twice(start, end))},
	}
	for name, q := range queries {
		if !strings.Contains(q.sql, "INTERVAL 300 SECOND") {
			t.Errorf("%s：格宽不是调用方给的\n%s", name, q.sql)
		}
		if got := strings.Count(q.sql, "?"); got != q.args {
			t.Errorf("%s：占位符 %d 个，参数 %d 个\n%s", name, got, q.args, q.sql)
		}
		if name != "入口" && !strings.Contains(q.sql, "LIMIT") {
			t.Errorf("%s：没有行数上限\n%s", name, q.sql)
		}
	}
	if !strings.Contains(queries["服务之间"].sql, "t1.Timestamp >= ?") || !strings.Contains(queries["服务之间"].sql, "t2.Timestamp <= ?") {
		t.Errorf("服务之间：两边的段都要限在这一段里\n%s", queries["服务之间"].sql)
	}
	if !strings.Contains(queries["入口"].sql, "TimeUnix >= ? AND TimeUnix < ?") {
		t.Errorf("入口：没有按起止取\n%s", queries["入口"].sql)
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
