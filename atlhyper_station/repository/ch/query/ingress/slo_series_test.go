package ingress

import (
	"strings"
	"testing"
)

// 入口按一段绝对时间、指定格宽取历史：带起止与格宽，参数个数与占位符一致
func TestIngressSeriesQuery_Bounded(t *testing.T) {
	q := buildIngressHistoryQuery(IngressSeriesTimeFilter, 300)
	if !strings.Contains(q, "INTERVAL 300 SECOND") {
		t.Errorf("格宽不是调用方给的\n%s", q)
	}
	if got, want := strings.Count(q, "?"), len(twice("2026-01-01T00:00:00Z", "2026-01-01T06:00:00Z")); got != want {
		t.Errorf("占位符 %d 个，参数 %d 个\n%s", got, want, q)
	}
	if !strings.Contains(q, "TimeUnix >= ? AND TimeUnix < ?") {
		t.Errorf("没有按起止取\n%s", q)
	}
}
