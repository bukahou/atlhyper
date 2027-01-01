package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/untrusted"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// fakeTools 读日志的工具：照 answer 给；没有 answer 的一直不回
type fakeTools struct {
	answer func(params map[string]any) (string, error)
	asked  []map[string]any
	caller toolbase.Caller
}

func (f *fakeTools) Invoke(ctx context.Context, caller toolbase.Caller, call toolbase.Call) (*toolbase.Result, error) {
	params := map[string]any{}
	if err := json.Unmarshal([]byte(call.Params), &params); err != nil || call.Name != "query_cluster" {
		return nil, errors.New("参数不对")
	}
	f.asked, f.caller = append(f.asked, params), caller
	if f.answer == nil {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	text, err := f.answer(params)
	return &toolbase.Result{ForModel: text}, err
}

// promptKeeper 记下交给初步看法的材料
type promptKeeper struct {
	*mockAIService
	user string
}

func (p *promptKeeper) Complete(ctx context.Context, req *ai.CompleteRequest) (*ai.CompleteResult, error) {
	p.user = req.UserPrompt
	return p.mockAIService.Complete(ctx, req)
}

// quickLookOn 事件的 Pod 是 api-abc：读好日志、写一次初步看法，给出交给模型的材料
func quickLookOn(t *testing.T, tools *fakeTools, containers ...cluster.PodContainerDetail) string {
	t.Helper()
	inc := casefiletest.MakeTestIncident()
	svc := &promptKeeper{mockAIService: newMockAIService(throttleSummary)}
	e := NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{Incident: inc, Timeline: casefiletest.MakeTestTimeline(),
		Entities: []*database.AIOpsIncidentEntity{{IncidentID: inc.ID, EntityKey: "default/pod/api-abc", Role: "root_cause"}}}}, svc)
	e.sources.Store = &casefiletest.SnapshotStore{Snap: &cluster.ClusterSnapshot{Pods: []cluster.Pod{casefiletest.PodWith("default", "api-abc", containers...),
		casefiletest.PodWith("default", "web-1", cluster.PodContainerDetail{Name: "web"}), casefiletest.PodWith("default", "web-2", cluster.PodContainerDetail{Name: "web"})}}}
	e.sources.AnalysisLevel, e.sources.AnalysisAllow = 2, func(p string) bool { return p == toolkit.PermPodLogsRead }
	e.SetTools(tools)
	if _, err := e.SummarizeBackground(t.Context(), inc.ID, aiops.TriggerIncidentCreated); err != nil {
		t.Fatalf("初步看法照样要做成：%v", err)
	}
	return svc.user
}

func exited(reason string, restarts int32) cluster.PodContainerDetail {
	return cluster.PodContainerDetail{Name: "app", State: "waiting", StateReason: "CrashLoopBackOff", RestartCount: restarts, LastTerminationReason: reason,
		LastTerminationTime: "2026-10-12T13:05:54Z", Limits: map[string]string{"memory": "96Mi"}}
}

// 反复退出的容器：上一次运行最后的日志、它自己的上限都交给初步看法；没有同名容器的写清楚，不说成没有别的 Pod
func TestQuickLook_LastRunLogs(t *testing.T) {
	const why = `invalid PAYMENT_TIMEOUT: "5 sec" is not a duration`
	tools := &fakeTools{answer: func(map[string]any) (string, error) { return "starting\n" + why + "\n", nil }}
	got := quickLookOn(t, tools, exited("Error", 5))
	for _, want := range []string{"## 退出过的容器最后的日志", "Pod default/api-abc 的容器 app，上一次运行最后的日志", why, "内存上限 96Mi、没设 CPU 上限", "没有同名容器（app）的其他 Pod；别的 Pod 有 2 个"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q", want)
		}
	}
	if !strings.Contains(got, untrusted.Wrap("容器日志", "Pod default/api-abc 的容器 app，上一次运行最后的日志：\nstarting\n"+why)) {
		t.Error("日志要当外来的文字包起来")
	}
	if len(tools.asked) != 1 || tools.asked[0]["action"] != "get_logs" || tools.asked[0]["previous"] != true || tools.asked[0]["container"] != "app" || tools.asked[0]["tail_lines"] != float64(casefile.LastRunLines) {
		t.Errorf("读的是上一次运行的末尾几行：%v", tools.asked)
	}
	if tools.caller.Channel != toolbase.ChannelAnalysis || tools.caller.Allow == nil || !tools.caller.Allow(toolkit.PermPodLogsRead) {
		t.Errorf("权限与审计照深入调查的：%+v", tools.caller)
	}
}

// 日志太长只留末尾；没读到、读不到都写明，不当成没有日志
func TestQuickLook_LastRunLogsUnread(t *testing.T) {
	long := quickLookOn(t, &fakeTools{answer: func(map[string]any) (string, error) { return strings.Repeat("noise\n", 2000) + "the last line", nil }}, exited("Error", 5))
	if !strings.Contains(long, "the last line") || strings.Count(long, "noise") > casefile.MaxLastRunRunes {
		t.Error("留末尾")
	}
	if got := quickLookOn(t, &fakeTools{answer: func(map[string]any) (string, error) { return "", errors.New("agent offline") }}, exited("Error", 5)); !strings.Contains(got, "没读到，不是没有日志") {
		t.Error("没读到的要写明")
	}
	if tools := (&fakeTools{}); strings.Contains(quickLookOn(t, tools, cluster.PodContainerDetail{Name: "app", State: "running"}), "最后的日志") || len(tools.asked) > 0 {
		t.Error("没退出过的不去读")
	}
}

// 读日志一直不回：最多等 LastRunLogsTimeout，初步看法照样写
func TestQuickLook_LastRunLogsNeverAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		got := quickLookOn(t, &fakeTools{}, exited("OOMKilled", 2))
		if waited := time.Since(began); waited > casefile.LastRunLogsTimeout || !strings.Contains(got, "没读到，不是没有日志") {
			t.Errorf("等了 %v", waited)
		}
	})
}
