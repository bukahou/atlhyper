package incident

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

var viewT0 = time.Date(2026, 11, 15, 5, 53, 0, 0, time.UTC)

func TestSignalOf(t *testing.T) {
	cases := map[string]string{
		"container_anomaly": aiops.SignalContainerCrash, "deployment_impact": aiops.SignalWorkloadUnavailable,
		"critical_event": aiops.SignalK8sEvent, "restart_count": aiops.SignalRestarts, "max_container_restarts": aiops.SignalRestarts,
		"not_ready_containers": aiops.SignalNotReady, "is_running": aiops.SignalNotReady,
		"cpu_usage": aiops.SignalResource, "psi_io": aiops.SignalResource, "disk_usage": aiops.SignalResource,
		"memory_pressure": aiops.SignalNodePressure, "pid_pressure": aiops.SignalNodePressure,
		"apm_high_error_rate": aiops.SignalAPMErrors, "apm_error_rate": aiops.SignalAPMErrors, "error_rate": aiops.SignalAPMErrors,
		"apm_high_p99_latency": aiops.SignalAPMLatency, "avg_latency": aiops.SignalAPMLatency,
		"log_error_spike": aiops.SignalLogErrors, "log_error_count": aiops.SignalLogErrors, "log_warn_count": aiops.SignalLogWarnings,
		"something_new": aiops.SignalOther,
		// 告警条件的指标键：哪怕名字里带 error_rate 也归告警条件
		"runtime_goroutines": aiops.SignalRuntime, "runtime_heap_bytes": aiops.SignalRuntime, "db_pool_saturated": aiops.SignalRuntime,
		"pod.memory_limit_pct": aiops.SignalAlertCondition, "service.error_rate": aiops.SignalAlertCondition, "node.temperature": aiops.SignalAlertCondition,
	}
	for metric, want := range cases {
		if got := SignalOf(metric); got != want {
			t.Errorf("%s → %s，期望 %s", metric, got, want)
		}
	}
}

// 警告日志自己一条证据，不和没登记的指标并在一起；证据的先后照旧只看分数，不因为单列了就往前挪
func TestBuildEvidence_LogWarningsOnTheirOwn(t *testing.T) {
	record := func(metric string, score float64) *database.AIOpsIncidentSignal {
		return &database.AIOpsIncidentSignal{EntityKey: "_cluster/logs/global", Metric: metric, MaxScore: score, Hits: 1, FirstSeen: viewT0, LastSeen: viewT0}
	}
	for name, c := range map[string]struct {
		records []*database.AIOpsIncidentSignal
		want    []string
	}{
		"错误日志分数高": {[]*database.AIOpsIncidentSignal{record("log_warn_count", 0.5), record("log_error_count", 0.9), record("something_new", 0.3)}, []string{aiops.SignalLogErrors, aiops.SignalLogWarnings, aiops.SignalOther}},
		"链路报错分数高": {[]*database.AIOpsIncidentSignal{record("log_warn_count", 0.5), record("apm_error_rate", 0.6)}, []string{aiops.SignalAPMErrors, aiops.SignalLogWarnings}},
		"只有警告日志":  {[]*database.AIOpsIncidentSignal{record("log_warn_count", 0.5)}, []string{aiops.SignalLogWarnings}},
	} {
		evidence := BuildEvidence(c.records)
		var got []string
		for _, e := range evidence {
			got = append(got, e.Signal)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s：证据 %v，要 %v", name, got, c.want)
		}
		if h := BuildHeadline(evidence, 1); h.Signal != c.want[0] {
			t.Errorf("%s：结论写的是 %s，要 %s", name, h.Signal, c.want[0])
		}
	}
}

func TestCleanSignalDetail_StripsPodUID(t *testing.T) {
	raw := "BackOff: Back-off restarting failed container crasher in pod api-57464786c8-n9shq_shop-dev(8a498a3e-ef21-4b20-982f-1b69ce501aab)"
	want := "BackOff: Back-off restarting failed container crasher in pod api-57464786c8-n9shq_shop-dev"
	if got := cleanSignalDetail(raw); got != want {
		t.Errorf("得到 %q", got)
	}
	if got := cleanSignalDetail("容器 crasher: CrashLoopBackOff"); got != "容器 crasher: CrashLoopBackOff" {
		t.Errorf("没有 UID 时应原样保留，得到 %q", got)
	}
}

func TestSignalReason(t *testing.T) {
	cases := []struct{ signal, detail, want string }{
		{aiops.SignalContainerCrash, "容器 crasher: CrashLoopBackOff", "CrashLoopBackOff"},
		{aiops.SignalContainerCrash, "容器 app: OOMKilled", "OOMKilled"},
		{aiops.SignalWorkloadUnavailable, "Deployment demo/x 不可用 67%", "67"},
		{aiops.SignalK8sEvent, "BackOff: Back-off restarting failed container", "BackOff"},
		{aiops.SignalResource, "CPU 92%", ""},
		// 实际落库的原文带类别前缀（aiops.DescribeAnomaly 加的）
		{aiops.SignalContainerCrash, "容器异常: 容器 crasher: CrashLoopBackOff", "CrashLoopBackOff"},
		{aiops.SignalWorkloadUnavailable, "Deployment 影响: Deployment demo/x 不可用 100%", "100"},
		{aiops.SignalK8sEvent, "K8s 事件 BackOff: Back-off restarting failed container crasher in pod a_ns", "BackOff"},
		{aiops.SignalContainerCrash, "看不懂的格式", ""},
	}
	for _, c := range cases {
		if got := signalReason(c.signal, c.detail); got != c.want {
			t.Errorf("signalReason(%s, %q) = %q，期望 %q", c.signal, c.detail, got, c.want)
		}
	}
}

func sig(entity, metric string, first, last time.Duration, hits int, score float64, detail string) *database.AIOpsIncidentSignal {
	return &database.AIOpsIncidentSignal{IncidentID: "inc-1", EntityKey: entity, Metric: metric,
		FirstSeen: viewT0.Add(first), LastSeen: viewT0.Add(last), Hits: hits, MaxScore: score, Detail: detail}
}

// 同一信号类型跨成员、跨指标合并：中招成员数去重、首次取最早、最近取最晚、次数相加、最高分取大、原文取最近一条；按最高分排序
func TestBuildEvidence_GroupsBySignal(t *testing.T) {
	signals := []*database.AIOpsIncidentSignal{
		sig("ns/pod/a", "container_anomaly", 0, 7*time.Minute, 8, 0.9, "容器 crasher: CrashLoopBackOff"),
		sig("ns/pod/b", "container_anomaly", time.Minute, 6*time.Minute, 7, 0.8, "容器 crasher: OOMKilled"),
		sig("ns/pod/c", "container_anomaly", 2*time.Minute, 5*time.Minute, 4, 0.8, "容器 crasher: CrashLoopBackOff"),
		sig("ns/pod/a", "deployment_impact", 0, 7*time.Minute, 8, 0.95, "Deployment ns/x 不可用 100%"),
		sig("ns/pod/a", "critical_event", 0, 7*time.Minute, 8, 0.85,
			"BackOff: Back-off restarting failed container crasher in pod a_ns(8a498a3e-ef21-4b20-982f-1b69ce501aab)"),
		sig("ns/pod/b", "restart_count", 0, time.Minute, 1, 0.2, "重启 3 次"),
		sig("ns/pod/b", "max_container_restarts", 0, 2*time.Minute, 2, 0.3, "最大重启 3 次"),
	}
	evidence := BuildEvidence(signals)
	if len(evidence) != 4 {
		t.Fatalf("应合并成 4 类，实际 %d: %+v", len(evidence), evidence)
	}
	order := []string{aiops.SignalWorkloadUnavailable, aiops.SignalContainerCrash, aiops.SignalK8sEvent, aiops.SignalRestarts}
	for i, want := range order {
		if evidence[i].Signal != want {
			t.Fatalf("第 %d 条应是 %s，实际 %s", i, want, evidence[i].Signal)
		}
	}
	crash := evidence[1]
	if crash.AffectedMembers != 3 || !crash.FirstSeen.Equal(viewT0) || !crash.LastSeen.Equal(viewT0.Add(7*time.Minute)) ||
		crash.Hits != 19 || crash.MaxScore != 0.9 || crash.Detail != "容器 crasher: CrashLoopBackOff" || crash.Reason != "CrashLoopBackOff" {
		t.Errorf("容器崩溃这一类合并不对: %+v", crash)
	}
	if evidence[0].Reason != "100" || evidence[0].AffectedMembers != 1 {
		t.Errorf("不可用比例应解析为 100: %+v", evidence[0])
	}
	if evidence[2].Reason != "BackOff" || evidence[2].Detail != "BackOff: Back-off restarting failed container crasher in pod a_ns" {
		t.Errorf("K8s 事件的原因与去 UID 不对: %+v", evidence[2])
	}
	if restarts := evidence[3]; restarts.AffectedMembers != 1 || restarts.Hits != 3 {
		t.Errorf("同一成员的两个重启指标算一个成员、次数相加: %+v", restarts)
	}

	if got := BuildEvidence(nil); got == nil || len(got) != 0 {
		t.Errorf("没有信号时应是空切片，实际 %v", got)
	}
}

// 告警条件按指标分行，原因是指标键（前端换成指标名）；不从原文里解析
func TestBuildEvidence_AlertConditionPerMetric(t *testing.T) {
	signals := []*database.AIOpsIncidentSignal{
		sig("ns/pod/a", "pod.memory_limit_pct", 0, time.Minute, 1, 0.8, "告警条件「内存」：2.7% > 1.0%"),
		sig("ns/pod/b", "pod.memory_limit_pct", 0, 2*time.Minute, 2, 0.8, "告警条件「内存」：3.1% > 1.0%"),
		sig("ns/pod/a", "pod.cpu_limit_pct", 0, time.Minute, 1, 0.6, "告警条件「CPU」：90% > 80%"),
	}
	evidence := BuildEvidence(signals)
	if len(evidence) != 2 {
		t.Fatalf("两项指标两行：%+v", evidence)
	}
	if e := evidence[0]; e.Signal != aiops.SignalAlertCondition || e.Reason != "pod.memory_limit_pct" || e.AffectedMembers != 2 || e.Hits != 3 {
		t.Errorf("内存那行：%+v", e)
	}
	if e := evidence[1]; e.Signal != aiops.SignalAlertCondition || e.Reason != "pod.cpu_limit_pct" {
		t.Errorf("CPU 那行：%+v", e)
	}
}

func TestBuildHeadline(t *testing.T) {
	if BuildHeadline(nil, 3) != nil {
		t.Error("没有证据时结论应为 nil")
	}
	evidence := []aiops.IncidentEvidence{{Signal: aiops.SignalContainerCrash, Reason: "CrashLoopBackOff", AffectedMembers: 3}}
	got := BuildHeadline(evidence, 3)
	if got == nil || got.Signal != aiops.SignalContainerCrash || got.Reason != "CrashLoopBackOff" || got.AffectedMembers != 3 || got.TotalMembers != 3 {
		t.Errorf("结论不对: %+v", got)
	}
}

// 警告日志的分数比报错、错误日志还高时，结论先说报错或错误日志（取分数高的那一种）：警告不是出错。
// 没有这两种时照旧只看分数，别的信号的先后不变
func TestBuildHeadline_WarningsBehindErrors(t *testing.T) {
	record := func(metric string, score float64) *database.AIOpsIncidentSignal {
		return &database.AIOpsIncidentSignal{EntityKey: "_cluster/logs/global", Metric: metric, MaxScore: score, Hits: 1, FirstSeen: viewT0, LastSeen: viewT0}
	}
	for name, c := range map[string]struct {
		records []*database.AIOpsIncidentSignal
		want    string
	}{
		"警告日志分数比错误日志高": {[]*database.AIOpsIncidentSignal{record("log_warn_count", 0.9), record("log_error_count", 0.5)}, aiops.SignalLogErrors},
		"警告日志分数比链路报错高": {[]*database.AIOpsIncidentSignal{record("log_warn_count", 0.9), record("apm_error_rate", 0.5)}, aiops.SignalAPMErrors},
		"两种都有取分数高的":    {[]*database.AIOpsIncidentSignal{record("log_warn_count", 0.9), record("apm_error_rate", 0.5), record("log_error_count", 0.7)}, aiops.SignalLogErrors},
		"只有警告日志与变慢":    {[]*database.AIOpsIncidentSignal{record("log_warn_count", 0.9), record("avg_latency", 0.5)}, aiops.SignalLogWarnings},
		"只有警告日志与没登记的":  {[]*database.AIOpsIncidentSignal{record("log_warn_count", 0.9), record("something_new", 0.5)}, aiops.SignalLogWarnings},
		"只有警告日志":       {[]*database.AIOpsIncidentSignal{record("log_warn_count", 0.9)}, aiops.SignalLogWarnings},
	} {
		evidence := BuildEvidence(c.records)
		if evidence[0].Signal != aiops.SignalLogWarnings {
			t.Fatalf("%s：证据的先后只看分数，第一条要是警告日志，现在是 %s", name, evidence[0].Signal)
		}
		chosen := slices.IndexFunc(evidence, func(e aiops.IncidentEvidence) bool { return e.Signal == c.want })
		h := BuildHeadline(evidence, 1)
		if h.Signal != c.want || h.Reason != evidence[chosen].Reason || h.AffectedMembers != evidence[chosen].AffectedMembers {
			t.Errorf("%s：结论写的是 %s（%q，%d 个），要 %s（%q，%d 个）", name, h.Signal, h.Reason, h.AffectedMembers,
				c.want, evidence[chosen].Reason, evidence[chosen].AffectedMembers)
		}
	}
}

func entry(offset time.Duration, eventType, detail string) *aiops.IncidentTimeline {
	return &aiops.IncidentTimeline{Timestamp: viewT0.Add(offset), EventType: eventType, Detail: detail}
}

// 状态与严重度的变化逐条转成结构化记录；检测记录合并成一条放在最后
func TestBuildTimelineView(t *testing.T) {
	timeline := []*aiops.IncidentTimeline{
		entry(0, aiops.TimelineStateChange, "状态变更: healthy → warning"),
		entry(0, aiops.TimelineAnomalyDetected, "容器 crasher: CrashLoopBackOff"),
		entry(30*time.Second, aiops.TimelineSeverityRaised, "严重度升高 → high (风险 77)"),
		entry(30*time.Second, aiops.TimelineAnomalyDetected, "x"),
		entry(5*time.Minute, aiops.TimelineStateChange, "状态变更 → incident (风险 88)"),
		entry(5*time.Minute, aiops.TimelineAnomalyDetected, "x"),
		entry(15*time.Minute, aiops.TimelineRecoveryStarted, "状态变更 → recovery (对象已删除)"),
		entry(20*time.Minute, aiops.TimelineRecurrence, "复发 (风险 60)"),
		entry(25*time.Minute, aiops.TimelineRootCauseIdentified, "旧版本写下的记录"),
		entry(30*time.Minute, aiops.TimelineStateChange, "事件已关闭: 恢复观察期满"),
		entry(31*time.Minute, aiops.TimelineStateChange, "事件已关闭: 主体长时间没有数据（对象已删除或 Station 断连）"),
	}
	view := BuildTimelineView(timeline)
	kinds := []string{aiops.TimelineItemCreated, aiops.TimelineItemSeverityRaised, aiops.TimelineItemEscalated,
		aiops.TimelineItemRecoveryStarted, aiops.TimelineItemRecurred, aiops.TimelineItemNote,
		aiops.TimelineItemClosed, aiops.TimelineItemClosedStale, aiops.TimelineItemAnomaly}
	if len(view) != len(kinds) {
		t.Fatalf("应有 %d 条，实际 %d: %+v", len(kinds), len(view), view)
	}
	for i, want := range kinds {
		if view[i].Kind != want {
			t.Errorf("第 %d 条应是 %s，实际 %s", i, want, view[i].Kind)
		}
	}
	if view[1].Severity != "high" || view[1].Risk == nil || *view[1].Risk != 77 {
		t.Errorf("严重度升高应带档位与风险: %+v", view[1])
	}
	if view[2].Risk == nil || *view[2].Risk != 88 || view[4].Risk == nil || *view[4].Risk != 60 {
		t.Errorf("升级 / 复发应带风险: %+v %+v", view[2], view[4])
	}
	if view[3].Reason != TimelineReasonSubjectDeleted || view[3].Risk != nil {
		t.Errorf("对象删除引起的恢复应带原因码、不带风险: %+v", view[3])
	}
	if view[0].Risk != nil {
		t.Errorf("开事件的记录里没有风险，不应编一个: %+v", view[0])
	}
	if view[5].Detail != "旧版本写下的记录" {
		t.Errorf("认不出的类型原文放在 detail: %+v", view[5])
	}
	anomaly := view[8]
	if anomaly.Count != 3 || anomaly.FirstAt == nil || !anomaly.FirstAt.Equal(viewT0) || anomaly.LastAt == nil ||
		!anomaly.LastAt.Equal(viewT0.Add(5*time.Minute)) || !anomaly.At.Equal(viewT0) {
		t.Errorf("检测记录应合并成一条: %+v", anomaly)
	}

	if got := BuildTimelineView(nil); got == nil || len(got) != 0 {
		t.Errorf("没有时间线时应是空切片，实际 %v", got)
	}
}

func TestBuildEvidenceStatus(t *testing.T) {
	recorded := []aiops.IncidentEvidence{{Signal: aiops.SignalContainerCrash}}
	propagation := entry(0, aiops.TimelineAnomalyDetected, propagationOnlyDetail)
	local := entry(0, aiops.TimelineAnomalyDetected, "容器异常: 容器 app: CrashLoopBackOff")
	state := entry(0, aiops.TimelineStateChange, "状态变更: healthy → warning")

	cases := []struct {
		name     string
		evidence []aiops.IncidentEvidence
		timeline []*aiops.IncidentTimeline
		want     string
	}{
		{"有证据", recorded, []*aiops.IncidentTimeline{local}, aiops.EvidenceRecorded},
		{"检测记录全是依赖传播", nil, []*aiops.IncidentTimeline{state, propagation, propagation}, aiops.EvidencePropagationOnly},
		{"有本地信号的检测记录但没有证据行：改版前", nil, []*aiops.IncidentTimeline{propagation, local}, aiops.EvidenceNotRecorded},
		{"连检测记录都没有：更早的事件", nil, []*aiops.IncidentTimeline{state}, aiops.EvidenceNotRecorded},
	}
	for _, c := range cases {
		if got := BuildEvidenceStatus(c.evidence, c.timeline); got != c.want {
			t.Errorf("%s：得到 %s，期望 %s", c.name, got, c.want)
		}
	}
}

// 工作负载不可用排在最前、同时有容器崩溃：结论用崩溃作主证据，不可用比例作为影响带上
func TestBuildHeadline_CauseWithImpact(t *testing.T) {
	evidence := []aiops.IncidentEvidence{
		{Signal: aiops.SignalWorkloadUnavailable, Reason: "100", AffectedMembers: 3, MaxScore: 0.95},
		{Signal: aiops.SignalContainerCrash, Reason: "CrashLoopBackOff", AffectedMembers: 3, MaxScore: 0.9},
		{Signal: aiops.SignalK8sEvent, Reason: "BackOff", AffectedMembers: 3, MaxScore: 0.85},
	}
	got := BuildHeadline(evidence, 3)
	if got.Signal != aiops.SignalContainerCrash || got.Reason != "CrashLoopBackOff" || got.UnavailablePercent == nil || *got.UnavailablePercent != 100 {
		t.Errorf("应以崩溃为主证据并带上不可用 100%%: %+v", got)
	}
	onlyUnavailable := BuildHeadline(evidence[:1], 3)
	if onlyUnavailable.Signal != aiops.SignalWorkloadUnavailable || onlyUnavailable.UnavailablePercent != nil {
		t.Errorf("只有不可用时照旧: %+v", onlyUnavailable)
	}
}

// 方案的几步：结构化读回（谁批准的、哪个方案、改什么、改哪个对象、结果的说明代码），不带风险；详情读不出来的按原文
func TestBuildTimelineView_PlanSteps(t *testing.T) {
	obj := "shop/deployment/api"
	plan := func(offset time.Duration, kind, detail string) *aiops.IncidentTimeline {
		e := entry(offset, kind, detail)
		e.EntityKey = obj
		return e
	}
	view := BuildTimelineView([]*aiops.IncidentTimeline{
		entry(0, aiops.TimelineStateChange, "状态变更: healthy → warning"),
		plan(time.Minute, aiops.TimelinePlanApproved, `{"planId":"plan-1","change":"set_resources","actor":"alice"}`),
		plan(2*time.Minute, aiops.TimelinePlanExecuted, `{"planId":"plan-1","change":"set_resources"}`),
		plan(12*time.Minute, aiops.TimelinePlanSucceeded, `{"planId":"plan-1","change":"set_resources","code":"criteria_met"}`),
		plan(13*time.Minute, aiops.TimelinePlanFailed, `不是 JSON`),
		plan(14*time.Minute, aiops.TimelinePlanApproved, `{"planId":"plan-2","change":"restart","actor":"atlhyper"}`),
	})
	if auto := view[5]; auto.Plan == nil || !auto.Plan.Auto || auto.Actor != "" {
		t.Errorf("AtlHyper 自己执行的：%+v %+v", auto, auto.Plan)
	}
	view = view[:5]
	if len(view) != 5 {
		t.Fatalf("应有 5 条：%+v", view)
	}
	approved, executed, succeeded, broken := view[1], view[2], view[3], view[4]
	if approved.Kind != aiops.TimelinePlanApproved || approved.Actor != "alice" || approved.Risk != nil || approved.Plan == nil ||
		!reflect.DeepEqual(*approved.Plan, aiops.IncidentTimelinePlan{ID: "plan-1", Change: "set_resources", Namespace: "shop", Name: "api", Gaps: []aiops.PlanNeedGap{}}) {
		t.Errorf("批准：%+v %+v", approved, approved.Plan)
	}
	if executed.Kind != aiops.TimelinePlanExecuted || executed.Actor != "" || executed.Plan == nil {
		t.Errorf("执行完成：%+v", executed)
	}
	if succeeded.Kind != aiops.TimelinePlanSucceeded || succeeded.Plan == nil || succeeded.Plan.Code != "criteria_met" {
		t.Errorf("达标：%+v %+v", succeeded, succeeded.Plan)
	}
	if broken.Kind != aiops.TimelineItemNote || broken.Detail != "" || broken.Reason != TimelineReasonUnreadable || broken.Plan != nil {
		t.Errorf("读不出来的只给原因码、不带原文：%+v", broken)
	}
}

// 「风险回落，进入恢复观察」不带风险数：记下的是回落前的值（峰值），与「回落」对不上
func TestBuildTimelineView_RecoveryWithoutRisk(t *testing.T) {
	view := BuildTimelineView([]*aiops.IncidentTimeline{{Timestamp: time.Now(), EventType: aiops.TimelineRecoveryStarted, Detail: "状态变更 → recovery (风险 70)"}})
	if len(view) != 1 || view[0].Kind != aiops.TimelineItemRecoveryStarted || view[0].Risk != nil {
		t.Errorf("恢复观察不带风险数：%+v", view)
	}
}

// 复发没有重新自动调查：读回原因与上次的时刻；读不出来的按原文
func TestBuildTimelineView_InvestigationSkipped(t *testing.T) {
	view := BuildTimelineView([]*aiops.IncidentTimeline{
		entry(0, aiops.TimelineInvestigationSkipped, `{"reason":"interval","lastAt":"2026-12-07T02:11:00Z","runs":1,"afterSeconds":21600,"perDay":3}`),
		entry(time.Minute, aiops.TimelineInvestigationSkipped, `不是 JSON`),
	})
	if len(view) != 2 {
		t.Fatalf("%+v", view)
	}
	s := view[0]
	if s.Kind != aiops.TimelineItemInvestigationSkipped || s.Risk != nil || s.Skip == nil || s.Skip.Reason != aiops.InvestigationSkipInterval ||
		!s.Skip.LastAt.Equal(time.Date(2026, 12, 7, 2, 11, 0, 0, time.UTC)) || s.Skip.AfterSeconds != 21600 || s.Skip.PerDay != 3 || s.Skip.Runs != 1 {
		t.Errorf("没重新调查：%+v %+v", s, s.Skip)
	}
	if view[1].Kind != aiops.TimelineItemNote || view[1].Skip != nil {
		t.Errorf("读不出来的按原文：%+v", view[1])
	}
}
