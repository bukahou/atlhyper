package gateway

import (
	"net/http"
	"testing"
)

// 会向 Agent 现查的接口登记了按调用者限频（服务时序、立刻重查是访客 / 1 级就能换着名字调的两处）
func TestRoutes_AgentQueryRoutesDeclared(t *testing.T) {
	r, _ := testRouterWithSpecs(t)
	declared := map[string]bool{}
	for _, s := range r.specs {
		if s.agentQuery {
			if s.perm == "" {
				t.Errorf("%s %s：会向 Agent 现查的接口都要声明权限", s.method, s.path)
			}
			declared[s.method+" "+s.path] = true
		}
	}
	for _, want := range []string{
		"GET /api/v2/observe/traces/services/{name}/series",
		"POST /api/v2/observe/services/{namespace}/{name}/conformance/recheck",
		"POST /api/v2/observe/logs/query",
		"GET /api/v2/observe/traces",
	} {
		if !declared[want] {
			t.Errorf("%s 没登记按调用者限频", want)
		}
	}
}

// 同一个访客调这些接口超过额度：429（先限频再查权限，没权限的请求也计数）；登录的人另算；
// 阳性对照：不向 Agent 现查的接口不受这个额度影响
func TestRoutes_AgentQueryLimitedPerCaller(t *testing.T) {
	atOneMoment(t, func(t *testing.T) {
		h := testRouter(t)
		const recheck = "/api/v2/observe/services/shop/checkout/conformance/recheck?cluster_id=c1"
		for i := range agentQueryRatePerMinute {
			if got := call(t, h, http.MethodPost, recheck, 0); got != http.StatusUnauthorized {
				t.Fatalf("第 %d 次：%d，want 401（额度内照常查权限）", i+1, got)
			}
		}
		if got := call(t, h, http.MethodPost, recheck, 0); got != http.StatusTooManyRequests {
			t.Fatalf("超过额度：%d，want 429", got)
		}
		if got := call(t, h, http.MethodGet, "/api/v2/observe/traces/correlations?cluster_id=c1", 0); got != http.StatusTooManyRequests {
			t.Errorf("同一访客的额度各接口合计：%d，want 429", got)
		}
		if got := call(t, h, http.MethodGet, "/api/v2/audit/logs", 0); got != http.StatusUnauthorized {
			t.Errorf("不向 Agent 现查的接口不受影响：%d，want 401", got)
		}
		if got := call(t, h, http.MethodPost, recheck, 1); got != http.StatusForbidden {
			t.Errorf("登录的人按用户另算：%d，want 403（成员没有 traces.read）", got)
		}
	})
}
