package aiops

import (
	"strings"
	"testing"
	"time"
)

func TestIncidentWithoutOperators(t *testing.T) {
	at := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	src := &Incident{ID: "inc-1", Owner: &IncidentOwner{UserID: 7, Name: "alice", ClaimedAt: at}}
	got := src.WithoutOperators()
	if got.Owner == nil || got.Owner.Name != "" || got.Owner.UserID != 0 || !got.Owner.ClaimedAt.Equal(at) {
		t.Errorf("处理人应只留认领时间，得到 %+v", got.Owner)
	}
	if src.Owner.Name != "alice" {
		t.Error("不应改原对象（可能来自共享缓存）")
	}
	if (&Incident{ID: "inc-2"}).WithoutOperators().Owner != nil {
		t.Error("没人认领仍为 null")
	}
}

func TestIncidentDetailWithoutOperators(t *testing.T) {
	src := &IncidentDetail{
		Incident: Incident{ID: "inc-1", Owner: &IncidentOwner{UserID: 7, Name: "alice"}},
		Timeline: []*IncidentTimeline{
			{EventType: TimelineHandedOff, Detail: `{"actor":"alice","to":"bob","note":"交给你了"}`},
			{EventType: TimelineStateChange, Detail: "healthy -> warning"},
		},
		TimelineView: []IncidentTimelineItem{
			{Kind: TimelineItemHandedOff, Actor: "alice", Target: "bob", Note: "交给你了"},
			{Kind: TimelineItemClaimed, Actor: "alice"},
		},
	}
	got := src.WithoutOperators()
	if got.Owner.Name != "" {
		t.Error("详情的处理人也要去掉")
	}
	if got.Timeline[0].Detail != "" || got.Timeline[1].Detail != "healthy -> warning" {
		t.Errorf("只清认领 / 转交 / 放手那几条的原文，得到 %q %q", got.Timeline[0].Detail, got.Timeline[1].Detail)
	}
	for _, it := range got.TimelineView {
		if it.Actor != "" || it.Target != "" || it.Note != "" {
			t.Errorf("时间线不应带人名与留言：%+v", it)
		}
	}
	if src.TimelineView[0].Actor != "alice" || src.Timeline[0].Detail == "" || src.Owner.Name != "alice" {
		t.Error("不应改原对象")
	}
}

// 方案的几步：批准人去掉（原文一起清），方案本身（改什么、改哪个对象、结果）照给；按方案恢复只留份数
func TestIncidentDetailWithoutOperators_Plans(t *testing.T) {
	src := &IncidentDetail{
		Incident: Incident{ID: "inc-1", OwnerStatus: OwnerPlanRecovered, PlanRecovery: &IncidentPlanRecovery{Plans: 2, ApprovedBy: []string{"alice"}}},
		Timeline: []*IncidentTimeline{{EventType: TimelinePlanApproved, Detail: `{"planId":"p","change":"scale","actor":"alice"}`}},
		TimelineView: []IncidentTimelineItem{
			{Kind: TimelinePlanApproved, Actor: "alice", Plan: &IncidentTimelinePlan{ID: "p", Change: "scale", Namespace: "shop", Name: "api"}},
		},
	}
	got := src.WithoutOperators()
	if got.Timeline[0].Detail != "" || got.TimelineView[0].Actor != "" || got.TimelineView[0].Plan == nil || got.TimelineView[0].Plan.Name != "api" {
		t.Errorf("批准人去掉、方案照给：%q %+v", got.Timeline[0].Detail, got.TimelineView[0])
	}
	if got.PlanRecovery == nil || got.PlanRecovery.Plans != 2 || len(got.PlanRecovery.ApprovedBy) != 0 {
		t.Errorf("按方案恢复只留份数：%+v", got.PlanRecovery)
	}
	if len(src.PlanRecovery.ApprovedBy) != 1 || src.Timeline[0].Detail == "" {
		t.Error("不应改原对象")
	}
}

// 处理人是不是这次请求的人：按请求填进副本（不改原对象）；去掉操作人时这一项保留（只说「是不是你」，不带别人的名字）
func TestIncidentForViewer(t *testing.T) {
	src := &Incident{ID: "inc-1", Owner: &IncidentOwner{UserID: 7, Name: "alice"}}
	if got := src.ForViewer(7); got.Owner == nil || !got.Owner.Mine || got.Owner.Name != "alice" {
		t.Errorf("处理人是自己：%+v", got.Owner)
	}
	if got := src.ForViewer(8); got.Owner.Mine {
		t.Errorf("处理人是别人：%+v", got.Owner)
	}
	if src.Owner.Mine {
		t.Error("不应改原对象（可能来自共享缓存）")
	}
	if got := src.ForViewer(7).WithoutOperators(); !got.Owner.Mine || got.Owner.Name != "" {
		t.Errorf("去掉操作人后仍知道是不是自己：%+v", got.Owner)
	}
	if (&Incident{ID: "inc-2"}).ForViewer(7).Owner != nil {
		t.Error("没人认领仍为 null")
	}
	d := &IncidentDetail{Incident: *src}
	if got := d.ForViewer(7); !got.Owner.Mine || d.Owner.Mine {
		t.Errorf("详情：%+v（原对象 %+v）", got.Owner, d.Owner)
	}
}

func TestIncidentWithoutNotifySettings(t *testing.T) {
	src := &Incident{ID: "inc-1", Source: "condition", ConditionID: "cond-1", ConditionName: "示例条件"}
	got := src.WithoutNotifySettings()
	if got.ConditionName != "" || !got.ConditionHidden || got.ConditionID != "cond-1" {
		t.Errorf("条件开的事件：名字清空、标上隐去、编号照旧，得到 %+v", got)
	}
	if src.ConditionName != "示例条件" || src.ConditionHidden {
		t.Error("不应改原对象")
	}
	if d := (&Incident{ID: "inc-2", Source: "detected"}).WithoutNotifySettings(); d.ConditionHidden {
		t.Error("不是条件开的事件不标隐去")
	}
}

func TestIncidentDetailWithoutNotifySettings(t *testing.T) {
	src := &IncidentDetail{
		Incident: Incident{ID: "inc-1", Source: "condition", ConditionID: "cond-1", ConditionName: "示例条件"},
		Evidence: []IncidentEvidence{
			{Signal: SignalAlertCondition, Reason: "error_group.count_15m", Detail: "告警条件「示例条件」：4 次 > 3 次"},
			{Signal: SignalContainerCrash, Reason: "OOMKilled", Detail: "容器 app: OOMKilled"},
		},
		TimelineView: []IncidentTimelineItem{
			{Kind: TimelineItemConditionMatched, Condition: "另一条条件", Severity: "high"},
			{Kind: TimelineItemConditionMatched, Detector: &IncidentDetector{Key: "probe_unreachable", Target: "shop.example.com"}},
			{Kind: TimelineItemAnomaly, Count: 3},
		},
		Timeline: []*IncidentTimeline{
			{EventType: TimelineAnomalyDetected, Detail: "告警条件「示例条件」：4 次 > 3 次"},
			{EventType: TimelineConditionMatched, Detail: `{"conditionId":"cond-2","condition":"另一条条件","severity":"high"}`},
			{EventType: TimelineStateChange, Detail: "状态变更: healthy → warning"},
		},
	}
	got := src.WithoutNotifySettings()
	if got.ConditionName != "" || !got.ConditionHidden {
		t.Errorf("页头的条件名要隐去：%+v", got.Incident)
	}
	if got.Evidence[0].Detail != "" || got.Evidence[0].Reason != "error_group.count_15m" || got.Evidence[1].Detail != "容器 app: OOMKilled" {
		t.Errorf("只清告警条件那一行的原文（指标种类照旧）：%+v", got.Evidence)
	}
	if v := got.TimelineView; v[0].Condition != "" || !v[0].ConditionHidden || v[1].Detector == nil || v[1].ConditionHidden {
		t.Errorf("并入的条件名隐去、自带检测照旧：%+v", v)
	}
	if got.Timeline[0].Detail != "" || got.Timeline[2].Detail == "" {
		t.Errorf("条件开的事件，发现异常那几条的原文清空、别的照旧：%q %q", got.Timeline[0].Detail, got.Timeline[2].Detail)
	}
	if d := got.Timeline[1].Detail; d != `{"conditionId":"cond-2","condition":"","severity":"high"}` {
		t.Errorf("并入那一条的 JSON 去掉条件名：%s", d)
	}
	if src.Evidence[0].Detail == "" || src.Timeline[0].Detail == "" || src.TimelineView[0].Condition == "" || src.ConditionName == "" {
		t.Error("不应改原对象")
	}
	detected := (&IncidentDetail{Incident: Incident{Source: "detected"},
		Timeline: []*IncidentTimeline{{EventType: TimelineAnomalyDetected, Detail: "容器 app: OOMKilled"}}}).WithoutNotifySettings()
	if detected.Timeline[0].Detail != "容器 app: OOMKilled" {
		t.Error("系统自己发现的事件，发现异常的原文照旧（那是检测写的，不是条件）")
	}
}

// 调查没有完成那一条：原文里的谁点的、补充说明去掉（错误码与人点的还是自动照留）；展示里的 actor / note 同样清空
func TestIncidentDetailWithoutOperators_InvestigationFailed(t *testing.T) {
	raw := `{"role":"analysis","trigger":"manual","auto":false,"errorCode":"ai_budget_exhausted","startedAt":"2026-12-08T09:00:00Z","requestedBy":"bob","note":"看一下 DNS"}`
	src := &IncidentDetail{
		Timeline:     []*IncidentTimeline{{EventType: TimelineInvestigationFailed, Detail: raw}},
		TimelineView: []IncidentTimelineItem{{Kind: TimelineItemInvestigationFailed, Actor: "bob", Note: "看一下 DNS", Failure: &InvestigationFailure{ErrorCode: "ai_budget_exhausted"}}},
	}
	got := src.WithoutOperators()
	d := got.Timeline[0].Detail
	if strings.Contains(d, "bob") || strings.Contains(d, "DNS") || !strings.Contains(d, `"errorCode":"ai_budget_exhausted"`) || !strings.Contains(d, `"trigger":"manual"`) {
		t.Errorf("原文去掉谁与说明、留下原因：%s", d)
	}
	if it := got.TimelineView[0]; it.Actor != "" || it.Note != "" || it.Failure == nil || it.Failure.ErrorCode != "ai_budget_exhausted" {
		t.Errorf("展示：%+v", it)
	}
	if src.Timeline[0].Detail != raw {
		t.Error("不应改原对象")
	}
}

// 维护时段的名字隐去：页头、时间线的展示与原文；读不出来的原文整条清空；发布那一种的工作负载名照给
func TestIncidentDetailWithoutWindowName(t *testing.T) {
	windowID := int64(7)
	build := func(kind string) *IncidentDetail {
		return &IncidentDetail{Incident: Incident{ID: "inc-1", Expected: &IncidentExpected{Kind: kind, Label: "名字", WindowID: &windowID}},
			Timeline:     []*IncidentTimeline{{EventType: TimelineExpectedOverdue, Detail: `{"kind":"` + kind + `","label":"名字","reason":"window_ended"}`}, {EventType: TimelineExpectedOverdue, Detail: "名字"}},
			TimelineView: []IncidentTimelineItem{{Kind: TimelineItemExpectedOverdue, Expected: &ExpectedOverdueDetail{Kind: kind, Label: "名字", Reason: "window_ended"}}}}
	}
	src := build(ExpectedKindWindow)
	got := src.WithoutNotifySettings()
	if x := got.Expected; x.Label != "" || !x.LabelHidden || x.WindowID != nil || x.Kind != ExpectedKindWindow {
		t.Errorf("页头：%+v", x)
	}
	if x := got.TimelineView[0].Expected; x.Label != "" || !x.LabelHidden || x.Reason != "window_ended" {
		t.Errorf("时间线：%+v", x)
	}
	if got.Timeline[0].Detail != `{"kind":"window","label":"","reason":"window_ended","labelHidden":true}` || got.Timeline[1].Detail != "" {
		t.Errorf("时间线原文：%q %q", got.Timeline[0].Detail, got.Timeline[1].Detail)
	}
	if src.Expected.Label != "名字" || src.Expected.WindowID == nil || src.TimelineView[0].Expected.Label != "名字" {
		t.Error("不应改原对象")
	}
	rollout := build(ExpectedKindRollout).WithoutNotifySettings()
	if rollout.Expected.Label != "名字" || rollout.Expected.LabelHidden || rollout.TimelineView[0].Expected.Label != "名字" {
		t.Errorf("发布那一种照给：%+v", rollout.Expected)
	}
}
