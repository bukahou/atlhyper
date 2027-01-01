package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// loginByHour 登录每小时 10 次；fast 之后开始的那一段变慢
func loginByHour(fast time.Time) *scriptedAgent {
	return &scriptedAgent{answer: func(req *model.CreateCommandRequest) (any, error) {
		if req.Params["sub_action"] != command.TraceListOperations {
			return []apm.APMService{{Name: "auth", Namespace: "shop", SpanCount: 700}}, nil
		}
		from, _ := time.Parse(time.RFC3339, req.Params["start_time"].(string))
		to, _ := time.Parse(time.RFC3339, req.Params["end_time"].(string))
		p95 := 310.0
		if !from.Before(fast) {
			p95 = 1450
		}
		return []apm.OperationStats{
			{ServiceName: "auth", Namespace: "shop", OperationName: "GET /me", SpanCount: 600, SuccessRate: 1, P95Ms: 8},
			{ServiceName: "auth", Namespace: "shop", OperationName: "POST /login", SpanCount: int64(10 * to.Sub(from).Hours()), ErrorCount: 1, SuccessRate: 0.99, P50Ms: 200, P95Ms: p95, P99Ms: p95 + 50},
			{ServiceName: "auth", Namespace: "other", OperationName: "POST /login", SpanCount: 5000, SuccessRate: 1, P95Ms: 1},
		}, nil
	}}
}

// 「登录从什么时候开始变慢」：同一个接口换两段时间各查一次，次数与 P95 都拿得到；次数太少写明不下结论；接口名不对时列出有哪些
func TestQueryService_OperationOverTime(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Hour)
	d := Deps{Commands: loginByHour(now.Add(-6 * time.Hour)), Services: &windowPage{}}
	at := func(from, to time.Time, op string) map[string]any {
		return callDig(t, d, "query_service", `{"namespace":"shop","name":"auth","operation":"`+op+`","start":"`+from.Format(time.RFC3339)+`","end":"`+to.Format(time.RFC3339)+`"}`)
	}
	early, late := at(now.Add(-30*time.Hour), now.Add(-6*time.Hour), "POST /login"), at(now.Add(-6*time.Hour), now, "POST /login")
	before, after := firstOf(t, early, "operation"), firstOf(t, late, "operation")
	if before["requests"] != 240.0 || before["p95Ms"] != 310.0 || early["note"] != nil {
		t.Errorf("更早的一段：%v", early)
	}
	if after["requests"] != 60.0 || after["p95Ms"] != 1450.0 || after["errors"] != 1.0 || after["errorPct"] != 1.0 {
		t.Errorf("后来的一段：%v", late)
	}
	if few := at(now.Add(-time.Hour), now, "POST /login"); !strings.Contains(few["note"].(string), "只收到 10 个请求") {
		t.Errorf("次数太少要写明：%v", few)
	}
	none := at(now.Add(-time.Hour), now, "POST /signin")
	if known, _ := none["knownOperations"].([]any); none["operation"] != nil || len(known) != 2 || known[0] != "GET /me（600 次）" {
		t.Errorf("没有这个接口：%v", none)
	}
}

// releases 一次发布前后的数
type releases struct {
	asked struct {
		at        time.Time
		operation string
	}
	got *releasecompare.ReleaseOperations
}

func (r *releases) ReleaseAt(_ context.Context, _, _, _ string, _ *string, at time.Time, operation string, _ time.Duration) (*releasecompare.ReleaseOperations, error) {
	r.asked.at, r.asked.operation = at, operation
	return r.got, nil
}

// 「是不是那次发布之后变慢的」：同一个接口前后的 P95 与次数、整个服务判没判成变坏、发布改了什么都在一次结果里
func TestQueryService_ReleaseCompare(t *testing.T) {
	at := time.Date(2026, 12, 25, 1, 55, 0, 0, time.UTC)
	login := func(n int64, p95 float64) apm.OperationStats {
		return apm.OperationStats{OperationName: "POST /login", SpanCount: n, SuccessRate: 1, P95Ms: p95}
	}
	src := &releases{got: &releasecompare.ReleaseOperations{
		Release: model.ServiceRelease{At: at.Format(time.RFC3339), Change: model.ChangeItem{At: at.Format(time.RFC3339), Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/auth"},
			Detail: []byte(`{"images":[{"container":"auth","from":"registry.example.com/auth:v1.0.0-1111111","to":"registry.example.com/auth:v1.0.0-2222222"}]}`)},
			Compare: &model.ReleaseCompare{Status: model.ReleaseCompareOK, Before: &model.ReleaseWindow{Requests: 300, P95Ms: 52}, After: &model.ReleaseWindow{Requests: 310, P95Ms: 193},
				Verdict: &model.ReleaseVerdict{Status: model.ReleaseVerdictWorse}}},
		Before: releasecompare.OperationsWindow{From: at.Add(-6 * time.Hour), To: at, Operations: []apm.OperationStats{login(58, 310)}},
		After:  releasecompare.OperationsWindow{From: at, To: at.Add(time.Hour), Operations: []apm.OperationStats{login(9, 1450)}},
	}}
	d := Deps{Releases: src}
	got := callDig(t, d, "query_service", `{"namespace":"shop","name":"auth","release":"2026-12-25T10:55:00+09:00","operation":"POST /login"}`)
	if !src.asked.at.Equal(at) || src.asked.operation != "POST /login" {
		t.Errorf("时刻与接口没有传下去：%+v", src.asked)
	}
	op := firstOf(t, got, "operations")
	if op["before"].(map[string]any)["p95Ms"] != 310.0 || op["after"].(map[string]any)["requests"] != 9.0 {
		t.Errorf("接口前后：%v", op)
	}
	if note := got["note"].(string); !strings.Contains(note, "发布后只收到 9 个请求") || strings.Contains(note, "发布前只收到") {
		t.Errorf("少的一边写明：%v", note)
	}
	if svc := got["service"].(map[string]any); svc["verdict"].(map[string]any)["status"] != "worse" || svc["after"].(map[string]any)["p95Ms"] != 193.0 {
		t.Errorf("整个服务与发布卡片同一份：%v", svc)
	}
	if what := got["release"].(map[string]any)["what"].(string); !strings.Contains(what, "2222222") {
		t.Errorf("发布改了什么：%v", what)
	}
	callDig(t, d, "query_service", `{"namespace":"shop","name":"auth","release":"latest"}`)
	if !src.asked.at.IsZero() {
		t.Errorf("latest 不带时刻：%v", src.asked.at)
	}
	src.got = nil
	if _, err := digRaw(d, "query_service", `{"namespace":"shop","name":"auth","release":"latest"}`); !errors.Is(err, toolkit.ErrNotFound) {
		t.Errorf("没有这次发布：%v", err)
	}
	if _, err := digRaw(d, "query_service", `{"namespace":"shop","name":"auth","release":"昨天"}`); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("时刻写法不对：%v", err)
	}
}

// 下游的平均只有十几毫秒、偶尔一次 878 毫秒：最慢的一次给出来；没有这个数（旧版 Agent）时不给，不写 0
func TestQueryService_SlowestDownstreamCall(t *testing.T) {
	page := &detailPage{view: &model.ServiceDetailView{Service: model.ServiceRow{Name: "auth", Namespace: "shop", Traced: true},
		Callees: []model.ServiceCall{{Name: "mysql:shop", Type: "database", AvgMs: 12, P95Ms: 31, MaxMs: 878}, {Name: "redis", Type: "database", AvgMs: 1}}}}
	callees := callDig(t, Deps{Services: page}, "query_service", `{"namespace":"shop","name":"auth"}`)["callees"].([]any)
	if first := callees[0].(map[string]any); first["slowestMs"] != 878.0 || first["avgMs"] != 12.0 || first["name"] != "mysql:shop" {
		t.Errorf("%v", first)
	}
	if _, has := callees[1].(map[string]any)["slowestMs"]; has {
		t.Errorf("没有这个数时不给：%v", callees[1])
	}
}

type detailPage struct{ view *model.ServiceDetailView }

func (p *detailPage) GetServiceDetail(context.Context, string, string, string, *model.APMWindow, *string) (*model.ServiceDetailView, error) {
	return p.view, nil
}
