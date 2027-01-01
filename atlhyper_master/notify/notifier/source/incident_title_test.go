package source

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 通知标题写出是什么问题：系统发现的按主证据（信号类型 + 原因码），告警条件的写条件名；都没有时照旧「风险异常」
func TestIncidentAlertTitleNamesTheProblem(t *testing.T) {
	policy := database.DefaultNotifyPolicy()
	oom := transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) {
		t.ReachedIncident, t.Problem = true, &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "OOMKilled"}
	})
	a, _ := IncidentAlert(oom, policy)
	if a.Title != "Deployment shop/api 容器异常（内存超限被终止）" || !strings.HasPrefix(a.Summary, "容器内存超限被终止") {
		t.Errorf("系统发现：%q / %q", a.Title, a.Summary)
	}
	if code, params := alert.TitlePhraseOf(a); code != alert.TitleIncidentProblem || params["type"] != "deployment" || params["target"] != "shop/api" ||
		params["signal"] != aiops.SignalContainerCrash || params["cause"] != "OOMKilled" {
		t.Errorf("发送记录的标题代码：%s %v", code, params)
	}

	cond := transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) {
		t.ReachedIncident = true
		t.Condition = &aiops.ConditionTrigger{ID: "cond-1", Name: "示例条件", Metric: "pod.memory_limit_pct", Threshold: 90, Unit: "percent", Value: 95}
	})
	a, _ = IncidentAlert(cond, policy)
	if a.Title != "Deployment shop/api 告警条件「示例条件」过线" {
		t.Errorf("告警条件：%q", a.Title)
	}
	if code, params := alert.TitlePhraseOf(a); code != alert.TitleIncidentCondition || params["condition"] != "示例条件" || params["target"] != "shop/api" {
		t.Errorf("告警条件的标题代码：%s %v", code, params)
	}

	plain, _ := IncidentAlert(transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) { t.ReachedIncident = true }), policy)
	if code, _ := alert.TitlePhraseOf(plain); plain.Title != "Deployment shop/api 风险异常" || code != alert.TitleIncidentRisk {
		t.Errorf("没有主证据：%q %s", plain.Title, code)
	}

	// 结束时没有这一轮的风险：不带问题，告警里已有的值不被冲掉（管道合并详情、标题不变）
	closing, _ := IncidentAlert(transition(aiops.TransitionClosed, nil), policy)
	if _, ok := closing.Details[alert.DetailProblemSignal]; ok {
		t.Errorf("关闭类不写问题：%v", closing.Details)
	}
}

// 条件与自带检测开的事件：峰值风险是按严重度换算的常数，通知里不写
func TestIncidentAlert_NoPeakRiskForSeverityBasedIncidents(t *testing.T) {
	policy := database.DefaultNotifyPolicy()
	cond := transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) {
		t.ReachedIncident = true
		t.Condition = &aiops.ConditionTrigger{ID: "cond-1", Name: "示例条件", Metric: "pod.memory_limit_pct", Threshold: 90, Unit: "percent", Value: 95}
	})
	a, _ := IncidentAlert(cond, policy)
	if _, ok := a.Details[alert.DetailPeakRisk]; ok {
		t.Errorf("条件事件不写峰值风险：%v", a.Details)
	}
	raised := transition(aiops.TransitionSeverityRaised, func(t *aiops.IncidentTransition) {
		t.ReachedIncident, t.ToState = true, aiops.StateIncident
		t.Detector = &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "a.example.com"}
	})
	if a, ok := IncidentAlert(raised, policy); ok && strings.Contains(a.Summary, "峰值风险") {
		t.Errorf("自带检测的事件升级不写峰值风险：%q", a.Summary)
	}
	plain, _ := IncidentAlert(transition(aiops.TransitionEscalated, func(t *aiops.IncidentTransition) { t.ReachedIncident = true }), policy)
	if _, ok := plain.Details[alert.DetailPeakRisk]; !ok {
		t.Errorf("系统发现的照常写：%v", plain.Details)
	}
}
