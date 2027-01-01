package source

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

func transition(kind aiops.TransitionKind, change func(*aiops.IncidentTransition)) aiops.IncidentTransition {
	t := aiops.IncidentTransition{
		Kind: kind, IncidentID: "inc-123", ClusterID: "prod", SubjectKey: "shop/deployment/api",
		RootCause: "shop/pod/api-7d9f", Members: []string{"shop/pod/api-7d9f", "shop/pod/api-x2k4"},
		FromState: aiops.StateWarning, ToState: aiops.StateIncident,
		Severity: "high", RFinal: 0.66, PeakRisk: 0.72, Recurrence: 0, Occurrences24h: 1, At: sourceNow,
	}
	if change != nil {
		change(&t)
	}
	return t
}

// 事件状态变化 → 告警的对照表：每一行一个用例
func TestIncidentAlert_TransitionTable(t *testing.T) {
	policy := database.DefaultNotifyPolicy() // 事件告警开启，反复阈值 3

	cases := []struct {
		name       string
		transition aiops.IncidentTransition
		wantAlert  bool
		wantStatus alert.Status
		wantKind   alert.Kind
		wantQuiet  bool
	}{
		{"escalated：进入事件中 → 触发",
			transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) { t.ReachedIncident = true }),
			true, alert.StatusFiring, alert.KindFiring, false},
		{"severity_raised 且事件处于事件中 → 升级",
			transition(aiops.TransitionSeverityRaised, func(t *aiops.IncidentTransition) {
				t.FromState, t.ToState, t.Severity, t.ReachedIncident = aiops.StateIncident, aiops.StateIncident, "critical", true
			}),
			true, alert.StatusFiring, alert.KindEscalated, false},
		{"severity_raised 但事件只在警告、不到「高」 → 不产生告警",
			transition(aiops.TransitionSeverityRaised, func(t *aiops.IncidentTransition) {
				t.FromState, t.ToState, t.Severity = aiops.StateWarning, aiops.StateWarning, "medium"
			}),
			false, "", "", false},
		{"recovery_started（升级过的事件）→ 结束，发恢复通知",
			transition(aiops.TransitionRecoveryStarted, func(t *aiops.IncidentTransition) {
				t.FromState, t.ToState, t.ReachedIncident = aiops.StateIncident, aiops.StateRecovery, true
			}),
			true, alert.StatusResolved, alert.KindResolved, false},
		{"recurred，事件升级过 → 复发",
			transition(aiops.TransitionRecurred, func(t *aiops.IncidentTransition) {
				t.FromState, t.ToState, t.ReachedIncident, t.Recurrence, t.Occurrences24h = aiops.StateRecovery, aiops.StateWarning, true, 2, 3
			}),
			true, alert.StatusFiring, alert.KindRecurred, false},
		{"recurred，没升级过，24 小时内次数达到阈值 → 反复",
			transition(aiops.TransitionRecurred, func(t *aiops.IncidentTransition) {
				t.FromState, t.ToState, t.Recurrence, t.Occurrences24h = aiops.StateRecovery, aiops.StateWarning, 2, 3
			}),
			true, alert.StatusFiring, alert.KindFlapping, false},
		{"recurred，没升级过，次数不到阈值 → 不产生告警",
			transition(aiops.TransitionRecurred, func(t *aiops.IncidentTransition) {
				t.FromState, t.ToState, t.Recurrence, t.Occurrences24h = aiops.StateRecovery, aiops.StateWarning, 1, 2
			}),
			false, "", "", false},
		{"created，不到「高」 → 不产生告警",
			transition(aiops.TransitionCreated, func(t *aiops.IncidentTransition) {
				t.FromState, t.ToState, t.Severity = aiops.StateHealthy, aiops.StateWarning, "medium"
			}),
			false, "", "", false},
		{"closed → 结束仍在持续的（反复类）告警，发恢复通知",
			transition(aiops.TransitionClosed, func(t *aiops.IncidentTransition) {
				t.FromState, t.ToState, t.Members = aiops.StateRecovery, aiops.StateStable, nil
			}),
			true, alert.StatusResolved, alert.KindResolved, false},
		{"closed_stale → 结束，不发恢复通知",
			transition(aiops.TransitionClosedStale, func(t *aiops.IncidentTransition) {
				t.ToState, t.Members, t.ReachedIncident = aiops.StateStable, nil, true
			}),
			true, alert.StatusResolved, alert.KindResolved, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, produced := IncidentAlert(c.transition, policy)
			if produced != c.wantAlert {
				t.Fatalf("是否产生告警 = %v，期望 %v", produced, c.wantAlert)
			}
			if !produced {
				return
			}
			if got.Status != c.wantStatus || got.Kind != c.wantKind || got.Quiet != c.wantQuiet {
				t.Errorf("状态 / 种类 / 安静 = %s / %s / %v，期望 %s / %s / %v",
					got.Status, got.Kind, got.Quiet, c.wantStatus, c.wantKind, c.wantQuiet)
			}
			if got.Fingerprint != "incident:inc-123" || got.Source != alert.SourceIncident || got.ClusterID != "prod" {
				t.Errorf("指纹 / 来源 / 集群不对: %+v", got)
			}
		})
	}
}

// 没升级过的事件进入恢复观察：标明没升级过，怎么收尾由管道按告诉过人的那一条定（反复类要等事件关闭，否则每抖一次就是两条）
func TestIncidentAlert_RecoveryOfNeverEscalatedIncident(t *testing.T) {
	recovery := func(reached bool) aiops.IncidentTransition {
		return transition(aiops.TransitionRecoveryStarted, func(t *aiops.IncidentTransition) {
			t.FromState, t.ToState, t.ReachedIncident = aiops.StateWarning, aiops.StateRecovery, reached
		})
	}
	for _, reached := range []bool{false, true} {
		a, produced := IncidentAlert(recovery(reached), database.DefaultNotifyPolicy())
		if !produced || a.NeverEscalated == reached || a.Status != alert.StatusResolved || a.Quiet {
			t.Errorf("升级过 %v：%v %+v", reached, produced, a)
		}
	}
}

// 「高」以上的开立、升到「高」的那一刻就告诉人；中、低照旧等升级。计划内的、事件通知关掉的不发；条件开的由升级那条说
func TestIncidentAlert_HighTellsAtOnce(t *testing.T) {
	policy := database.DefaultNotifyPolicy()
	warning := func(kind aiops.TransitionKind, severity, from string, more ...func(*aiops.IncidentTransition)) aiops.IncidentTransition {
		return transition(kind, func(t *aiops.IncidentTransition) {
			t.FromState, t.ToState, t.ReachedIncident, t.Severity, t.PreviousSeverity, t.RFinal = aiops.StateHealthy, aiops.StateWarning, false, severity, from, 0.75
			for _, m := range more {
				m(t)
			}
		})
	}
	for name, c := range map[string]struct {
		t    aiops.IncidentTransition
		want alert.Kind // 空 = 不发
	}{
		"开立就是高":         {warning(aiops.TransitionCreated, "high", ""), alert.KindFiring},
		"开立就是严重":        {warning(aiops.TransitionCreated, "critical", ""), alert.KindFiring},
		"开立是中":          {warning(aiops.TransitionCreated, "medium", ""), ""},
		"没升级，中升到高":      {warning(aiops.TransitionSeverityRaised, "high", "medium"), alert.KindFiring},
		"没升级，低升到中":      {warning(aiops.TransitionSeverityRaised, "medium", "low"), ""},
		"没升级，高升到严重":     {warning(aiops.TransitionSeverityRaised, "critical", "high"), alert.KindEscalated},
		"没升级就好了、又坏的等升级": {warning(aiops.TransitionRecurred, "high", ""), ""},
		"计划内的":          {warning(aiops.TransitionCreated, "critical", "", func(t *aiops.IncidentTransition) { t.Expected = &aiops.ExpectedInterruption{} }), ""},
		"条件开的":          {warning(aiops.TransitionCreated, "critical", "", func(t *aiops.IncidentTransition) { t.Condition = &aiops.ConditionTrigger{Name: "P99"} }), ""},
		"计划内的转成正常故障": {warning(aiops.TransitionExpectedOverdue, "high", "", func(t *aiops.IncidentTransition) {
			t.Overdue = &aiops.ExpectedOverdueDetail{Reason: aiops.OverdueStillDown}
		}), alert.KindFiring},
		"转的时候读不到数据": {warning(aiops.TransitionExpectedOverdue, "high", "", func(t *aiops.IncidentTransition) {
			t.Overdue = &aiops.ExpectedOverdueDetail{Reason: aiops.OverdueCannotTell}
		}), ""},
	} {
		a, produced := IncidentAlert(c.t, policy)
		if produced != (c.want != "") || produced && a.Kind != c.want {
			t.Errorf("%s：发 %v、%s，要 %q", name, produced, a.Kind, c.want)
		}
	}
	policy.IncidentAlertsEnabled = false
	if _, produced := IncidentAlert(warning(aiops.TransitionCreated, "critical", ""), policy); produced {
		t.Error("事件通知关掉了不发")
	}
}

func TestIncidentAlert_Content(t *testing.T) {
	escalated := transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) {
		t.ReachedIncident, t.Recurrence, t.Occurrences24h = true, 2, 3
	})
	got, _ := IncidentAlert(escalated, database.DefaultNotifyPolicy())

	if got.Severity != alert.SeverityHigh || !got.StartsAt.Equal(sourceNow) || got.Title == "" || got.Summary == "" {
		t.Errorf("基本字段不对: %+v", got)
	}
	if got.Title != "Deployment shop/api 风险异常" {
		t.Errorf("标题与页面同一种说法（类型 命名空间/名字 风险异常），实际 %q", got.Title)
	}
	wantLabels := map[string]string{alert.LabelNamespace: "shop", alert.LabelSubject: "shop/deployment/api", alert.LabelSubjectType: "deployment"}
	for key, want := range wantLabels {
		if got.Labels[key] != want {
			t.Errorf("标签 %s = %q，期望 %q", key, got.Labels[key], want)
		}
	}
	wantDetails := map[string]string{
		alert.DetailIncidentID: "inc-123", alert.DetailRootCause: "shop/pod/api-7d9f", alert.DetailMemberCount: "2",
		alert.DetailMembers: "shop/pod/api-7d9f, shop/pod/api-x2k4", alert.DetailPeakRisk: "72",
		alert.DetailRecurrence: "2", alert.DetailOccurrences24h: "3",
	}
	for key, want := range wantDetails {
		if got.Details[key] != want {
			t.Errorf("详情 %s = %q，期望 %q", key, got.Details[key], want)
		}
	}
}

// 关闭类的变化不带成员：结束告警时不能把成员数、根因这些已有的详情冲成空
// 告警的开始时间是这一轮异常开始的时刻（建事件或复发），不是升级那一刻：通知里的持续时间按它算
func TestIncidentAlert_StartsAtEpisodeStart(t *testing.T) {
	episodeStart := sourceNow.Add(-6 * time.Minute)
	escalated := transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) {
		t.ReachedIncident, t.EpisodeStartedAt = true, episodeStart
	})
	got, ok := IncidentAlert(escalated, database.DefaultNotifyPolicy())
	if !ok || !got.StartsAt.Equal(episodeStart) {
		t.Errorf("开始时间应是这一轮异常的起点 %v，实际 %v", episodeStart, got.StartsAt)
	}

	// 没有起点（旧数据等）：退回到这条变化的时刻
	noStart := transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) { t.ReachedIncident = true })
	if got, _ := IncidentAlert(noStart, database.DefaultNotifyPolicy()); !got.StartsAt.Equal(sourceNow) {
		t.Errorf("没有起点时应用变化的时刻，实际 %v", got.StartsAt)
	}
}

func TestIncidentAlert_ClosingTransitionOmitsEmptyDetails(t *testing.T) {
	closed := transition(aiops.TransitionClosed, func(t *aiops.IncidentTransition) { t.Members, t.RootCause = nil, "" })
	got, _ := IncidentAlert(closed, database.DefaultNotifyPolicy())
	for _, key := range []string{alert.DetailMemberCount, alert.DetailMembers, alert.DetailRootCause} {
		if _, present := got.Details[key]; present {
			t.Errorf("没有值的详情 %s 不应出现（会覆盖告警里已有的值）", key)
		}
	}
	if got.EndsAt == nil || !got.EndsAt.Equal(sourceNow) {
		t.Errorf("结束时间应为变化发生的时刻: %v", got.EndsAt)
	}
}

func TestIncidentAlert_ClusterScopedSubjectHasNoNamespace(t *testing.T) {
	node := transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) { t.SubjectKey = "_cluster/node/worker-1" })
	got, _ := IncidentAlert(node, database.DefaultNotifyPolicy())
	if got.Labels[alert.LabelNamespace] != "" || got.Labels[alert.LabelSubjectType] != "node" || got.Labels[alert.LabelSubject] != "_cluster/node/worker-1" {
		t.Errorf("集群级主体不应有命名空间标签: %v", got.Labels)
	}
}

func TestIncidentAlert_UnknownSeverityFallsBackToLow(t *testing.T) {
	odd := transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) { t.Severity = "" })
	got, _ := IncidentAlert(odd, database.DefaultNotifyPolicy())
	if got.Severity != alert.SeverityLow {
		t.Errorf("认不出的严重度按 low 处理，实际 %q", got.Severity)
	}
}

// 警告级反复的阈值来自策略；0 = 不通知
func TestIncidentAlert_FlapThresholdFromPolicy(t *testing.T) {
	flapping := func(occurrences int) aiops.IncidentTransition {
		return transition(aiops.TransitionRecurred, func(t *aiops.IncidentTransition) {
			t.FromState, t.ToState, t.Occurrences24h = aiops.StateRecovery, aiops.StateWarning, occurrences
		})
	}
	cases := []struct {
		threshold, occurrences int
		want                   bool
	}{
		{3, 2, false}, {3, 3, true}, {3, 9, true}, {5, 4, false}, {5, 5, true}, {0, 99, false},
	}
	for _, c := range cases {
		policy := database.DefaultNotifyPolicy()
		policy.WarningFlapThreshold = c.threshold
		if _, produced := IncidentAlert(flapping(c.occurrences), policy); produced != c.want {
			t.Errorf("阈值 %d、发生 %d 次：是否通知 = %v，期望 %v", c.threshold, c.occurrences, produced, c.want)
		}
	}
}

// 关掉事件告警：不再产生新的告警；已有告警的结束仍然放行，否则它们永远停在「持续中」
func TestIncidentAlert_DisabledByPolicy(t *testing.T) {
	policy := database.DefaultNotifyPolicy()
	policy.IncidentAlertsEnabled = false

	opening := []aiops.IncidentTransition{
		transition(aiops.TransitionEscalated, nil),
		transition(aiops.TransitionSeverityRaised, func(t *aiops.IncidentTransition) { t.FromState = aiops.StateIncident }),
		transition(aiops.TransitionRecurred, func(t *aiops.IncidentTransition) { t.ReachedIncident = true }),
		transition(aiops.TransitionRecurred, func(t *aiops.IncidentTransition) { t.Occurrences24h = 9 }),
	}
	for _, tr := range opening {
		if _, produced := IncidentAlert(tr, policy); produced {
			t.Errorf("事件告警关闭时 %s 不应产生告警", tr.Kind)
		}
	}
	closing := transition(aiops.TransitionRecoveryStarted, func(t *aiops.IncidentTransition) { t.ReachedIncident = true })
	if got, produced := IncidentAlert(closing, policy); !produced || got.Status != alert.StatusResolved {
		t.Error("事件告警关闭时，已有告警的结束仍应放行")
	}
}

// 订阅回调只入队：转换推迟到管道协程里、拿到当前策略之后才做
func TestIncidentSource_OnTransitionOnlyEnqueues(t *testing.T) {
	submitter := &fakeSubmitter{}
	src := NewIncidentSource(submitter)

	members := []string{"shop/pod/api-7d9f"}
	src.OnTransition(transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) { t.Members = members }))
	src.OnTransition(transition(aiops.TransitionCreated, func(t *aiops.IncidentTransition) { t.Severity = "medium" })) // 「高」以下的建事件不产生告警：不占队列

	if len(submitter.alerts) != 0 || len(submitter.deferred) != 1 {
		t.Fatalf("应只入队一个延迟构造，实际 alerts=%d deferred=%d", len(submitter.alerts), len(submitter.deferred))
	}
	members[0] = "被调用方改写" // 引擎之后复用了这块内存：入队的那份不受影响
	got, produced := submitter.deferred[0](database.DefaultNotifyPolicy())
	if !produced || got.Kind != alert.KindFiring || got.Details[alert.DetailMembers] != "shop/pod/api-7d9f" {
		t.Errorf("延迟构造的结果不对: %+v", got)
	}

	// 队列满：丢弃，不阻塞、不 panic
	submitter.refuse = true
	start := time.Now()
	src.OnTransition(transition(aiops.TransitionEscalated, nil))
	if time.Since(start) > time.Second {
		t.Error("队列满时回调应立即返回")
	}
}

// 对象删除引起的恢复：照常结束告警（发恢复通知），摘要写明是删除
func TestIncidentAlert_RecoveryBecauseSubjectDeleted(t *testing.T) {
	gone := transition(aiops.TransitionRecoveryStarted, func(t *aiops.IncidentTransition) {
		t.ReachedIncident, t.SubjectGone = true, true
	})
	got, ok := IncidentAlert(gone, database.DefaultNotifyPolicy())
	if !ok || got.Status != alert.StatusResolved || got.Quiet || !strings.Contains(got.Summary, "对象已经删掉了") {
		t.Errorf("对象删除应发恢复通知并写明原因: ok=%v %+v", ok, got)
	}
}

func TestIncidentAlert_ConditionIncident(t *testing.T) {
	policy := database.DefaultNotifyPolicy()
	cond := &aiops.ConditionTrigger{ID: "cond-1", Name: "下单错误率", Op: "gt", Threshold: 5, Unit: "percent", Value: 8.25, ForSeconds: 300}
	base := aiops.IncidentTransition{IncidentID: "inc-1", ClusterID: "c1", SubjectKey: "shop/service/checkout", RootCause: "shop/service/checkout",
		Severity: "critical", ReachedIncident: true, Condition: cond, At: time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)}

	esc := base
	esc.Kind = aiops.TransitionEscalated
	a, ok := IncidentAlert(esc, policy)
	if !ok || a.Summary != "「下单错误率」过线：现在 8.2%，高于 5.0%，已持续 5 分钟" {
		t.Errorf("过线：%v %q", ok, a.Summary)
	}
	rec := base
	rec.Kind = aiops.TransitionRecurred
	if _, ok := IncidentAlert(rec, policy); ok {
		t.Error("条件事件的复发由紧接着的升级通知，不发两条")
	}
	back := base
	back.Kind = aiops.TransitionRecoveryStarted
	if a, ok := IncidentAlert(back, policy); !ok || a.Summary != "「下单错误率」回到线内了，一共坏了 不到 1 分钟" {
		t.Errorf("回到线内：%v %q", ok, a.Summary)
	}
}

// 自带检测（从外面打不开、证书快到期）开的事件：标题按域名写（与页面送达记录同一种说法），过线与回到线内各一句；
// 复发由紧接着的升级通知；值只在过线类变化里写（恢复时保留上一次的）
func TestIncidentAlert_DetectorIncident(t *testing.T) {
	policy := database.DefaultNotifyPolicy()
	base := aiops.IncidentTransition{IncidentID: "inc-1", ClusterID: "c1", SubjectKey: "shop/ingress/web", RootCause: "shop/ingress/web",
		Severity: "critical", ReachedIncident: true, At: time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC),
		Detector: &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "shop.example.com", Value: 4}}

	esc := base
	esc.Kind = aiops.TransitionEscalated
	a, ok := IncidentAlert(esc, policy)
	if !ok || a.Title != "shop.example.com 从外面打不开" || a.Summary != "shop.example.com 从外面打不开，连着 4 次了" {
		t.Errorf("过线：%v %q %q", ok, a.Title, a.Summary)
	}
	if a.Details[alert.DetailProbeHost] != "shop.example.com" || a.Details[alert.DetailProbeCheck] != alert.ProbeCheckUnreachable || a.Details[alert.DetailProbeFailures] != "4" {
		t.Errorf("详情：%v", a.Details)
	}
	if code, params := alert.TitlePhraseOf(a); code != alert.TitleProbeUnreachable || params["host"] != "shop.example.com" {
		t.Errorf("送达记录的标题：%s %v", code, params)
	}
	rec := base
	rec.Kind = aiops.TransitionRecurred
	if _, ok := IncidentAlert(rec, policy); ok {
		t.Error("复发由紧接着的升级通知，不发两条")
	}
	back := base
	back.Kind = aiops.TransitionRecoveryStarted
	a, ok = IncidentAlert(back, policy)
	if !ok || a.Summary != "shop.example.com 从外面打得开了，一共坏了 不到 1 分钟" || a.Details[alert.DetailProbeFailures] != "" {
		t.Errorf("回到线内：%v %q %v", ok, a.Summary, a.Details)
	}

	cert := base
	cert.Kind, cert.Severity = aiops.TransitionEscalated, "medium"
	cert.Detector = &aiops.DetectorTrigger{Key: "cert_expiring", Target: "shop.example.com", Value: 5}
	a, ok = IncidentAlert(cert, policy)
	if !ok || a.Title != "shop.example.com 的证书快到期" || a.Summary != "shop.example.com 的证书还剩 5 天，没有续期的迹象" || a.Details[alert.DetailCertDaysLeft] != "5" {
		t.Errorf("证书：%v %q %q %v", ok, a.Title, a.Summary, a.Details)
	}
	if code, _ := alert.TitlePhraseOf(a); code != alert.TitleCertExpiring {
		t.Errorf("证书的送达标题：%s", code)
	}
}

// 恢复的结束时刻是风险降下去的那一刻（与事件时长同一个值），不是保持期满进入恢复观察的这一刻
func TestIncidentAlert_RecoveryEndsWhenRiskCleared(t *testing.T) {
	cleared := sourceNow.Add(-10 * time.Minute)
	rec := transition(aiops.TransitionRecoveryStarted, func(t *aiops.IncidentTransition) { t.ReachedIncident, t.ClearedAt = true, cleared })
	got, _ := IncidentAlert(rec, database.DefaultNotifyPolicy())
	if got.EndsAt == nil || !got.EndsAt.Equal(cleared) {
		t.Errorf("结束时间应为风险降下去的 %v，实际 %v", cleared, got.EndsAt)
	}
}

// 容器内存撑满被终止：24 小时里的第一次，没升级也发一条；同一起里已经告诉过的不再发，恢复时结束、不另发
func TestIncidentAlert_MemoryKill(t *testing.T) {
	kill := aiops.MemoryKill{Pod: "checkout-0", Container: "checkout", Limit: "512Mi", At: time.Date(2026, 1, 5, 10, 2, 0, 0, time.UTC), Back: true, Pods: 1}
	first, told, later := kill, kill, kill
	first.First, told.Told = true, true
	for _, c := range []struct {
		name    string
		kind    aiops.TransitionKind
		to      aiops.EntityState
		kill    aiops.MemoryKill
		reached bool
		status  alert.Status // 空 = 不产生
		quiet   bool
	}{
		{"建事件，第一次", aiops.TransitionCreated, aiops.StateWarning, first, false, alert.StatusFiring, false},
		{"建事件，24 小时里又来", aiops.TransitionCreated, aiops.StateWarning, later, false, "", false},
		{"升级，这一起已经告诉过", aiops.TransitionEscalated, aiops.StateIncident, told, true, "", false},
		{"升级，又被终止了", aiops.TransitionEscalated, aiops.StateIncident, later, true, alert.StatusFiring, false},
		{"恢复，只告诉过那一条", aiops.TransitionRecoveryStarted, aiops.StateRecovery, told, true, alert.StatusResolved, true},
	} {
		got, ok := IncidentAlert(aiops.IncidentTransition{Kind: c.kind, IncidentID: "inc-1", ClusterID: "east", SubjectKey: "shop/deployment/checkout", Severity: "medium", ToState: c.to, ReachedIncident: c.reached,
			MemoryKill: &c.kill, Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: aiops.ReasonOOMKilled}, At: kill.At.Add(2 * time.Minute)}, &database.NotifyPolicy{IncidentAlertsEnabled: true, WarningFlapThreshold: 3})
		if ok != (c.status != "") || ok && (got.Status != c.status || got.Quiet != c.quiet) {
			t.Errorf("%s：产生 %v，%s，不发 %v", c.name, ok, got.Status, got.Quiet)
		}
		if c.status == alert.StatusFiring && !strings.Contains(got.Summary, "容器 checkout 内存到了上限 512Mi，01-05 10:02 UTC 被系统终止；已经自己起来了") {
			t.Errorf("%s：写成了 %s", c.name, got.Summary)
		}
	}
	noLimit := kill
	noLimit.Limit, noLimit.Back, noLimit.Pods = "", false, 3
	if got := noLimit.WordsIn(wording.Of(wording.Chinese), ""); !strings.Contains(got, "节点的内存不够，容器 checkout（没设上限）") || !strings.Contains(got, "一共 3 个 Pod；还没都起来") {
		t.Errorf("没设上限的写成了 %s", got)
	}
}
