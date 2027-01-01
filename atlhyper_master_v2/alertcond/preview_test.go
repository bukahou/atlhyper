package alertcond

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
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
	steps, fires := replay([][]sample{one}, "", "gt", 5, 300)
	if steps.points != 6 || steps.seconds != 3600 || len(fires) != 2 || fires[0].DurationSeconds != 7200 || fires[0].At != "2026-11-25T01:00:00Z" {
		t.Fatalf("连续过线算一次：%+v %+v", steps, fires)
	}
	if _, fires := replay([][]sample{one}, "", "gt", 5, 7200); len(fires) != 1 {
		t.Errorf("要持续 2 小时：只有一段够长 %+v", fires)
	}
	other := series(t0, time.Hour, 1, 1, 1, 9, 1, 1)
	if _, fires := replay([][]sample{one, other}, "", "gt", 5, 0); len(fires) != 1 || fires[0].DurationSeconds != 4*3600 {
		t.Errorf("同一时刻任一对象过线就算：%+v", fires)
	}
	if _, fires := replay([][]sample{series(t0, time.Hour, 50, 20, 10)}, "", "lt", 30, 0); len(fires) != 1 || fires[0].DurationSeconds != 7200 {
		t.Errorf("低于线：%+v", fires)
	}
}

// realtimeStarts 把按格的历史还原成实时每 30 秒一次的判断（格里每一刻都是这一格的值，没有点的格没有读数），
// 返回开事件与复发的时刻（= 实时会触发的次数）
func realtimeStarts(samples []sample, step time.Duration, op string, threshold float64, forSeconds int) []string {
	cond := &model.AlertCondition{ID: "c", Enabled: true, Op: op, Threshold: model.ConditionThreshold{Value: threshold}, ForSeconds: forSeconds}
	byAt := map[time.Time]float64{}
	for _, sm := range samples {
		byAt[sm.at] = sm.value
	}
	st := &condState{}
	var out []string
	last := samples[len(samples)-1].at.Add(step)
	for now := samples[0].at; now.Before(last); now = now.Add(30 * time.Second) {
		var rs []reading
		if v, ok := byAt[now.Truncate(step)]; ok {
			rs = []reading{{entityKey: "ns/service/a", value: v}}
		}
		ems, drop := st.step(now, cond, judge(op, threshold, rs), nil, func(string) string { return "" }, nil)
		for _, e := range ems {
			if e.transition.Kind == aiops.TransitionCreated || e.transition.Kind == aiops.TransitionRecurred {
				out = append(out, e.transition.EpisodeStartedAt.UTC().Format(time.RFC3339))
			}
		}
		if drop {
			st = &condState{}
		}
	}
	return out
}

// 回放与实时同一套持续、复发：中间一段没有读数（如服务没有请求，错误率无从说起）不算回到线内，事件还在进行，
// 之后再过线不算新的一次；回到线内满了才进入恢复观察，观察期里再过线够久算复发（也是一次触发）
func TestReplay_SameLifecycleAsRealtime(t *testing.T) {
	t0 := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	gap := []sample{{at: t0, value: 9}, {at: t0.Add(time.Hour), value: 9}, {at: t0.Add(4 * time.Hour), value: 9}}
	if _, fires := replay([][]sample{gap}, "", "gt", 5, 0); len(fires) != 1 || fires[0].DurationSeconds != 7200 {
		t.Errorf("没有读数的那段不算回到线内：%+v", fires)
	}
	for name, one := range map[string][]sample{
		"中间没有读数":  gap,
		"回到线内后复发": series(t0, time.Hour, 9, 9, 1, 9, 1, 1),
		"短的过线":    series(t0, time.Hour, 1, 9, 1, 9, 9, 9, 1),
	} {
		for _, forSeconds := range []int{0, 1800, 5400, 9000} {
			_, fires := replay([][]sample{one}, "", "gt", 5, forSeconds)
			var got []string
			for _, f := range fires {
				got = append(got, f.At)
			}
			want := realtimeStarts(one, time.Hour, "gt", 5, forSeconds)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("%s，持续 %d 秒：回放 %v，实时 %v", name, forSeconds, got, want)
			}
		}
	}
}

// 服务的读数：错误率、P95 只在有请求时有；请求量总有。实时（服务列表）与回放（服务曲线）同一个门槛
func TestServiceMetricThreshold(t *testing.T) {
	for _, metric := range []string{"service.error_rate", "service.p95"} {
		if _, ok := serviceValue(apm.TimePoint{RPS: 0, SuccessRate: 0}, metric); ok {
			t.Errorf("%s：回放里没有请求的点不该有读数", metric)
		}
		snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "a", Namespace: "ns", RPS: 0, SpanCount: 0}}}}
		if rs := serviceReadings(snap, model.ConditionTarget{Kind: "service", Namespace: "ns", Name: "a"}, metric); len(rs) != 0 {
			t.Errorf("%s：实时没有请求时不该有读数：%+v", metric, rs)
		}
	}
	if v, ok := serviceValue(apm.TimePoint{RPS: 0}, "service.rps"); !ok || v != 0 {
		t.Error("请求量为 0 也是读数")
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

// 磁盘条件：回放取每格最满的已挂载分区（与实时读数同一个口径），不是节点详情那条根分区的曲线
func TestPreview_NodeDiskFullest(t *testing.T) {
	h := newHarness(t)
	t0 := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	cmds := &fakeCmds{outputs: map[string]any{
		command.ActionQueryMetrics + ":n1": []metrics.Point{{Timestamp: t0, Value: 95}, {Timestamp: t0.Add(15 * time.Minute), Value: 60}},
	}}
	h.svc.SetHistory(cmds, time.Second)
	in := errorRateInput(0)
	in.Target, in.Metric, in.Threshold = model.ConditionTarget{Kind: "node", Name: "n1"}, "node.disk", ptr(90.0)
	p, err := h.svc.Preview(context.Background(), in)
	if err != nil || !p.Supported || p.FireCount != 1 || p.Fires[0].DurationSeconds != 900 {
		t.Fatalf("%+v %v", p, err)
	}
	if got := cmds.params[0]["sub_action"]; got != command.MetricsNodeDiskFullest {
		t.Errorf("回放磁盘用最满分区的序列：%v", cmds.params[0])
	}
}

// 实时读数：已挂载分区里最满的；没有挂载点的块设备（只有读写计数的行）没有用量，不参与，全是这种时没有读数
func TestNodeValue_DiskFullestMounted(t *testing.T) {
	n := &metrics.NodeMetrics{Disks: []metrics.NodeDisk{
		{MountPoint: "/", UsagePct: 40}, {MountPoint: "/data", UsagePct: 92}, {Device: "dm-0"},
	}}
	if v, ok := nodeValue(n, "node.disk"); !ok || v != 92 {
		t.Errorf("取最满的已挂载分区：%v %v", v, ok)
	}
	if v, ok := nodeValue(&metrics.NodeMetrics{Disks: []metrics.NodeDisk{{Device: "dm-0"}}}, "node.disk"); ok {
		t.Errorf("没有已挂载分区时没有读数：%v", v)
	}
}

// 历史没有 7 天那么长：带上最早的数据是什么时候；够长的、一个点都没有的不带
func TestPreviewDataFrom(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	at := func(ago time.Duration) sample { return sample{at: now.Add(-ago)} }
	for name, tc := range map[string]struct {
		series [][]sample
		want   string
	}{
		"刚装好":         {[][]sample{{at(20 * time.Minute), at(10 * time.Minute)}, {at(5 * time.Minute)}}, "2026-01-10T11:40:00Z"},
		"有一个对象够长":     {[][]sample{{at(20 * time.Minute)}, {at(7 * 24 * time.Hour)}}, ""},
		"差几个小时不到 7 天": {[][]sample{{at(6*24*time.Hour + 20*time.Hour)}}, ""},
		"一个点都没有":      {[][]sample{nil, {}}, ""},
	} {
		got := ""
		if from := previewDataFrom(tc.series, now); from != nil {
			got = *from
		}
		if got != tc.want {
			t.Errorf("%s：%q，应为 %q", name, got, tc.want)
		}
	}
}
