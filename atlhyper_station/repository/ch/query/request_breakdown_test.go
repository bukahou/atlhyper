package query

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/model/apm"
)

func breakdownRows(noParent uint64) *querytest.CannedRows {
	return &querytest.CannedRows{ByText: map[string][][]any{
		"AS noParent": {{uint64(400), uint64(12), noParent}},
		"ARRAY JOIN": {
			{apm.BreakdownOperation, "GET /crash", uint64(380), uint64(12), 20.123, 41.5},
			{apm.BreakdownClient, "kube-probe/1.31", uint64(390), uint64(12), 20.0, 41.5},
			{apm.AttrClientAddress.Name, "10.244.1.7", uint64(400), uint64(12), 20.0, 41.5},
		},
		"AS callerName": {{"shop", "gateway", uint64(30), uint64(2)}, {"", "", uint64(10), uint64(0)}},
	}}
}

// 请求从哪来：各取值的个数与最慢一次、上一段是哪个服务都读得出来；没有一样的取值时给空列表
func TestRequestBreakdown_Reads(t *testing.T) {
	c := breakdownRows(360)
	got, err := (&traceRepository{client: c}).GetRequestBreakdown(context.Background(), repository.RequestBreakdownQuery{Service: "probe", Since: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if got.Requests != 400 || got.Errors != 12 || got.NoParent != 360 || got.CallersOf != 40 {
		t.Errorf("合计：%+v", got)
	}
	want := []apm.RequestBreakdownValue{{Value: "kube-probe/1.31", Requests: 390, Errors: 12, P95Ms: 20, MaxMs: 41.5}}
	if len(got.Fields) != len(breakdownFields()) || got.Fields[1].Field != apm.BreakdownClient || !reflect.DeepEqual(got.Fields[1].Values, want) {
		t.Errorf("按调用方的程序名：%+v", got.Fields)
	}
	if want := []apm.RequestCaller{{Namespace: "shop", Name: "gateway", Requests: 30, Errors: 2}, {Requests: 10}}; !reflect.DeepEqual(got.Callers, want) {
		t.Errorf("上一段的服务：%+v", got.Callers)
	}

	c = breakdownRows(400) // 没有一个带上一段：不再查上一段
	if got, err = (&traceRepository{client: c}).GetRequestBreakdown(context.Background(), repository.RequestBreakdownQuery{Service: "probe", Since: time.Hour}); err != nil || len(c.Queries) != 2 || len(got.Callers) != 0 {
		t.Errorf("%d 条查询，%+v %v", len(c.Queries), got, err)
	}
}

// 每一条都带时间范围、服务与条数上限；找上一段时按这些请求的链路编号，不对整段时间的两份段表做连接；参数个数与问号对得上
func TestRequestBreakdown_QueriesBounded(t *testing.T) {
	env := "dev"
	q := repository.RequestBreakdownQuery{Service: "probe", Scope: apm.ServiceScope{Namespace: "shop", Env: &env}, Operation: "GET /crash",
		StartTime: "2026-12-25T01:00:00Z", EndTime: "2026-12-25T02:00:00Z"}
	c := breakdownRows(360)
	if _, err := (&traceRepository{client: c}).GetRequestBreakdown(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if len(c.Queries) != 3 {
		t.Fatalf("%d 条查询", len(c.Queries))
	}
	for i, sql := range c.Queries {
		if strings.Count(sql, "?") != len(c.Args[i]) {
			t.Errorf("第 %d 条：%d 个问号，%d 个参数", i, strings.Count(sql, "?"), len(c.Args[i]))
		}
		for _, must := range []string{"Timestamp >= ?", "Timestamp <= ?", "ServiceName = ?", operationExpr() + " = ?", "LIMIT ", "SpanKind = 'Server'"} {
			if !strings.Contains(sql, must) {
				t.Errorf("第 %d 条没有 %q：\n%s", i, must, sql)
			}
		}
	}
	callers := c.Queries[2]
	if strings.Count(callers, "LIMIT 2000") != 2 || !strings.Contains(callers, "TraceId IN (") {
		t.Errorf("上一段没有按最近的请求限住：\n%s", callers)
	}
	from, _ := time.Parse(time.RFC3339, q.StartTime)
	if at, ok := c.Args[2][6].(time.Time); !ok || !at.Equal(from.Add(-callerLead)) {
		t.Errorf("找上一段要往前多看一分钟：%v", c.Args[2])
	}
}
