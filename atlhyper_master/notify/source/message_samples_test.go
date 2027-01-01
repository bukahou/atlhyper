package source

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/notify/alert"
	"AtlHyper/atlhyper_master/notify/channel/email"
	"AtlHyper/atlhyper_master/notify/channel/slack"
	"AtlHyper/atlhyper_master/notify/template"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model/agent"
)

var updateSamples = flag.Bool("update-samples", false, "重写通知的样子（testdata/message_samples.txt）")

const samplesFile = "testdata/message_samples.txt"

// sample 一条样子：告警，或说明
type sample struct {
	name   string
	item   template.Item
	notice *alert.Notice
	more   []template.Item // 合在同一条消息里的另外几件
}

// messageSamples 常见的几种通知
func messageSamples(at time.Time) []sample {
	policy := &database.NotifyPolicy{IncidentAlertsEnabled: true, NotifyResolved: true, WarningFlapThreshold: 3}
	fired := func(change func(t *aiops.IncidentTransition)) alert.Alert {
		tr := aiops.IncidentTransition{Kind: aiops.TransitionEscalated, IncidentID: "inc-1", ClusterID: "prod", SubjectKey: "shop/deployment/checkout",
			ToState: aiops.StateIncident, Severity: "high", PeakRisk: 0.87, Serving: &aiops.WorkloadReplicas{Desired: 2, Available: 1}, EpisodeStartedAt: at.Add(-25 * time.Minute), At: at,
			RootCause: "shop/pod/checkout-7d4b9", Members: []string{"shop/pod/checkout-7d4b9", "shop/service/checkout"},
			Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "CrashLoopBackOff"}}
		change(&tr)
		a, _ := IncidentAlert(tr, policy)
		if a.StartsAt.IsZero() { // 结束的那几种由管道保留开始时刻
			a.StartsAt = tr.EpisodeStartedAt
		}
		return a
	}
	open := fired(func(*aiops.IncidentTransition) {})
	value := func(v float64) *float64 { return &v }
	detector := func(t *aiops.IncidentTransition) {
		t.SubjectKey, t.Problem, t.RootCause, t.Members = "shop/ingress/web", nil, "", nil
		t.Detector = &aiops.DetectorTrigger{Key: string(model.DetectorProbeUnreachable), Target: "shop.example.com", Value: 3}
	}
	unreachable := fired(detector)
	unreachable.Details[alert.DetailProbeError] = "502"
	resolved := fired(func(t *aiops.IncidentTransition) { t.Kind, t.ReachedIncident = aiops.TransitionRecoveryStarted, true })
	resolved.Details[alert.DetailImpactRecovered] = "shop/service/cart,shop/ingress/web"
	group := alert.Alert{Source: alert.SourceIncident, ClusterID: "prod", Severity: alert.SeverityCritical, Status: alert.StatusFiring, Kind: alert.KindFiring, StartsAt: at.Add(-4 * time.Minute),
		Details: map[string]string{alert.DetailIncidentID: "inc-1", alert.DetailCoGroupCheck: alert.CoGroupCheckNode, alert.DetailCoGroupNode: "node-1", alert.DetailCoGroupSize: "7",
			alert.DetailCoGroupTargetKeys: "_cluster/node/node-1,shop/deployment/checkout,shop/service/cart"}}
	group.Say(alert.SummaryFacts{Code: alert.SummaryGroup, Count: 7, Group: &alert.GroupFacts{Check: alert.CoGroupCheckNode, Node: "node-1",
		Targets: []string{"_cluster/node/node-1", "shop/deployment/checkout", "shop/service/cart"}}})
	// 一个原因弄坏一片的几种
	oneCause := func(kind alert.Kind, code alert.SummaryCode, count string, details map[string]string, facts alert.GroupFacts) template.Item {
		a := alert.Alert{Source: alert.SourceIncident, ClusterID: "prod", Severity: alert.SeverityHigh, Status: alert.StatusFiring, Kind: kind, StartsAt: at.Add(-22 * time.Minute),
			Details: map[string]string{alert.DetailIncidentID: "inc-1", alert.DetailCoGroupCheck: facts.Check, alert.DetailCoGroupSize: count}}
		for k, v := range details {
			a.Details[k] = v
		}
		if code == alert.SummaryGroupRecovered {
			ended := at
			a.Status, a.EndsAt = alert.StatusResolved, &ended
		}
		a.Say(alert.SummaryFacts{Code: code, At: at, Since: a.StartsAt, LastedSeconds: 22 * 60, Group: &facts})
		return template.Item{Alert: a, Kind: kind}
	}
	party := func(subject string, trouble aiops.Trouble) alert.GroupParty {
		return alert.GroupParty{Subject: subject, Trouble: trouble}
	}
	three := []alert.GroupParty{party("crm/deployment/contacts", aiops.TroubleDown), party("media/deployment/gallery", aiops.TroubleDown), party("pay/deployment/billing", aiops.TroubleDown)}
	unlike := append(slices.Clone(three), party("shop/deployment/catalog", aiops.TroubleMemoryKilled))
	added := append(slices.Clone(three), alert.GroupParty{Subject: "shop/deployment/cart", Trouble: aiops.TroubleDown, Added: true})
	left := []alert.GroupParty{party("crm/deployment/contacts", aiops.TroubleMemoryKilled), {Subject: "media/deployment/gallery", Trouble: aiops.TroubleDown, Good: true}, {Subject: "pay/deployment/billing", Trouble: aiops.TroubleDown, Good: true}}
	orders := &aiops.SharedObject{Kind: aiops.SharedDatabase, Name: "mysql:orders", Source: true}
	ordersFail := map[string]string{alert.DetailCoGroupShared: orders.Kind, alert.DetailCoGroupSharedName: orders.Name, alert.DetailCoGroupHow: alert.CoGroupHowFailing}
	callers := []alert.GroupParty{party("pay/service/billing@prod", aiops.TroubleFailing), party("shop/service/cart@prod", aiops.TroubleFailing), party("shop/service/orders@prod", aiops.TroubleFailing)}
	tunnel := &aiops.SharedObject{Kind: "deployment", Namespace: "edge", Name: "tunnel", Source: true}
	sites := []string{"cart.example.com", "docs.example.com", "pay.example.com", "shop.example.com", "www.example.com"}
	plan := ActivityNotice(aiops.IncidentActivity{Kind: aiops.ActivityPlanFailed, IncidentID: "inc-1", At: at, Plan: &aiops.PlanActivity{Title: "checkout", Target: "shop/deployment/checkout",
		Code: model.PlanCodeChangedElsewhere, Change: model.ChangeScale, TakenOver: &aiops.PlanTakenOver{Kind: model.PlanTakenByWriter, By: "kubectl"}}})
	handed := ActivityNotice(aiops.IncidentActivity{Kind: aiops.ActivityHandedOff, IncidentID: "inc-1", At: at, Actor: "alice", To: "bob", Note: "checkout"})
	for _, n := range []*alert.Notice{&plan, &handed} {
		n.ClusterID, n.Subject = "prod", "shop/deployment/checkout"
	}
	began := func(from time.Time, a alert.Alert) alert.Alert { a.StartsAt = from; return a }
	item := func(a alert.Alert) template.Item { return template.Item{Alert: a, Kind: a.Kind} }
	resolved.SayLasted()
	unreachable.Details[alert.DetailLinkedRoot] = "shop/deployment/web"
	unreachable.SummaryFacts.Behind = &aiops.EntryBehind{Subject: "shop/deployment/web", Desired: 2}
	again := fired(func(t *aiops.IncidentTransition) {
		t.Kind, t.ReachedIncident, t.Recurrence, t.Serving = aiops.TransitionRecurred, true, 1, &aiops.WorkloadReplicas{Desired: 3, Available: 2}
	})
	often, inner := again, *again.SummaryFacts
	often.Kind = alert.KindReoccurring
	often.Say(alert.SummaryFacts{Code: alert.SummaryReoccurring, Count: 14, Inner: &inner, Round: &alert.RoundFacts{Seconds: 3 * 3600, EachSeconds: 260}})
	// 维护时段到点了读不到数据，过了一阵数据回来还坏着
	stillDown := func(at time.Time, change func(t *aiops.IncidentTransition)) alert.Alert {
		unsure := fired(func(t *aiops.IncidentTransition) {
			change(t)
			t.Kind, t.EpisodeStartedAt, t.BlindFrom = aiops.TransitionExpectedOverdue, at.Add(-50*time.Minute), at.Add(-35*time.Minute)
			t.Overdue = &aiops.ExpectedOverdueDetail{Kind: aiops.ExpectedKindWindow, Label: "upgrade", Reason: aiops.OverdueCannotTell}
		})
		back := fired(func(t *aiops.IncidentTransition) {
			change(t)
			t.Kind, t.EpisodeStartedAt = aiops.TransitionStillDown, at.Add(-50*time.Minute)
		})
		back.SayStillDown(unsure, at)
		return back
	}
	failing := func(op *aiops.WorseOperation) alert.Alert {
		return fired(func(t *aiops.IncidentTransition) {
			t.SubjectKey, t.RootCause = "shop/service/checkout", "shop/service/checkout"
			t.Problem = &aiops.IncidentProblem{Signal: aiops.SignalAPMErrors, Reason: aiops.ReasonAboveUsual,
				Usual: &aiops.WorseThanUsual{Unit: aiops.UsualPercent, Now: value(12), SameTime: value(0.3), Days: 7, Earlier: value(0.2), Since: at.Add(-25 * time.Minute), Operation: op}}
		})
	}
	resolvedAlone := fired(func(t *aiops.IncidentTransition) { t.Kind, t.ReachedIncident = aiops.TransitionRecoveryStarted, true })
	resolvedAlone.EndsAt = &at
	resolvedAlone.SummaryFacts.Left = []string{"ops/ingress/birch", "ops/service/birch@prod"}
	resolvedAlone.SayLasted()
	openAgain := fired(func(t *aiops.IncidentTransition) {
		detector(t)
		t.Kind, t.ReachedIncident = aiops.TransitionRecoveryStarted, true
	})
	openAgain.EndsAt = &at
	openAgain.SummaryFacts.Left = []string{"ops/service/birch@prod"}
	openAgain.SayLasted()
	backAgain := func(missed []aiops.MissedTrouble) alert.Alert {
		a := telemetryBackAlert("prod", at, missed)
		a.StartsAt = at.Add(-40 * time.Minute)
		return a
	}
	cert := func(left time.Duration) alert.Alert {
		return fired(func(t *aiops.IncidentTransition) {
			detector(t)
			t.Severity, t.Detector = "medium", &aiops.DetectorTrigger{Key: string(model.DetectorCertExpiring), Target: "shop.example.com", Value: int(left.Hours() / 24), NotAfter: at.Add(left)}
		})
	}
	pod := func(reason string, want, up int) alert.Alert {
		return fired(func(t *aiops.IncidentTransition) {
			t.Problem, t.Serving = &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: reason}, &aiops.WorkloadReplicas{Desired: want, Available: up}
		})
	}
	onlyOne := func(source, how string) alert.Alert {
		a := fired(func(t *aiops.IncidentTransition) {
			t.SubjectKey, t.RootCause, t.Severity, t.Serving = "shop/service/cart@prod", "shop/service/cart@prod", "medium", nil
			t.Problem = &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency, Reason: aiops.ReasonAboveUsual, Usual: &aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: value(519), SameTime: value(58), Days: 7, Since: at.Add(-12 * time.Minute)}}
			if how == alert.OnlyCallerFails {
				t.Problem.Usual.Unit, t.Problem.Usual.Now, t.Problem.Usual.SameTime = aiops.UsualPercent, value(12), value(0.3)
			}
		})
		a.Details[alert.DetailLinkedRoot], a.Details[alert.DetailLinkedOnlyCaller] = source, how
		return a
	}
	around := fired(func(t *aiops.IncidentTransition) {
		t.Problem, t.RootCause, t.Members = nil, "", nil
		t.Condition = &aiops.ConditionTrigger{Name: "memory high", Op: aiops.ConditionOpAbove, Unit: model.UnitPercent, Value: 60.3, Threshold: 60, Low: 58, High: 62, Watched: 3 * time.Hour}
	})
	aroundInner := *around.SummaryFacts
	around.Kind = alert.KindReoccurring
	around.Say(alert.SummaryFacts{Code: alert.SummaryReoccurring, Count: 15, Inner: &aroundInner, Round: &alert.RoundFacts{Seconds: 175 * 60, EachSeconds: 300}})
	return []sample{
		{name: "触发", item: template.Item{Alert: open, Kind: alert.KindFiring, Impacted: []string{"shop/service/cart"}, Affected: []string{"shop/ingress/web", "shop/service/pay"}}},
		{name: "升级", item: item(fired(func(t *aiops.IncidentTransition) {
			t.Kind, t.Severity, t.PreviousSeverity, t.PeakRisk = aiops.TransitionSeverityRaised, "critical", "high", 0.96
			t.Serving = &aiops.WorkloadReplicas{Desired: 2}
		}))},
		{name: "恢复", item: item(resolved)},
		{name: "重复提醒", item: template.Item{Alert: open, Kind: alert.KindRepeat}},
		{name: "归组", item: item(group)},
		{name: "几个应用同一分钟一起坏了", item: oneCause(alert.KindFiring, alert.SummaryGroup, "3", nil, alert.GroupFacts{Check: alert.CoGroupCheckTogether, Alike: true, Parties: three, Hosts: sites})},
		{name: "几个应用同一分钟一起坏了，毛病不一样", item: oneCause(alert.KindFiring, alert.SummaryGroup, "4", nil, alert.GroupFacts{Check: alert.CoGroupCheckTogether, Parties: unlike})},
		{name: "一起坏的又多了一个", item: oneCause(alert.KindEscalated, alert.SummaryGroup, "4", nil, alert.GroupFacts{Check: alert.CoGroupCheckTogether, Alike: true, Parties: added})},
		{name: "一起坏的好了两个，还剩一个", item: oneCause(alert.KindRepeat, alert.SummaryGroup, "3", nil, alert.GroupFacts{Check: alert.CoGroupCheckTogether, Recovered: 2, Parties: left})},
		{name: "一起坏的都好了", item: oneCause(alert.KindResolved, alert.SummaryGroupRecovered, "3", nil, alert.GroupFacts{Check: alert.CoGroupCheckTogether, Alike: true, Parties: three, HostsBack: sites})},
		{name: "几个服务用的同一个数据库出错", item: oneCause(alert.KindFiring, alert.SummaryGroup, "3", ordersFail, alert.GroupFacts{Check: alert.CoGroupCheckDependency, Alike: true, Shared: orders, Parties: callers, Call: &alert.GroupCall{Failing: true, Now: 55, Usual: 0}})},
		{name: "几个服务用的同一个数据库好了", item: oneCause(alert.KindResolved, alert.SummaryGroupRecovered, "3", ordersFail, alert.GroupFacts{Check: alert.CoGroupCheckDependency, Alike: true, Shared: orders, Parties: callers})},
		{name: "进来的路断了", item: oneCause(alert.KindFiring, alert.SummaryGroup, "5", map[string]string{alert.DetailCoGroupShared: tunnel.Kind, alert.DetailCoGroupSharedName: tunnel.Title()}, alert.GroupFacts{Check: alert.CoGroupCheckEntry, Alike: true, Shared: tunnel,
			Parties: []alert.GroupParty{party("edge/deployment/tunnel", aiops.TroubleDown)}, Hosts: sites})},
		{name: "从外面打不开", item: item(unreachable)},
		{name: "监控数据断了", item: item(telemetryGapAlert("prod", telemetrygap.State{LastDataAt: at.Add(-12 * time.Minute)}, at))},
		{name: "存监控数据的库查不了", item: item(telemetryGapAlert("prod", telemetrygap.State{LastDataAt: at.Add(-40 * time.Minute), QueryFailed: true}, at))},
		{name: "监控数据断了，再提醒", item: template.Item{Alert: telemetryGapAlert("prod", telemetrygap.State{LastDataAt: at.Add(-4 * time.Hour)}, at.Add(-228*time.Minute)), Kind: alert.KindRepeat}},
		{name: "监控数据又有了，断着的时候一个服务坏过又好了", item: item(backAgain([]aiops.MissedTrouble{{Subject: "shop/service/catalog@prod", Kind: aiops.TroubleFailing, Minutes: 26}}))},
		{name: "监控数据又有了，断着的时候好几个坏过又好了", item: item(backAgain([]aiops.MissedTrouble{{Subject: "shop/service/catalog@prod", Kind: aiops.TroubleFailing, Minutes: 26}, {Subject: "shop/service/cart@prod", Kind: aiops.TroubleFailing, Minutes: 26},
			{Subject: "web/service/search@prod", Kind: aiops.TroubleSlow, Minutes: 12}, {Subject: "web/service/docs@prod", Kind: aiops.TroubleSlow, Minutes: 8}}))},
		{name: "一台节点的时钟慢", item: item(began(at.Add(-15*time.Minute), nodeNote("prod", "node-3", alert.NodeClockFingerprint("prod", "node-3"), alert.SignalNodeClockOff, alert.SummaryFacts{Code: alert.SummaryNodeClockBehind, Count: 245})))},
		{name: "一台节点的监控断了", item: item(began(at.Add(-15*time.Minute), nodeNote("prod", "node-2", alert.NodeAgentFingerprint("prod", "node-2"), alert.SignalNodeAgentGone, alert.SummaryFacts{Code: alert.SummaryNodeAgentGone, LastedSeconds: 900})))},
		{name: "各台节点的监控都断了", item: item(began(at.Add(-15*time.Minute), noteAlert("prod", alert.NodeAgentFingerprint("prod", ""), alert.SignalNodeAgentsGone, alert.SummaryFacts{Code: alert.SummaryNodeAgentsGone, LastedSeconds: 900})))},
		{name: "Agent 失联", item: item(heartbeatOfflineAlert(agentmodel.AgentInfo{ClusterID: "prod", LastHeartbeat: at.Add(-2 * time.Minute)}, at))},
		{name: "发布卡住", item: item(fired(func(t *aiops.IncidentTransition) {
			t.Problem = &aiops.IncidentProblem{Signal: aiops.SignalRolloutStuck, Reason: aiops.RolloutImagePull,
				Rollout: &aiops.StuckRollout{Since: at.Add(-12 * time.Minute), Reason: aiops.RolloutImagePull, Container: "app", OldServing: true, Available: 2, Desired: 2}}
		}))},
		{name: "内存撑满", item: item(fired(func(t *aiops.IncidentTransition) {
			t.Kind, t.ToState, t.Severity, t.PeakRisk = aiops.TransitionCreated, aiops.StateWarning, "medium", 0.4
			t.Problem = &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: aiops.ReasonOOMKilled}
			t.MemoryKill = &aiops.MemoryKill{Container: "app", Limit: "512Mi", At: at.Add(-3 * time.Minute), Back: true, Pods: 1, First: true}
		}))},
		{name: "内存反复撑满，这一刻都在跑", item: item(fired(func(t *aiops.IncidentTransition) {
			t.Problem, t.Serving = &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: aiops.ReasonOOMKilled}, &aiops.WorkloadReplicas{Desired: 1, Available: 1}
			t.MemoryKill = &aiops.MemoryKill{Container: "app", Limit: "512Mi", At: at.Add(-time.Minute), Back: true, Pods: 1, Restarts: 2}
		}))},
		{name: "内存反复撑满，接不了请求", item: item(fired(func(t *aiops.IncidentTransition) {
			t.Severity, t.Serving = "critical", &aiops.WorkloadReplicas{Desired: 1}
			t.MemoryKill = &aiops.MemoryKill{Container: "app", Limit: "512Mi", At: at.Add(-time.Minute), Pods: 1, Restarts: 6, Looping: true}
		}))},
		{name: "持续变差", item: item(fired(func(t *aiops.IncidentTransition) {
			t.Problem = &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency, Reason: aiops.ReasonAboveUsual,
				Usual: &aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: value(480), SameTime: value(240), Days: 7, Earlier: value(230), Since: at.Add(-25 * time.Minute)}}
		}))},
		{name: "错误率升高，指得出接口", item: item(failing(&aiops.WorseOperation{Name: "POST /orders", SharePercent: 30, Now: 40, Usual: value(0.2)}))},
		{name: "又出现了", item: item(again)},
		{name: "反复出现", item: item(often)},
		{name: "反复出现，线定在了平时的水平上", item: item(around)},
		{name: "这一个好了，还有没好的", item: item(resolvedAlone)},
		{name: "网站打得开了，还有没好的", item: item(openAgain)},
		{name: "容器反复被终止，这一刻又起来了", item: item(pod("CrashLoopBackOff", 1, 1))},
		{name: "旧的 Pod 在删，新的没起来", item: item(pod("Terminating", 2, 0))},
		{name: "唯一的副本照常", item: item(pod("Error", 1, 1))},
		{name: "证书快到期", item: item(cert(6*24*time.Hour + time.Hour))},
		{name: "证书不到一天就过期", item: item(cert(9 * time.Hour))},
		{name: "只看得到一个在用的数据库慢了", item: item(onlyOne("_cluster/database/mysql:orders", alert.OnlyCallerSlow))},
		{name: "只看得到一个在调的外部地址慢了", item: item(onlyOne("_cluster/external/api.example.com", alert.OnlyCallerSlow))},
		{name: "只看得到一个在用的数据库出错", item: item(onlyOne("_cluster/database/mysql:orders", alert.OnlyCallerFails))},
		{name: "全集群错误日志", item: item(fired(func(t *aiops.IncidentTransition) {
			t.SubjectKey, t.RootCause, t.Severity, t.Serving = "_cluster/logs/global", "_cluster/logs/global", "medium", nil
			t.Problem = &aiops.IncidentProblem{Signal: aiops.SignalLogErrors, Level: &aiops.SignalLevel{Unit: aiops.UsualPer5Min, Now: 1200, Usual: value(90)}, LogServices: []string{"checkout", "cart"}}
		}))},
		{name: "内存快到上限", item: item(fired(func(t *aiops.IncidentTransition) {
			t.Severity = "medium"
			t.Problem = &aiops.IncidentProblem{Signal: aiops.SignalMemoryFilling, Memory: &aiops.MemoryFilling{Pod: "checkout-7d4b9", Container: "app", Pods: 1, NowBytes: 452 << 20, LimitBytes: 512 << 20,
				PerHourBytes: 12 << 20, Since: at.Add(-9 * time.Hour), FullFrom: at.Add(5 * time.Hour), FullTo: at.Add(6 * time.Hour)}}
		}))},
		{name: "发布完读不到数据", item: item(fired(func(t *aiops.IncidentTransition) {
			detector(t)
			t.Kind, t.Severity, t.Detector.Value = aiops.TransitionExpectedOverdue, "critical", 0
			t.Overdue = &aiops.ExpectedOverdueDetail{Kind: aiops.ExpectedKindRollout, Label: "web", Reason: aiops.OverdueCannotTell}
		}))},
		{name: "数据回来了还坏着，入口", item: item(stillDown(at, detector))},
		{name: "数据回来了还坏着，工作负载", item: item(stillDown(at, func(t *aiops.IncidentTransition) {
			t.Severity, t.Serving = "critical", &aiops.WorkloadReplicas{Desired: 2}
		}))},
		{name: "几件合成一条", item: item(failing(nil)), more: []template.Item{item(resolved), item(unreachable)}},
		{name: "几件都好了", item: item(resolved), more: []template.Item{item(resolved)}},
		{name: "备份失败", item: item(fired(func(t *aiops.IncidentTransition) {
			t.Serving, t.SubjectKey, t.RootCause, t.Members = nil, "shop/job/db-backup", "shop/job/db-backup", []string{"shop/job/db-backup"}
			t.Problem = &aiops.IncidentProblem{Signal: aiops.SignalJobFailed, Reason: "BackoffLimitExceeded"}
		}))},
		{name: "告警条件", item: item(fired(func(t *aiops.IncidentTransition) {
			t.Problem, t.RootCause, t.Members = nil, "", nil
			t.Condition = &aiops.ConditionTrigger{Name: "checkout errors", Op: aiops.ConditionOpAbove, Unit: model.UnitPercent, Value: 7.4, Threshold: 5, ForSeconds: 300}
		}))},
		{name: "计划内的中断转成正常故障", item: item(fired(func(t *aiops.IncidentTransition) {
			t.Kind = aiops.TransitionExpectedOverdue
			t.Overdue = &aiops.ExpectedOverdueDetail{Kind: aiops.ExpectedKindRollout, Label: "checkout", Reason: aiops.OverdueStillDown}
		}))},
		{name: "转交", notice: &handed},
		{name: "方案失败", notice: &plan},
		{name: "有一个方案等你批准", notice: waitingNotice(at, &open, 1)},
		{name: "有几个方案等你批准", notice: waitingNotice(at, &open, 6)},
		{name: "有一个方案要你去 git 里改", notice: elsewhereNotice(waitingNotice(at, &open, 1), model.PlanEditGit)},
		{name: "有两个方案要你去 git 里改", notice: elsewhereNotice(waitingNotice(at, &open, 2), model.PlanEditGit, model.PlanEditGit)},
		{name: "有一个方案要你去改 HPA", notice: elsewhereNotice(waitingNotice(at, &open, 2), "", model.PlanEditHPA)},
		{name: "几个方案有的等批准、有的要去 git 里改", notice: elsewhereNotice(waitingNotice(at, &open, 2), model.PlanEditGit, "")},
	}
}

// waitingNotice 调查 about 那一起时给出的前 n 份方案在等批准：六种改动各一份
func waitingNotice(at time.Time, about *alert.Alert, n int) *alert.Notice {
	deployment := model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "checkout"}
	replicas := int32(4)
	changes := []model.PlanChange{
		{Kind: model.ChangeRollbackImage, Target: deployment, Container: "app", Image: "registry.example.com/shop/checkout:1.4.1"},
		{Kind: model.ChangeScale, Target: deployment, Replicas: &replicas},
		{Kind: model.ChangeUpdateImage, Target: deployment, Container: "app", Image: "mirror.example.com/shop/checkout:1.4.3"},
		{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "cart"}},
		{Kind: model.ChangeSetResources, Target: deployment, Container: "app", Requests: map[string]string{"cpu": "200m"}, Limits: map[string]string{"memory": "1Gi"}},
		{Kind: model.ChangeCaptureProfile, Target: deployment, Service: "checkout"},
	}
	activity := aiops.IncidentActivity{Kind: aiops.ActivityPlanWaiting, IncidentID: "inc-1", At: at}
	for i, change := range changes[:n] {
		raw, _ := json.Marshal(change)
		w := aiops.WaitingPlan{ID: fmt.Sprintf("plan-%d", i), IncidentID: "inc-1", ForIncident: "inc-1", Title: "checkout", Target: change.EntityKey(), Kind: change.Kind, Change: string(raw),
			Superseded: change.Kind != model.ChangeCaptureProfile}
		if change.Kind == model.ChangeCaptureProfile {
			w.Title = ""
		}
		if change.Kind == model.ChangeUpdateImage {
			w.Repository = &aiops.PlanRepository{From: "registry.example.com/shop/checkout", To: "mirror.example.com/shop/checkout"}
		}
		activity.Waiting = append(activity.Waiting, w)
	}
	notice := ActivityNotice(activity)
	notice.ClusterID, notice.Subject, notice.About = "prod", "shop/deployment/checkout", map[string]*alert.Alert{"inc-1": about}
	return &notice
}

// elsewhereNotice 逐份标上要去哪里改（空串 = 等批准）；只有一份要去改 HPA 时去掉前面那份
func elsewhereNotice(n *alert.Notice, where ...string) *alert.Notice {
	for i, place := range where {
		w := &n.Waiting[i]
		w.ManualEdit = place
		switch place {
		case model.PlanEditGit:
			w.Git = &aiops.PlanGitPlace{Repo: "https://git.example.com/infra.git", Path: "apps/shop", Edits: []aiops.PlanGitEdit{{Field: "spec.replicas", Value: "4"}}}
			if i == 0 {
				w.Git.Edits = []aiops.PlanGitEdit{{Field: "spec.template.spec.containers[name=app].image", Value: "registry.example.com/shop/checkout:1.4.1"}}
			}
		case model.PlanEditHPA:
			w.HPA = &aiops.PlanHPARange{Name: "checkout", Min: 2, Max: 3, Current: 3}
			n.Waiting = n.Waiting[i:]
		}
	}
	return n
}

// 常见的几种通知，中日英各写一遍：与存着的样子逐字相同（改了文案用 -update-samples 重写，看过差别再提交）；
// 英文里不露中文，日文里没有只有中文才用的字，哪种语言都没有没填的占位
func TestMessageSamples(t *testing.T) {
	at := time.Date(2026, 12, 24, 3, 30, 0, 0, time.UTC)
	var out strings.Builder
	for _, lang := range wording.Languages() {
		r, err := template.NewAlertRenderer("https://atlhyper.example.com", nil, func() wording.Language { return lang })
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range messageSamples(at) {
			render := func(receiver string) (subject, body string) {
				m, err := r.Render(receiver, append([]template.Item{s.item}, s.more...), at)
				if s.notice != nil {
					m, err = r.RenderNotice(receiver, s.notice, at)
				}
				if err != nil {
					t.Fatal(err)
				}
				if m.Language != string(lang) {
					t.Errorf("%s · %s：消息标成了 %q", lang, s.name, m.Language)
				}
				return m.Subject, m.Body
			}
			subject, email := render(email.Type)
			_, slack := render(slack.Type)
			for _, text := range []string{subject, email, slack} {
				if strings.ContainsAny(text, "{}") {
					t.Errorf("%s · %s 有没填的占位：%s", lang, s.name, text)
				}
				if lang == wording.English && strings.ContainsFunc(text, func(r rune) bool {
					return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) || strings.ContainsRune("，。：；、「」（）", r)
				}) {
					t.Errorf("%s 的英文里有中文：%s", s.name, text)
				}
				if lang == wording.Japanese {
					for _, zh := range []string{"这", "们", "为", "还", "没", "节", "对", "应", "线"} {
						if strings.Contains(text, zh) {
							t.Errorf("%s 的日文里有中文「%s」：%s", s.name, zh, text)
						}
					}
				}
			}
			fmt.Fprintf(&out, "=== %s · %s ===\n%s\n\n", lang, s.name, email)
		}
	}
	if *updateSamples {
		if err := os.WriteFile(samplesFile, []byte(out.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(samplesFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != out.String() {
		t.Errorf("与 %s 不一样；看过差别后用 go test -run TestMessageSamples ./atlhyper_master/notify/source -update-samples 重写", samplesFile)
	}
}
