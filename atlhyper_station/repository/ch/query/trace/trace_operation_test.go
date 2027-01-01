package trace

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
)

// 一个接口的分布与一个个请求，数的和接口统计是同一批：只要这个服务、它收到请求的那一段、同一条规则认出来的操作名
func TestOperationQueries_SameRequestsAsOperationStats(t *testing.T) {
	dev := "dev"
	p := command.QueryTracesParams{Service: "checkout", Namespace: "shop", Env: &dev, Operation: "POST /orders"}
	c := querytest.NewSQLCapture(t)
	r := &traceRepository{client: c}
	_, _ = r.OperationLatency(context.Background(), p, time.Hour)
	_, _ = r.OperationRequests(context.Background(), p, 5, time.Hour)
	if len(c.Queries) != 2 {
		t.Fatalf("跑了 %d 条", len(c.Queries))
	}
	for _, q := range c.Queries {
		for _, want := range []string{"ServiceName = ?", sqlpart.ServiceNamespaceExpr("") + " = ?", sqlpart.EnvExpr("") + " = ?", OperationExpr() + " = ?", "SpanKind = " + apm.SQLSpanKindServer} {
			if !strings.Contains(q, want) {
				t.Errorf("没有按 %s 筛：%s", want, q)
			}
		}
	}
	if !strings.Contains(c.Queries[0], "countIf("+ServerFailureCond()+")") {
		t.Error("失败的算法与接口统计不同")
	}
	if q := c.Queries[1]; !strings.Contains(q, "ORDER BY Duration DESC") || strings.Contains(q, "GROUP BY") || !strings.Contains(q, "LIMIT 5") {
		t.Errorf("要按它自己那一段的耗时排、不合并整条链路：%s", q)
	}
}

func TestOperationRequests_Slice(t *testing.T) {
	base := command.QueryTracesParams{Service: "checkout", Operation: "POST /orders"}
	for name, c := range map[string]struct {
		p          func(*command.QueryTracesParams)
		want, miss []string
	}{
		"不筛":    {func(*command.QueryTracesParams) {}, nil, []string{"Duration >= ?", "Duration < ?", "StatusCode = " + apm.SQLStatusCodeError + " AND StatusCode"}},
		"一段耗时":  {func(p *command.QueryTracesParams) { p.MinDurationMs, p.MaxDurationMs = 10, 20 }, []string{"Duration >= ?", "Duration < ?"}, nil},
		"只要失败的": {func(p *command.QueryTracesParams) { p.FailedOnly = true }, []string{"AND StatusCode = " + apm.SQLStatusCodeError + " AND " + ServerFailureCond()}, []string{"Duration >= ?"}},
	} {
		p := base
		c.p(&p)
		sql := querytest.NewSQLCapture(t)
		_, _ = (&traceRepository{client: sql}).OperationRequests(context.Background(), p, 5, time.Hour)
		where := sql.Queries[0][strings.Index(sql.Queries[0], "WHERE"):]
		for _, w := range c.want {
			if !strings.Contains(where, w) {
				t.Errorf("%s：少了 %s\n%s", name, w, where)
			}
		}
		for _, m := range c.miss {
			if strings.Contains(where, m) {
				t.Errorf("%s：多了 %s", name, m)
			}
		}
	}
}
