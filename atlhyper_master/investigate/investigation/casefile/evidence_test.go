package casefile

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// 功能三①：异常时长与 48h 观察期分开写（曾把累计到当前时刻的 2.4h 当成持续时间）
func TestBuildSummary_SeparatesActiveAndObservation(t *testing.T) {
	t0 := time.Date(2026, 10, 14, 18, 21, 34, 0, time.FixedZone("JST", 9*3600))
	inc := &database.AIOpsIncident{ID: "inc-1", State: "recovery", Severity: "low", StartedAt: t0, DurationS: 9000}
	timeline := []*database.AIOpsIncidentTimeline{
		{Timestamp: t0, EventType: aiops.TimelineStateChange, Detail: "状态变更: healthy → warning"},
		{Timestamp: t0.Add(17*time.Minute + 40*time.Second), EventType: aiops.TimelineRecoveryStarted, Detail: "状态变更 → recovery (风险 0)"},
	}
	got := buildSummary(inc, timeline)
	for _, want := range []string{"异常持续: 17 分钟（2026-10-14T18:21:34+09:00 → 2026-10-14T18:39:14+09:00）", "恢复观察期", "距开始 2.5 小时", "48h"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
	if strings.Contains(got, "| 持续:") {
		t.Errorf("不得再输出累计到当前时刻的「持续」：\n%s", got)
	}

	ongoing := &database.AIOpsIncident{ID: "inc-2", State: "incident", StartedAt: t0, DurationS: 720}
	if got := buildSummary(ongoing, timeline[:1]); !strings.Contains(got, "异常持续: 12 分钟（进行中）") {
		t.Errorf("进行中：\n%s", got)
	}

	noRecord := &database.AIOpsIncident{ID: "inc-3", State: "recovery", StartedAt: t0, DurationS: 720}
	if got := buildSummary(noRecord, timeline[:1]); !strings.Contains(got, "异常持续: 未记录") {
		t.Errorf("recovery 但时间线无恢复记录：\n%s", got)
	}
}

// 后台与深度两条路径共用同一份证据：深度分析也要拿到 Pod 状态与历史
func TestAssembleIncidentContext_BothPathsShareEvidence(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
	inc.RootCause = "default/pod/api-abc"
	repo := &casefiletest.MockIncidentRepo{
		Incident: inc,
		Entities: []*database.AIOpsIncidentEntity{{IncidentID: inc.ID, EntityKey: "default/pod/api-abc", Role: "root_cause"}},
		Timeline: casefiletest.MakeTestTimeline(),
		ByEntity: []*database.AIOpsIncident{{ID: "inc-old", RootCause: "default/pod/api-abc", StartedAt: time.Now().Add(-48 * time.Hour), DurationS: 600}},
	}
	e := &Sources{IncidentRepo: repo}
	e.Store = &casefiletest.SnapshotStore{Snap: &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		casefiletest.PodWith("default", "api-abc", cluster.PodContainerDetail{Name: "app", State: "running", RestartCount: 2}),
	}}}

	ev, err := e.AssembleIncidentContext(context.Background(), inc.ID)
	if err != nil {
		t.Fatal(err)
	}
	pc := ev.PromptContext(0)
	if pc.PodStates == "" || pc.HistoricalContext == "" || strings.Contains(pc.HistoricalContext, "inc-test-001") {
		t.Errorf("应含 Pod 状态与（排除自身的）历史：%+v", pc)
	}
}

// 给模型的事件时间按显示时区写（带时区说明），库里取出来的原值不改
func TestPromptContext_DisplayTimeZone(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("没有时区数据")
	}
	start := time.Date(2026, 12, 4, 5, 2, 2, 0, time.UTC)
	inc := casefiletest.MakeTestIncident()
	inc.StartedAt = start
	repo := &casefiletest.MockIncidentRepo{Incident: inc, Timeline: []*database.AIOpsIncidentTimeline{
		{ID: 1, IncidentID: inc.ID, Timestamp: start.Add(time.Minute), EventType: "anomaly_detected", EntityKey: "node/worker-3", Detail: "x"},
	}}
	e := &Sources{IncidentRepo: repo}
	e.Location = tokyo
	ev, err := e.AssembleIncidentContext(context.Background(), inc.ID)
	if err != nil {
		t.Fatal(err)
	}
	pc := ev.PromptContext(0)
	if !strings.Contains(pc.IncidentSummary, "2026-12-04T14:02:02+09:00") || strings.Contains(pc.IncidentSummary, "05:02:02") {
		t.Errorf("事件开始按东京时间写：\n%s", pc.IncidentSummary)
	}
	if !strings.Contains(pc.TimelineText, "14:03:02") || pc.TimeZone != "Asia/Tokyo（UTC+09:00）" {
		t.Errorf("时间线与时区说明：%q %q", pc.TimelineText, pc.TimeZone)
	}
	if ev.Incident.StartedAt.Location() != time.UTC {
		t.Errorf("库里取出来的原值不改：%v", ev.Incident.StartedAt)
	}
}

// 材料里写着程序数出来的比例，与标题同一个数
func TestSummary_FailingPercent(t *testing.T) {
	if got := buildSummary(reporttest.FailingIncident(60.6), nil); !strings.Contains(got, "请求失败的比例: 61%") {
		t.Errorf("%s", got)
	}
	if got := buildSummary(&database.AIOpsIncident{ID: "inc-1"}, nil); strings.Contains(got, "请求失败的比例") {
		t.Errorf("不知道的不写：%s", got)
	}
}

// 现有配置随调查上下文（消息）给模型，带对照的做法；系统提示词逐字不变
func TestWorkloadConstraints_InIncidentContextNotSystemPrompt(t *testing.T) {
	inc := &database.AIOpsIncident{ID: "inc-a", ClusterID: "cluster-a", State: "incident", Severity: "high",
		Subject: "shop/deployment/checkout", RootCause: "shop/pod/checkout-7c9-abcde"}
	ev := &IncidentEvidence{Incident: inc, snapshot: casefiletest.ConstraintsSnapshot()}
	user := prompts.BuildAnalysisUserPrompt(ev.PromptContext(0))
	for _, w := range []string{"## 改动前要对照的现有配置（集群快照）", "期望 1 个副本", "ReadWriteOnce", "与应用允不允许几个实例同时写入是两件事"} {
		if !strings.Contains(user, w) {
			t.Errorf("调查上下文里缺「%s」", w)
		}
	}
	system := prompts.BuildAnalysisPrompt(8, "submit_report", prompts.CodeReading{}, nil)
	if strings.Contains(system, "改动前要对照的现有配置") || strings.Contains(system, "期望 1 个副本") {
		t.Error("现有配置只进消息，不进系统提示词")
	}
}
