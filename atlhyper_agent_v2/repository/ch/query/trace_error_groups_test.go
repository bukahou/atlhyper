package query

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
)

// dev / prod 共用 ClickHouse：错误合并的每条查询都要带时间范围与 LIMIT，只看出错的 span
func TestErrorGroupQueries_Bounded(t *testing.T) {
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	q := repository.ErrorGroupsQuery{From: from, To: from.Add(time.Hour), Service: "checkout", Operation: "POST /checkout", Group: true}
	where, args := errorGroupsWhere(q, q.From, q.To)
	if len(args) != 6 {
		t.Fatalf("起止 + 服务 + 操作 + 类型 + 对端 共 6 个参数：%v", args)
	}
	baseline, bargs := errorBaselineSQL(q, q.From, q.To, 7)
	if len(bargs) != 7*2+4 {
		t.Errorf("过去 7 天每天一段起止 + 4 个筛选：%d", len(bargs))
	}
	queries := map[string]string{
		"分组":   errorGroupsSQL(where),
		"分桶":   errorSeriesSQL(where, 60),
		"样例":   errorSamplesSQL(where, 3),
		"同一时段": baseline,
		"请求数":  errorRequestsSQL(),
		"分布":   errorDimensionsSQL(where),
	}
	for name, sql := range queries {
		if !strings.Contains(sql, "LIMIT") {
			t.Errorf("%s：没有 LIMIT\n%s", name, sql)
		}
		if !strings.Contains(sql, "Timestamp >= ?") || !strings.Contains(sql, "Timestamp < ?") {
			t.Errorf("%s：没有时间范围\n%s", name, sql)
		}
		if name != "请求数" && !strings.Contains(sql, "StatusCode = 'Error'") {
			t.Errorf("%s：没有只看出错的 span\n%s", name, sql)
		}
	}
	// 按服务 + 类型 + 操作分组，⛔ 不按信息文字
	for _, name := range []string{"分组", "分桶", "同一时段"} {
		sql := queries[name]
		groupBy := sql[strings.Index(sql, "GROUP BY"):]
		if strings.Contains(groupBy, "StatusMessage") || strings.Contains(groupBy, "msg") || !strings.Contains(groupBy, errorGroupByCol) {
			t.Errorf("%s：分组键不对\n%s", name, groupBy)
		}
	}
}

func TestErrorGroupStep(t *testing.T) {
	cases := map[time.Duration]int{15 * time.Minute: 60, time.Hour: 60, 6 * time.Hour: 300, 24 * time.Hour: 1800, 7 * 24 * time.Hour: 10800}
	for w, want := range cases {
		if got := errorGroupStep(w); got != want {
			t.Errorf("%s：%d，期望 %d", w, got, want)
		}
		if n := int(w / (time.Duration(errorGroupStep(w)) * time.Second)); n > 120 {
			t.Errorf("%s：%d 个桶太多", w, n)
		}
	}
}

// 样例请求的根：按 TraceId 精确查、带时间范围与 LIMIT（共用 ClickHouse）
func TestSampleRootsSQL_Bounded(t *testing.T) {
	q := sampleRootsSQL(3)
	for _, want := range []string{"TraceId IN (?, ?, ?)", "Timestamp >= ?", "Timestamp < ?", "LIMIT 3", "GROUP BY TraceId", "AS candParent"} {
		if !strings.Contains(q, want) {
			t.Errorf("缺 %q\n%s", want, q)
		}
	}
}
