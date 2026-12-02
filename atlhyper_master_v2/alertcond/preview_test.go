package alertcond

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

func series(start time.Time, step time.Duration, values ...float64) []sample {
	out := make([]sample, len(values))
	for i, v := range values {
		out[i] = sample{at: start.Add(time.Duration(i) * step), value: v}
	}
	return out
}

func TestReplay(t *testing.T) {
	t0 := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	one := series(t0, time.Hour, 1, 9, 9, 1, 9, 1)
	steps, fires := replay([][]sample{one}, "gt", 5, 300)
	if steps.points != 6 || steps.seconds != 3600 || len(fires) != 2 || fires[0].DurationSeconds != 7200 || fires[0].At != "2026-11-25T01:00:00Z" {
		t.Fatalf("连续过线算一次：%+v %+v", steps, fires)
	}
	if _, fires := replay([][]sample{one}, "gt", 5, 7200); len(fires) != 1 {
		t.Errorf("要持续 2 小时：只有一段够长 %+v", fires)
	}
	other := series(t0, time.Hour, 1, 1, 1, 9, 1, 1)
	if _, fires := replay([][]sample{one, other}, "gt", 5, 0); len(fires) != 1 || fires[0].DurationSeconds != 4*3600 {
		t.Errorf("同一时刻任一对象过线就算：%+v", fires)
	}
	if _, fires := replay([][]sample{series(t0, time.Hour, 50, 20, 10)}, "lt", 30, 0); len(fires) != 1 || fires[0].DurationSeconds != 7200 {
		t.Errorf("低于线：%+v", fires)
	}
}

type fakeCmds struct {
	outputs map[string]any
	mu      sync.Mutex
	params  []map[string]any
}

func (f *fakeCmds) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	f.mu.Lock()
	f.params = append(f.params, req.Params)
	f.mu.Unlock()
	key := req.Action
	if n, ok := req.Params["node_name"].(string); ok {
		key += ":" + n
	}
	b, _ := json.Marshal(f.outputs[key])
	return &command.Result{Success: true, Output: string(b)}, nil
}

func TestPreview(t *testing.T) {
	h := newHarness(t)
	t0 := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	cmds := &fakeCmds{outputs: map[string]any{
		command.ActionQueryTraces: map[string]any{"points": []apm.TimePoint{
			{Timestamp: t0, RPS: 2, SuccessRate: 0.99}, {Timestamp: t0.Add(time.Hour), RPS: 2, SuccessRate: 0.9}, {Timestamp: t0.Add(2 * time.Hour), RPS: 0, SuccessRate: 0},
		}},
		command.ActionQueryMetrics + ":n1": map[string][]metrics.Point{"temp": {{Timestamp: t0, Value: 85}, {Timestamp: t0.Add(15 * time.Minute), Value: 70}}},
	}}
	h.svc.SetHistory(cmds, time.Second)
	p, err := h.svc.Preview(context.Background(), errorRateInput(300))
	if err != nil || !p.Supported || p.FireCount != 1 || p.EvaluatedPoints != 2 || p.StepSeconds != 3600 || p.DaysBack != 7 {
		t.Fatalf("服务错误率：没有请求的那一小时不判 %+v %v", p, err)
	}
	if ns := cmds.params[0]["namespace"]; ns != errorRateInput(300).Target.Namespace || ns == "" {
		t.Errorf("服务的历史带命名空间（与实时判断同一个对象）：%v", cmds.params[0])
	}
	in := errorRateInput(0)
	in.Target, in.Metric, in.Threshold = model.ConditionTarget{Kind: "node", Name: "n1"}, "node.temperature", ptr(80.0)
	if p, err := h.svc.Preview(context.Background(), in); err != nil || p.FireCount != 1 || p.Fires[0].DurationSeconds != 900 {
		t.Fatalf("节点温度：%+v %v", p, err)
	}
	in.Target, in.Metric = model.ConditionTarget{Kind: "pod", Namespace: "data"}, "pod.memory_limit_pct"
	if p, err := h.svc.Preview(context.Background(), in); err != nil || p.Supported {
		t.Errorf("Pod 没有历史：%+v %v", p, err)
	}
}
