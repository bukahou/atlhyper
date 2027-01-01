package source

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

// 数据库、缓存出问题：标题写是哪一套、出了什么事，后面写多少；带着它的命名空间，按命名空间定的静默、路由管得到
func TestIncidentAlert_Middleware(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	quiet := int64(45)
	memory := aiops.MiddlewareFact{Code: "memory_full", Tone: "warn", Pod: "cache-0", Instances: 2, Value: f(1.7 * (1 << 30)), Limit: f(2 << 30), Pct: f(85.04)}
	down := aiops.MiddlewareFact{Code: "link_down", Tone: "crit", Pod: "cache-1", Instances: 1}
	about := func(over string, facts ...aiops.MiddlewareFact) *aiops.DetectorTrigger {
		m := aiops.NewMiddlewareTrouble("redis/shop/cache")
		m.Findings, m.Over = facts, over
		return &aiops.DetectorTrigger{Key: aiops.DetectorMiddlewareTrouble, Target: m.ID, Value: len(facts), Middleware: m}
	}
	for name, tc := range map[string]struct {
		kind        aiops.TransitionKind
		detector    *aiops.DetectorTrigger
		title, text string
		recovers    bool
	}{
		"内存快满": {aiops.TransitionEscalated, about("", memory), "Redis shop/cache 内存快满了", "cache-0 用了 1.7 GiB，是上限 2 GiB 的 85%；它满了不会淘汰旧的，再写就报错（共 2 个实例这样）", false},
		"两样": {aiops.TransitionSeverityRaised, about("", down, memory), "Redis shop/cache 主从断开了",
			"cache-1 收不到主的数据，另外内存快满了：cache-0 用了 1.7 GiB，是上限 2 GiB 的 85%；它满了不会淘汰旧的，再写就报错（共 2 个实例这样）（变重了：低 → 中）", false},
		"落后": {aiops.TransitionEscalated, about("", aiops.MiddlewareFact{Code: "lagging", Tone: "warn", Pod: "cache-1", Instances: 1, Value: f(1 << 20), Seconds: &quiet}),
			"Redis shop/cache 从的落后主的很多", "cache-1 有 45 秒没有收到主的数据", false},
		"好了":   {aiops.TransitionRecoveryStarted, about("", memory), "Redis shop/cache 内存快满了", "回到平时的样子了", true},
		"没有了":  {aiops.TransitionRecoveryStarted, about(aiops.ItemOverGone, memory), "Redis shop/cache 内存快满了", "集群里已经没有这一套了", false},
		"关了采集": {aiops.TransitionRecoveryStarted, about(aiops.ItemOverQuiet, memory), "Redis shop/cache 内存快满了", "自动采集关了，现在怎样看不到", false},
		"重启之后": {aiops.TransitionRecoveryStarted, &aiops.DetectorTrigger{Key: aiops.DetectorMiddlewareTrouble, Target: "tidb/shop/orders"}, "TiDB shop/orders 出问题了", "回到平时的样子了", true},
	} {
		a, ok := IncidentAlert(aiops.IncidentTransition{Kind: tc.kind, ToState: aiops.StateIncident, PreviousSeverity: "low", IncidentID: "i1", ClusterID: "c1", SubjectKey: "shop/middleware/redis/cache", Severity: "medium",
			ReachedIncident: true, Detector: tc.detector, At: time.Date(2026, 1, 8, 4, 40, 0, 0, time.UTC)}, &database.NotifyPolicy{IncidentAlertsEnabled: true, NotifyResolved: true, WarningFlapThreshold: 3})
		if !ok || a.SummaryFacts == nil {
			t.Errorf("%s：没有告警", name)
			continue
		}
		c := wording.Of(wording.Chinese)
		if title := a.TitleText(c); title != tc.title {
			t.Errorf("%s：标题 %q，要 %q", name, title, tc.title)
		}
		if text := a.SummaryFacts.Text(c); text != tc.text || a.SummaryFacts.Recovers() != tc.recovers {
			t.Errorf("%s：%q 好了 = %v，要 %q %v", name, text, a.SummaryFacts.Recovers(), tc.text, tc.recovers)
		}
		if a.Label(alert.LabelNamespace) != "shop" {
			t.Errorf("%s：命名空间 %q", name, a.Label(alert.LabelNamespace))
		}
	}
	if got := aiops.DescribeEntity("shop/middleware/redis/cache"); got != "Redis shop/cache" {
		t.Errorf("主体写成 %q", got)
	}
}
