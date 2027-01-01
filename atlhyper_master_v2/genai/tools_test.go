package genai

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

var selfService = model.ServiceIdentity{Name: "atlhyper-controller", Namespace: "atlhyper-dev", Environment: "dev"}

func ownTools() []model.GenAIOwnTool {
	return []model.GenAIOwnTool{{Name: "query_logs", MCP: true}, {Name: "query_cluster", MCP: true}, {Name: "draw_figure"}, {Name: "submit_report", Report: true}}
}

// selfCall AtlHyper 自己的一次调用
func selfCall(trace, agent string, tools ...apm.GenAIToolUse) apm.GenAICallRow {
	r := row(trace, selfService.Name, agent, "", t0.Add(time.Hour), 2, 100, 0, 10, 1000)
	r.Namespace, r.Environment = selfService.Namespace, selfService.Environment
	r.ToolUses = append([]apm.GenAIToolUse{}, tools...)
	for _, u := range tools {
		r.Tools += len(u.DurationsMs)
	}
	return r
}

func toolsFixture() *apm.GenAICallList {
	other := row("o1", "assistant", "helper", "", t0.Add(time.Hour), 1, 10, 0, 1, 100)
	other.ToolUses = []apm.GenAIToolUse{{Name: "search_docs", DurationsMs: []float64{30}}}
	other.Tools = 1
	return &apm.GenAICallList{Calls: []apm.GenAICallRow{
		selfCall("a1", apm.GenAIAgentIncidentAnalysis,
			apm.GenAIToolUse{Name: "query_cluster", DurationsMs: []float64{100, 200, 300}, Errors: map[string]int{apm.ToolErrorNotFound: 1}, ResultChars: 4000, Sized: 2},
			apm.GenAIToolUse{Name: "submit_report", DurationsMs: []float64{1}}),
		selfCall("a2", apm.GenAIAgentInvestigate, apm.GenAIToolUse{Name: "query_cluster", DurationsMs: []float64{400}, Errors: map[string]int{"timeout": 1}},
			apm.GenAIToolUse{Name: "renamed_tool", DurationsMs: []float64{5}}),
		selfCall("a3", apm.GenAIAgentInvestigate),
		selfCall("b1", apm.GenAIAgentBackground), // 摘要从不调工具：不算进「每次调查」
		other,
	}}
}

func toolNamed(t *testing.T, tools *model.GenAITools, name string) model.GenAIToolItem {
	t.Helper()
	for _, it := range slices.Concat(tools.Items, tools.Unused) {
		if it.Name == name {
			return it
		}
	}
	t.Fatalf("没有 %s：%+v", name, tools.Items)
	return model.GenAIToolItem{}
}

// 每个工具：次数、按类别的出错、P50 / P95、结果大小、哪种用途在用、每次调查平均几次；没被用过的也列（次数 0、快慢与大小不知道）
func TestBuildTools(t *testing.T) {
	mcp := []model.GenAIMCPCall{
		{Tool: "query_logs", DurationMs: 40, Count: 3, ResultChars: 600, Sized: 3},
		{Tool: "query_logs", ErrorType: apm.ToolErrorInvalidParams, DurationMs: 2, Count: 1},
		{Tool: "query_cluster", DurationMs: 50, Count: 2, ResultChars: 200, Sized: 1},
	}
	got := BuildTools(toolsFixture(), true, model.GenAIUsesFilter{}, selfService, ownTools(), mcp)
	if got.Traces != model.GenAIToolTracesOK || !got.MCPCounted {
		t.Fatalf("%+v", got)
	}
	qc := toolNamed(t, got, "query_cluster")
	if qc.Calls != 6 || qc.Kind != model.GenAIToolCurrent || !qc.MCP || got.Items[0].Name != "query_cluster" {
		t.Errorf("次数（调查 4 次 + MCP 2 次），多的在前：%+v", qc)
	}
	if qc.ErrorCount != 2 || len(qc.Errors) != 2 {
		t.Errorf("出错按类别：%+v", qc.Errors)
	}
	for _, e := range qc.Errors {
		if e.Returned != (e.Code == apm.ToolErrorNotFound) {
			t.Errorf("退回给模型的与真的出错要分开：%+v", e)
		}
	}
	if *qc.P50Ms != 100 || *qc.P95Ms != 400 {
		t.Errorf("P50 / P95 按每一次算（50、50、100、200、300、400）：%v %v", *qc.P50Ms, *qc.P95Ms)
	}
	if *qc.AvgResultChars != 1400 { // (4000 + 200) / 3
		t.Errorf("平均结果大小只算记下了的几次：%v", *qc.AvgResultChars)
	}
	if len(qc.Uses) != 3 || qc.Uses[0].Use.Key != apm.GenAIAgentIncidentAnalysis || qc.Uses[0].Calls != 3 || qc.Uses[1].Use.Key != model.GenAIToolMCPUse || qc.Uses[1].Calls != 2 {
		t.Errorf("哪种用途在用：%+v", qc.Uses)
	}
	if qc.Investigations != 3 || qc.UsedIn != 2 || *qc.PerInvestigation != 1.3 {
		t.Errorf("每次调查平均几次（4 次 ÷ 3 次调查，摘要不算）：%+v", qc)
	}
	ql := toolNamed(t, got, "query_logs")
	if ql.Calls != 4 || ql.ErrorCount != 1 || !ql.Errors[0].Returned || *ql.PerInvestigation != 0 || ql.UsedIn != 0 || *ql.P95Ms != 40 {
		t.Errorf("只经 MCP 用过的：%+v", ql)
	}
	if len(got.Unused) != 1 || slices.ContainsFunc(got.Items, func(it model.GenAIToolItem) bool { return it.Calls == 0 }) {
		t.Errorf("没被用过的另放：%d 个", len(got.Unused))
	}
	df := toolNamed(t, got, "draw_figure")
	if df.Calls != 0 || df.P50Ms != nil || df.P95Ms != nil || df.AvgResultChars != nil || df.MCP || df.Uses == nil || df.Errors == nil || *df.PerInvestigation != 0 {
		t.Errorf("没被用过的也列，快慢与大小是不知道：%+v", df)
	}
	if k := toolNamed(t, got, "submit_report").Kind; k != model.GenAIToolReport {
		t.Errorf("交报告的：%s", k)
	}
	if k := toolNamed(t, got, "renamed_tool").Kind; k != model.GenAIToolOther {
		t.Errorf("已经不在清单上的：%s", k)
	}
	sd := toolNamed(t, got, "search_docs")
	if sd.Kind != model.GenAIToolOther || sd.Service != "assistant" || sd.AvgResultChars != nil {
		t.Errorf("别的服务的工具：%+v", sd)
	}
}

// 筛选与汇总同一套：筛别的服务时不列 AtlHyper 的工具、不算 MCP；筛模型时 MCP 没有模型、不算
func TestBuildTools_Filter(t *testing.T) {
	mcp := []model.GenAIMCPCall{{Tool: "query_logs", DurationMs: 40, Count: 3}}
	got := BuildTools(toolsFixture(), true, model.GenAIUsesFilter{Service: "assistant"}, selfService, ownTools(), mcp)
	if len(got.Items) != 1 || len(got.Unused) != 0 || got.Items[0].Name != "search_docs" || got.MCPCounted {
		t.Errorf("筛别的服务：%+v", got)
	}
	env := "dev"
	got = BuildTools(toolsFixture(), true, model.GenAIUsesFilter{Service: selfService.Name, Namespace: selfService.Namespace, Env: &env}, selfService, ownTools(), mcp)
	if len(got.Items) != 4 || len(got.Unused) != 1 || !got.MCPCounted || toolNamed(t, got, "query_logs").Calls != 3 {
		t.Errorf("筛 AtlHyper 自己：%+v", got.Items)
	}
	got = BuildTools(toolsFixture(), true, model.GenAIUsesFilter{Model: "m1"}, selfService, ownTools(), mcp)
	if got.MCPCounted || toolNamed(t, got, "query_logs").Calls != 0 {
		t.Errorf("筛模型：%+v", got)
	}
}

// 不知道 ≠ 没调过：旧版 Agent 不带工具明细、没有 AtlHyper 自己的链路时都写明
func TestBuildTools_UnknownIsNotZero(t *testing.T) {
	old := toolsFixture()
	for i := range old.Calls {
		old.Calls[i].ToolUses = nil
	}
	if got := BuildTools(old, true, model.GenAIUsesFilter{}, selfService, ownTools(), nil); got.Traces != model.GenAIToolTracesOutdated {
		t.Errorf("旧版 Agent：%s", got.Traces)
	}
	if got := BuildTools(&apm.GenAICallList{}, false, model.GenAIUsesFilter{}, selfService, ownTools(), nil); got.Traces != model.GenAIToolTracesNone || len(got.Items) != 0 || len(got.Unused) != 3 || got.Unused[0].PerInvestigation != nil {
		t.Errorf("没有自己的链路：%+v", got)
	}
	// 接了链路、这段时间没有调用：就是没调过
	if got := BuildTools(&apm.GenAICallList{}, true, model.GenAIUsesFilter{}, selfService, ownTools(), nil); got.Traces != model.GenAIToolTracesOK {
		t.Errorf("这段时间没有调用：%s", got.Traces)
	}
}

// usesSource 按子动作给汇总要的两样，记下问了 Agent 几次
type usesSource struct {
	calls *apm.GenAICallList
	daily []apm.GenAIDailyUsage

	mu    sync.Mutex // 两样一起问
	asked []string
}

func (s *usesSource) Run(_ context.Context, _, _ string, q command.QueryParams, _ time.Duration) (json.RawMessage, error) {
	p := q.(command.QueryTracesParams)
	s.mu.Lock()
	s.asked = append(s.asked, p.SubAction)
	s.mu.Unlock()
	if p.SubAction == command.TraceGenAIUses {
		return json.Marshal(s.daily)
	}
	return json.Marshal(s.calls)
}

type ownStub struct{ err error }

func (o ownStub) MCPToolCalls(context.Context, model.GenAIOwnQuery) ([]model.GenAIMCPCall, error) {
	return []model.GenAIMCPCall{{Tool: "query_logs", DurationMs: 40, Count: 3}}, o.err
}
func (o ownStub) ReusedConclusions(context.Context, model.GenAIOwnQuery) (model.GenAIReusedConclusions, error) {
	return model.GenAIReusedConclusions{Count: 2, Tokens: 66000}, o.err
}

// 汇总里带上「按工具」：不多问 Agent 一次；库里读不到时其余照给、写明没读到
func TestService_UsesCarriesTools(t *testing.T) {
	for _, dbErr := range []error{nil, errors.New("库忙")} {
		src := &usesSource{calls: toolsFixture(), daily: []apm.GenAIDailyUsage{{Service: selfService.Name, Namespace: selfService.Namespace, Environment: selfService.Environment}}}
		s := NewGenAIService(src)
		s.SetOwn(OwnTools{Self: selfService, Tools: ownTools(), Records: ownStub{err: dbErr}})
		u, err := s.Uses(context.Background(), "c1", t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(src.asked) != 2 {
			t.Errorf("按工具的统计不另问 Agent：%v", src.asked)
		}
		if u.Tools.MCPUnavailable != (dbErr != nil) || (u.Tools.ReusedConclusions == nil) != (dbErr != nil) || toolNamed(t, &u.Tools, "query_cluster").Calls != 4 {
			t.Errorf("库里读得到 %v：%+v", dbErr == nil, u.Tools)
		}
		if dbErr == nil && (u.Tools.ReusedConclusions.Count != 2 || u.Tools.ReusedConclusions.Tokens != 66000) {
			t.Errorf("沿用上一份结论：%+v", u.Tools.ReusedConclusions)
		}
	}
	// 没接 AtlHyper 自己的那几样（测试按零值拼的）：只有链路里的
	u, err := NewGenAIService(&usesSource{calls: toolsFixture()}).Uses(context.Background(), "c1", t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{}, nil)
	if err != nil || len(u.Tools.Items) == 0 {
		t.Errorf("%v %+v", err, u.Tools)
	}
}
