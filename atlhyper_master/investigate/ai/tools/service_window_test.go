package tools

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// windowPage 服务详情页那一份：给了时间窗时用窗口里的服务统计（与真实的查询层同一个约定）
type windowPage struct{ got *model.APMWindow }

func (p *windowPage) GetServiceDetail(_ context.Context, _, ns, name string, win *model.APMWindow, _ *string) (*model.ServiceDetailView, error) {
	p.got = win
	v := &model.ServiceDetailView{Service: model.ServiceRow{Name: name, Namespace: ns, Traced: true, P95Ms: 57.78}}
	if win != nil {
		for _, s := range win.Services {
			if s.Name == name && s.Namespace == ns {
				v.Service.P95Ms = s.P95Ms
			}
		}
	}
	return v, nil
}

// agentWindow Agent 按时间窗给的服务统计
type agentWindow struct{ recordingRunner }

func (a *agentWindow) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, d time.Duration) (*command.Result, error) {
	a.recordingRunner.ExecuteCommandSync(ctx, req, d)
	var out any = []apm.APMService{{Name: "gateway", Namespace: "shop", P95Ms: 55.34}}
	if req.Params["sub_action"] == command.TraceTopology {
		out = apm.Topology{}
	}
	b, _ := json.Marshal(out)
	return &command.Result{Success: true, Output: string(b)}, nil
}

// 「最近 1 小时慢不慢」：与服务页顶栏选 1 小时发给 Agent 的是同一组参数（apmwindow 一处），拿到同一个 P95；指令带下发者
func TestQueryServiceWindowSameAsPage(t *testing.T) {
	runner := &agentWindow{}
	page := &windowPage{}
	reg := toolkit.NewRegistry()
	reg.Register(serviceTools(Deps{Services: page, Commands: runner, ToolTimeout: time.Second})...)
	out, err := execTool(context.Background(), reg, "c1", allowAll, "query_service", `{"namespace":"shop","name":"gateway","time_range":"1h"}`)
	if err != nil {
		t.Fatalf("query_service 1h：%v", err)
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(out), &got)
	if got["p95Ms"] != 55.34 || got["window"] != "最近 1 小时" || page.got == nil {
		t.Errorf("要用 1 小时窗口的统计：%v", got)
	}
	want, _, _ := apmwindow.Window("1h", "", "")
	subs := map[string]bool{}
	for _, req := range runner.reqs {
		var p command.QueryTracesParams
		if err := command.ParseParams(req.Params, &p); err != nil || p.TimeWindow != *want || req.Source != command.SourceAI {
			t.Errorf("与页面的时间窗不同：%+v（页面 %+v）", p, *want)
		}
		if req.Issuer != testInvocation().Issuer {
			t.Errorf("%s 没带下发者：%+v", p.SubAction, req)
		}
		subs[p.SubAction] = true
	}
	if !subs[command.TraceListServices] || !subs[command.TraceTopology] || !subs[command.TraceListOperations] {
		t.Errorf("与服务详情页同样查服务、拓扑、接口：%v", subs)
	}
	// 不给时间：照旧快照的最近 15 分钟，不经 Agent
	runner.reqs = nil
	if _, err := execTool(context.Background(), reg, "c1", allowAll, "query_service", `{"namespace":"shop","name":"gateway"}`); err != nil || len(runner.reqs) != 0 || page.got != nil {
		t.Errorf("默认窗口不经 Agent：%v %d", err, len(runner.reqs))
	}
	if _, err := execTool(context.Background(), reg, "c1", allowAll, "query_service", `{"namespace":"shop","name":"gateway","time_range":"bogus"}`); err == nil {
		t.Error("写法不对的时间要拒绝")
	}
}
