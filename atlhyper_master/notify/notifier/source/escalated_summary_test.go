package source

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 一句话先说出了什么事（带数），再说还接不接得了请求、是谁引起的；不写平台自己的话
func TestWhatHappened(t *testing.T) {
	at := time.Date(2026, 12, 20, 2, 30, 0, 0, time.UTC)
	num := func(v float64) *float64 { return &v }
	left := func(desired, available int) *aiops.WorkloadReplicas {
		return &aiops.WorkloadReplicas{Desired: desired, Available: available}
	}
	crash := &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "CrashLoopBackOff"}
	outside := func(n int) *aiops.DetectorTrigger {
		return &aiops.DetectorTrigger{Key: string(model.DetectorProbeUnreachable), Target: "shop.example.com", Value: n}
	}
	window := func(reason string) *aiops.ExpectedOverdueDetail {
		return &aiops.ExpectedOverdueDetail{Kind: aiops.ExpectedKindWindow, Label: "升级", Reason: reason}
	}
	type transition = aiops.IncidentTransition
	for _, c := range []struct {
		change   transition
		want     string
		severity string
	}{
		{transition{Problem: crash, Serving: left(2, 0)}, "容器反复被终止，2 个副本全断了，现在接不了请求", ""},
		{transition{Problem: crash, Serving: left(1, 0)}, "容器反复被终止，唯一的副本断了，现在接不了请求", ""},
		{transition{Problem: crash, Serving: left(3, 2)}, "容器反复被终止，3 个副本断了 1 个，剩下的还在接请求", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "NotReady"}, Serving: left(2, 2)}, "容器没就绪，2 个副本现在都在，还接得了请求", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalK8sEvent, Reason: "Failed"}}, "容器起不来", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalWorkloadUnavailable, Reason: "50"}, Serving: left(2, 1)}, "2 个副本断了 1 个，剩下的还在接请求", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMErrors, Level: &aiops.SignalLevel{Unit: aiops.UsualPercent, Now: 7.4, Usual: num(1.6)}}}, "7.4% 的请求失败，平时 1.6%", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalLogErrors, Level: &aiops.SignalLevel{Unit: aiops.UsualPer5Min, Now: 1200, Usual: num(90)}, LogServices: []string{"checkout", "cart"}}},
			"5 分钟的错误日志 1200 条，是平时的 13 倍（平时 90 条），主要来自 checkout、cart", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency, Reason: aiops.ReasonAboveUsual, Usual: &aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: num(480), SameTime: num(240), Days: 7, Earlier: num(230), Since: at.Add(-25 * time.Minute),
			Operation: &aiops.WorseOperation{Name: "GET /cart", SharePercent: 30, Now: 1400, Usual: num(180)}}}},
			"P95 480 毫秒，平时最多 240 毫秒，已经 25 分钟，主要是接口 GET /cart：现在 1.4 秒，平时 180 毫秒", ""},
		{transition{}, "它自己没有异常，是它依赖的对象出了问题", ""},
		{transition{Detector: outside(3), Behind: &aiops.EntryBehind{Subject: "shop/deployment/web", Desired: 2}}, "shop.example.com 从外面打不开，连着 3 次了，背后的 Deployment shop/web 一个就绪的都没有", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalMemoryFilling, Memory: &aiops.MemoryFilling{Container: "app", NowBytes: 452 << 20, LimitBytes: 512 << 20, FullFrom: at.Add(5 * time.Hour), FullTo: at.Add(6 * time.Hour)}}},
			"内存大约 5 小时后到上限（现在 452Mi，上限 512Mi），先重启能顶一阵", ""},
		{transition{MemoryKill: &aiops.MemoryKill{Container: "app", Limit: "512Mi", At: at, Pods: 1, Restarts: 3}, Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: aiops.ReasonOOMKilled}},
			"内存到了上限 512Mi，反复被系统终止，已经重启 3 次，还没都起来", ""},
		{transition{Kind: aiops.TransitionExpectedOverdue, Problem: crash, Serving: left(1, 0), Overdue: window(aiops.OverdueWindowEnded)}, "容器反复被终止，唯一的副本断了，现在接不了请求（维护时段「升级」结束了还没好）", "high"},
		{transition{Kind: aiops.TransitionExpectedOverdue, Detector: outside(0), Overdue: &aiops.ExpectedOverdueDetail{Kind: aiops.ExpectedKindRollout, Label: "web", Reason: aiops.OverdueCannotTell}},
			"读不到数据，不知道好没好；发布 web 已经到点了", "medium"},
		{transition{Kind: aiops.TransitionSeverityRaised, PreviousSeverity: "medium", Problem: crash, Serving: left(2, 0)}, "容器反复被终止，2 个副本全断了，现在接不了请求（变重了：中 → 高）", ""},
		{transition{Kind: aiops.TransitionRecurred, ReachedIncident: true, Recurrence: 1, Problem: crash, Serving: left(2, 1)}, "又出现了：容器反复被终止，2 个副本断了 1 个，剩下的还在接请求", ""},
		{transition{Kind: aiops.TransitionRecurred, Occurrences24h: 3, Problem: crash, Serving: left(2, 2)}, "近 24 小时第 3 次了，前几次都自己好了：容器反复被终止，刚又起来，现在接得了请求，多半还会断", ""},
		{transition{Problem: crash, Serving: left(1, 1)}, "容器反复被终止，刚又起来，现在接得了请求，多半还会断", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "NotReady"}, Serving: left(1, 1)}, "容器没就绪，唯一的副本现在在跑，接得了请求", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: aiops.ReasonPodTerminating}, Serving: left(2, 0)}, "旧的 Pod 正在删，新的还没起来，2 个副本全断了，现在接不了请求", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: aiops.ReasonPodTerminating}, Serving: left(2, 2)}, "Pod 正在被删除，2 个副本现在都在，还接得了请求", ""},
		{transition{Problem: &aiops.IncidentProblem{Signal: aiops.SignalLogErrors, Level: &aiops.SignalLevel{Unit: aiops.UsualPer5Min, Now: 726, Usual: num(9.8)}, LogServices: []string{"alder"}}},
			"5 分钟的错误日志 726 条，是平时的 73 倍（平时 10 条），主要来自 alder", ""},
	} {
		if c.change.Kind == "" {
			c.change.Kind = aiops.TransitionEscalated
		}
		c.change.ToState, c.change.At, c.change.Severity = aiops.StateIncident, at, "high"
		a, _ := IncidentAlert(c.change, &database.NotifyPolicy{IncidentAlertsEnabled: true, WarningFlapThreshold: 3})
		if a.Summary != c.want {
			t.Errorf("写成：%s\n应是：%s", a.Summary, c.want)
		}
		if c.severity != "" && string(a.Severity) != c.severity {
			t.Errorf("%s：严重度 %s，应是 %s", c.want, a.Severity, c.severity)
		}
	}
}
