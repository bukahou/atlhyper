package chainsource

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

type fakeQuerier struct {
	action string
	params command.QueryParams
	ttl    time.Duration
	out    any
}

func (f *fakeQuerier) RunInto(_ context.Context, _, action string, q command.QueryParams, ttl time.Duration, out any) error {
	f.action, f.params, f.ttl = action, q, ttl
	b, _ := json.Marshal(f.out)
	return json.Unmarshal(b, out)
}

var from, to = time.Date(2026, 12, 4, 5, 0, 0, 0, time.UTC), time.Date(2026, 12, 4, 5, 30, 0, 0, time.UTC)

// 三种查询都按故障链的起止发给 Agent（与页面同一种子动作），参数能过校验
func TestAgentEvidenceReader(t *testing.T) {
	q := &fakeQuerier{out: []apm.OperationStats{{ServiceName: "web", OperationName: "GET /", ErrorCount: 3}}}
	r := NewAgentEvidenceReader(q)
	ops, err := r.Operations(context.Background(), "c1", from, to)
	p, _ := q.params.(command.QueryTracesParams)
	if err != nil || len(ops) != 1 || q.action != command.ActionQueryTraces || p.SubAction != command.TraceListOperations ||
		p.StartTime != "2026-12-04T05:00:00Z" || p.EndTime != "2026-12-04T05:30:00Z" || p.Validate() != nil {
		t.Errorf("接口统计：%+v %v %+v", ops, err, p)
	}

	q.out = []apm.DBOperationStats{{DBSystem: "mysql", DBName: "shop", Operation: "SELECT", P99Ms: 900}}
	db, err := r.DBStats(context.Background(), "c1", "shop", "web", from, to)
	p, _ = q.params.(command.QueryTracesParams)
	if err != nil || len(db) != 1 || p.SubAction != command.TraceDBStats || p.Service != "web" || p.Namespace != "shop" || p.Validate() != nil {
		t.Errorf("数据库语句统计：%+v %v %+v", db, err, p)
	}

	q.out = logmodel.QueryResult{Logs: []logmodel.Entry{{Body: "timeout"}}, Total: 1}
	logs, err := r.Logs(context.Background(), "c1", "shop", "web", from, to, 5)
	lp, _ := q.params.(command.QueryLogsParams)
	if err != nil || len(logs) != 1 || q.action != command.ActionQueryLogs || lp.Service != "web" || lp.Namespace != "shop" || lp.Limit != 5 || lp.Kind != command.LogKindApp || lp.Validate() != nil {
		t.Errorf("日志：%+v %v %+v", logs, err, lp)
	}
}

// 一个服务在一段时间里的统计（方案判服务指标用）：与服务列表同一个子动作，按命名空间 + 链路名挑；这段时间里没有它的请求时为 nil
func TestAgentEvidenceReader_ServiceStats(t *testing.T) {
	q := &fakeQuerier{out: []apm.APMService{{Name: "api", Namespace: "other", P99Ms: 1}, {Name: "api", Namespace: "shop", P99Ms: 280, SpanCount: 500, ErrorCount: 5}}}
	r := NewAgentEvidenceReader(q)
	got, err := r.ServiceStats(context.Background(), "c1", "shop", "api", nil, from, to)
	p, _ := q.params.(command.QueryTracesParams)
	if err != nil || got == nil || got.P99Ms != 280 || got.SpanCount != 500 || p.SubAction != command.TraceListServices ||
		p.StartTime != "2026-12-04T05:00:00Z" || p.EndTime != "2026-12-04T05:30:00Z" || p.Validate() != nil {
		t.Errorf("服务统计：%+v %v %+v", got, err, p)
	}
	if got, err := r.ServiceStats(context.Background(), "c1", "shop", "nope", nil, from, to); got != nil || err != nil {
		t.Errorf("没有它的请求：%+v %v", got, err)
	}
}

// 同一个命名空间与服务名几个环境都有数据：给了环境按环境取；没给环境时认不准，为 nil（不随手取第一行）
func TestPickServiceStats_ByEnvironment(t *testing.T) {
	rows := []apm.APMService{
		{Name: "api", Namespace: "shop", Environment: "dev", P99Ms: 10},
		{Name: "api", Namespace: "shop", Environment: "prod", P99Ms: 280},
		{Name: "web", Namespace: "shop", P99Ms: 5},
	}
	prod, test := "prod", "test"
	if got := pickServiceStats(rows, "shop", "api", &prod); got == nil || got.P99Ms != 280 {
		t.Errorf("按环境取：%+v", got)
	}
	if got := pickServiceStats(rows, "shop", "api", &test); got != nil {
		t.Errorf("这个环境没有请求：%+v", got)
	}
	if got := pickServiceStats(rows, "shop", "api", nil); got != nil {
		t.Errorf("几个环境、没给环境：认不准为 nil：%+v", got)
	}
	if got := pickServiceStats(rows, "shop", "web", nil); got == nil || got.P99Ms != 5 {
		t.Errorf("只有一个环境（没报环境）时与以前一样：%+v", got)
	}
}
