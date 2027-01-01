package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

// 以前调查卡住的几种情形，各走一遍真的工具（权限、收窄、长度上限、界线都在）：假模型按固定的步骤调工具，⛔ 不看结果的内容；
// 核对的是缺的那个数现在交到了模型手上

type digAgent struct{}

func digSpan(id, parent, service, kind, op string, offset, ms float64) apm.Span {
	return apm.Span{TraceId: "t1", SpanId: id, ParentSpanId: parent, ServiceName: service, SpanKind: kind, SpanName: op, Operation: op, StatusCode: "Unset",
		Timestamp: digStart.Add(time.Duration(offset * float64(time.Millisecond))), DurationMs: ms, Resource: apm.SpanResource{NamespaceName: "shop", PodName: service + "-7c9f-abcde"}}
}

var digStart = time.Date(2026, 12, 25, 1, 50, 0, 0, time.UTC)

// digTraces login：13 段、1501 毫秒，花在进程自己身上；home：53 段，慢在其中一次推荐接口的调用
func digTraces(id string) *apm.TraceDetail {
	var spans []apm.Span
	switch id {
	case "login":
		spans = []apm.Span{digSpan("in", "", "auth", apm.SpanKindServer, "POST /login", 0, 1501)}
		for i := range 12 {
			s := digSpan(fmt.Sprintf("q%d", i), "in", "auth", apm.SpanKindClient, fmt.Sprintf("SELECT t%d", i), 5+float64(i)*8, 6)
			s.DB = &apm.SpanDB{System: "mysql", Name: "shop", Operation: "SELECT", Table: fmt.Sprintf("t%d", i)}
			spans = append(spans, s)
		}
	case "home":
		spans = []apm.Span{digSpan("in", "", "gateway", apm.SpanKindServer, "GET /home", 0, 2400)}
		for i := range 51 {
			spans = append(spans, digSpan(fmt.Sprintf("c%d", i), "in", "gateway", apm.SpanKindClient, fmt.Sprintf("GET /part/%d", i), 3+float64(i), 9))
		}
		rec := digSpan("rec", "in", "gateway", apm.SpanKindClient, "GET /recommend", 80, 2300)
		rec.Peer = &apm.SpanPeer{Service: "recommend"}
		spans = append(spans, rec)
	default:
		return nil
	}
	d := &apm.TraceDetail{TraceId: id, SpanCount: len(spans), DurationMs: spans[0].DurationMs, ServiceCount: 1, Spans: apm.LayoutSpans(spans)}
	return d
}

func (digAgent) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	var out any
	switch sub := req.Params["sub_action"]; {
	case req.Action == command.ActionQueryTraceDetail:
		if out = digTraces(req.Params["trace_id"].(string)); out.(*apm.TraceDetail) == nil {
			return &command.Result{Code: command.CodeNotFound, Error: "trace not found"}, nil
		}
	case sub == command.TraceRequestBreakdown:
		out = apm.RequestBreakdown{Requests: 400, NoParent: 400, Fields: []apm.RequestBreakdownField{{Field: apm.AttrClientAddress.Name,
			Values: []apm.RequestBreakdownValue{{Value: "10.244.3.9", Requests: 388}}}}}
	case sub == command.TraceListTraces:
		out = []apm.TraceSummary{{TraceId: "login", RootService: "auth", DurationMs: 1501, SpanCount: 13}}
	case sub == command.TraceListOperations:
		out = []apm.OperationStats{{ServiceName: "auth", Namespace: "shop", OperationName: "POST /login", SpanCount: 61, SuccessRate: 1, P95Ms: 304}}
	default:
		out = []apm.APMService{}
	}
	b, err := json.Marshal(out)
	return &command.Result{Success: true, Output: string(b)}, err
}

// RunInto podmetrics 要的曲线：CPU 一直用到 0.297 核
func (digAgent) RunInto(_ context.Context, _, _ string, q command.QueryParams, _ time.Duration, out any) error {
	p := q.(command.QueryMetricsParams)
	v := 0.297
	if p.Metric == metrics.PodMetricMemory {
		v = 64 << 20
	}
	*out.(*metrics.PodSeries) = metrics.PodSeries{LastAt: p.EndTime, Points: []metrics.PodSeriesPoint{{At: p.StartTime, Avg: v, Max: v, Pods: 1}}}
	return nil
}

func (digAgent) GetSnapshot(string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		{Summary: cluster.PodSummary{Name: "auth-7c9f-abcde", Namespace: "shop"}, Containers: []cluster.PodContainerDetail{{Name: "auth", Limits: map[string]string{"cpu": "300m", "memory": "256Mi"}}}},
		{Summary: cluster.PodSummary{Name: "loadtest-1", Namespace: "tools"}, Status: cluster.PodStatus{PodIP: "10.244.3.9"}},
	}}, nil
}

func (digAgent) ReleaseAt(_ context.Context, _, _, _ string, _ *string, _ time.Time, operation string, _ time.Duration) (*releasecompare.ReleaseOperations, error) {
	op := func(n int64, p95 float64) []apm.OperationStats {
		return []apm.OperationStats{{OperationName: operation, SpanCount: n, SuccessRate: 1, P95Ms: p95}}
	}
	return &releasecompare.ReleaseOperations{
		Release: model.ServiceRelease{At: "2026-12-25T01:20:00Z", Change: model.ChangeItem{At: "2026-12-25T01:20:00Z", Kind: "rollout"}},
		Before:  releasecompare.OperationsWindow{From: digStart, To: digStart, Operations: op(900, 212)},
		After:   releasecompare.OperationsWindow{From: digStart, To: digStart, Operations: op(870, 2380)}}, nil
}

func TestDig_MissingNumbersReachTheModel(t *testing.T) {
	agent := digAgent{}
	reg := toolkit.NewRegistry()
	aitools.Register(reg, aitools.Deps{Commands: agent, ToolTimeout: time.Second, Snapshots: agent, Pods: podmetrics.NewPodMetricsService(agent, agent), Releases: agent})
	base := testBase(t, reg)
	caller := toolbase.Caller{Actor: toolbase.SystemActor(2), Channel: toolbase.ChannelAnalysis, Allow: func(string) bool { return true }, Via: toolbase.ViaIncident("inc-1"), Run: toolkit.NewRun()}
	exec := func(ctx context.Context, tc *llm.ToolCall) (string, error) {
		res, err := base.Invoke(ctx, caller, toolbase.Call{ClusterID: "c1", CallID: tc.ID, Name: tc.Name, Params: tc.Params})
		return res.ForModel, err
	}
	for _, c := range []struct {
		name  string
		steps [][2]string // 每一轮调一个：工具名、参数
		want  []string    // 交到模型手上的
	}{
		{"登录变慢：不知道一次请求里每一段花了多久、CPU 用到多少、更早那段时间多快", [][2]string{
			{"query_traces", `{"service":"auth","operation":"POST /login","sort":"slowest"}`},
			{"query_traces", `{"trace_id":"login"}`},
			{"query_cluster", `{"action":"usage","kind":"Pod","namespace":"shop","name":"auth-7c9f-abcde"}`},
			{"query_service", `{"namespace":"shop","name":"auth","operation":"POST /login","time_range":"24h"}`},
		}, []string{`{"where":"process","service":"auth","namespace":"shop","ms":1429,"spans":1}`, `"limit":300`, `"limitPct":99`, `"collected":false`, `"requests":61`, `"p95Ms":304`}},
		{"网关首页变慢：53 段里不知道哪一段最慢，也不知道是不是那次发布之后", [][2]string{
			{"query_traces", `{"trace_id":"home"}`},
			{"query_service", `{"namespace":"shop","name":"gateway","operation":"GET /home","release":"latest"}`},
		}, []string{`"operation":"GET /recommend"`, `"peer":"recommend"`, `"durationMs":2300`, `"omitted":{"segments":23`, `"before":{"requests":900`, `"p95Ms":2380`}},
		{"谁在持续请求 crash-probe", [][2]string{
			{"query_traces", `{"service":"crash-probe","breakdown":"callers","since":"3h"}`},
		}, []string{`"is":"Pod tools/loadtest-1","requests":388,"sharePct":97`, `"noParentPct":100`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var rounds [][]*llm.Chunk
			for i, s := range c.steps {
				rounds = append(rounds, []*llm.Chunk{callWith(fmt.Sprintf("c%d", i), s[0], s[1]), done(10, 5)})
			}
			model := &scriptedLLM{rounds: append(rounds, []*llm.Chunk{text("结论"), done(10, 5)})}
			if _, err := runToolLoop(context.Background(), model, textExec(exec), loopParams{SystemPrompt: "s", UserPrompt: "u", MaxRounds: 8,
				Tools: base.Definitions(caller), MaxToolResult: toolResultMaxLen(200000)}); err != nil {
				t.Fatal(err)
			}
			var seen strings.Builder
			for _, m := range model.requests[len(model.requests)-1].Messages {
				if m.ToolResult != nil {
					seen.WriteString(m.ToolResult.Content + "\n")
				}
			}
			for _, w := range c.want {
				if !strings.Contains(seen.String(), w) {
					t.Errorf("没交到模型手上：%s\n%s", w, seen.String())
				}
			}
		})
	}
}
