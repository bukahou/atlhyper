package query

import (
	"strings"
	"testing"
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
	}
	for name, q := range queries {
		if !strings.Contains(q.sql, "INTERVAL 300 SECOND") {
			t.Errorf("%s：格宽不是调用方给的\n%s", name, q.sql)
		}
		if got := strings.Count(q.sql, "?"); got != q.args {
			t.Errorf("%s：占位符 %d 个，参数 %d 个\n%s", name, got, q.args, q.sql)
		}
		if !strings.Contains(q.sql, "LIMIT") {
			t.Errorf("%s：没有行数上限\n%s", name, q.sql)
		}
	}
	if !strings.Contains(queries["服务之间"].sql, "t1.Timestamp >= ?") || !strings.Contains(queries["服务之间"].sql, "t2.Timestamp <= ?") {
		t.Errorf("服务之间：两边的段都要限在这一段里\n%s", queries["服务之间"].sql)
	}
}
