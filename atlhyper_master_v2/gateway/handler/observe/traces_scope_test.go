package observe

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 链路列表按命名空间 / 环境筛（默认窗口）：快照这段时间里同名的服务只有所选的那一个时照旧读快照（不多查 ClickHouse）；
// 别的命名空间或环境里还有同名的服务时经 Agent 查、带上命名空间与环境
func TestTracesList_ScopeUsesAgentOnlyWhenNameShared(t *testing.T) {
	otel := &cluster.OTelSnapshot{
		APMServices: []apm.APMService{
			{Name: "checkout", Namespace: "shop"},
			{Name: "checkout", Namespace: "shop-b"},
			{Name: "gateway", Namespace: "shop"},
		},
		RecentTraces: []apm.TraceSummary{{TraceId: "t1", Services: []string{"gateway"}}, {TraceId: "t2", Services: []string{"checkout"}}},
	}
	for name, c := range map[string]struct {
		query     string
		agent     bool
		namespace string
		env       any
	}{
		"同名的只有它：读快照":            {query: "service=gateway&namespace=shop"},
		"同名的只有它、带空的环境：读快照":      {query: "service=gateway&namespace=shop&env="},
		"阳性对照：两个命名空间同名：查 Agent": {query: "service=checkout&namespace=shop", agent: true, namespace: "shop"},
		"只给环境、别的环境里有同名：查 Agent": {query: "service=checkout&env=dev", agent: true, env: "dev"},
		"不分范围：照旧读快照":            {query: "service=checkout"},
	} {
		ops := &paramsOps{}
		rec := httptest.NewRecorder()
		NewObserveHandler(ops, otelStub{otel: otel}).TracesList(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces?cluster_id=c1&"+c.query, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if got := len(ops.sent) > 0; got != c.agent {
			t.Errorf("%s：查 Agent = %v，要 %v", name, got, c.agent)
			continue
		}
		if !c.agent {
			if !strings.Contains(rec.Body.String(), `"traceId"`) {
				t.Errorf("%s：快照里的链路：%s", name, rec.Body)
			}
			continue
		}
		p := ops.sent[0]
		if c.namespace != "" && p["namespace"] != c.namespace {
			t.Errorf("%s：命名空间 %v", name, p)
		}
		if c.env != nil && p["env"] != c.env {
			t.Errorf("%s：环境 %v", name, p)
		}
		if p["since"] != "15m" {
			t.Errorf("%s：与快照同一个时间窗：%v", name, p)
		}
	}
}
