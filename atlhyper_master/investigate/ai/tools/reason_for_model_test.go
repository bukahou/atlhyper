package tools

import (
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 交给模型的事件详情：主证据与证据的原因码 K8s 原名原样、自己的码「说法（原码）」，证据原文用给模型的那一句；
// 页面那一份（同一个详情对象）不被改动（阳性对照）
func TestIncidentDetailForModel_ReasonCodes(t *testing.T) {
	f := newQuestionFixture()
	f.incidentDetail = &aiops.IncidentDetail{Incident: *f.incidents[0],
		Headline: &aiops.IncidentHeadline{Signal: aiops.SignalContainerCrash, Reason: "RecentCrash", AffectedMembers: 1, TotalMembers: 2},
		Evidence: []aiops.IncidentEvidence{
			{Signal: aiops.SignalContainerCrash, Reason: "RecentCrash", Detail: "容器 web: 刚崩溃过，已重启", ModelDetail: "容器 web: 刚崩溃过，已重启（RecentCrash）"},
			{Signal: aiops.SignalNotReady, Reason: "OOMKilled", Detail: "容器 web: 内存超限被终止", ModelDetail: "容器 web: OOMKilled"},
			{Signal: aiops.SignalNodeDown, Reason: "not_ready", Detail: "节点不就绪（Ready 条件不是 True）"},
			{Signal: aiops.SignalWorkloadUnavailable, Reason: "50", Detail: "Deployment web 不可用 50%"},
		}}
	got := askTool(t, f, "get_incident", `{"incident_id":"inc-0000000000000001"}`, allowAll)
	if r := pathOf(got, "headline", "reason"); r != "刚崩溃过，已重启（RecentCrash）" {
		t.Errorf("主证据：%v", r)
	}
	raw, _ := json.Marshal(pathOf(got, "evidence"))
	var ev []map[string]any
	if err := json.Unmarshal(raw, &ev); err != nil || len(ev) != 4 {
		t.Fatalf("证据：%s", raw)
	}
	want := []struct{ reason, detail string }{
		{"刚崩溃过，已重启（RecentCrash）", "容器 web: 刚崩溃过，已重启（RecentCrash）"},
		{"OOMKilled", "容器 web: OOMKilled"},
		{"不就绪（not_ready）", "节点不就绪（Ready 条件不是 True）"},
		{"50%", "Deployment web 不可用 50%"},
	}
	for i, w := range want {
		if ev[i]["reason"] != w.reason || ev[i]["detail"] != w.detail {
			t.Errorf("证据 %d：%v，应为 %+v", i, ev[i], w)
		}
	}
	// 阳性对照：页面那一份原样
	if d := f.incidentDetail; d.Headline.Reason != "RecentCrash" || d.Evidence[0].Reason != "RecentCrash" || d.Evidence[1].Detail != "容器 web: 内存超限被终止" {
		t.Errorf("页面的详情被改了：%+v %+v", d.Headline, d.Evidence)
	}
}

// 风险工具：信号用给模型的原文；没有单独写法的用原文
func TestRiskToolsUseModelDetail(t *testing.T) {
	signals := []aiops.RiskSignal{
		{Metric: "container_anomaly", Detail: "容器异常: 容器 web: 内存超限被终止", ModelDetail: "容器异常: 容器 web: OOMKilled"},
		{Metric: "critical_event", Detail: "K8s 事件 BackOff: x"},
	}
	out := describeClusterRisk(nil, []*aiops.EntityRisk{{EntityKey: "ns-a/pod/web-1", RFinal: 0.6, RiskLevel: "medium", Signals: signals}})
	if !strings.Contains(out, "容器 web: OOMKilled") || strings.Contains(out, "内存超限被终止") || !strings.Contains(out, "K8s 事件 BackOff: x") {
		t.Errorf("集群风险：%s", out)
	}
	detail := &aiops.EntityRiskDetail{EntityRisk: aiops.EntityRisk{EntityKey: "ns-a/pod/web-1", RFinal: 0.6, RiskLevel: "medium"},
		Metrics: []*aiops.AnomalyResult{{MetricName: "container_anomaly", IsAnomaly: true, Detail: "容器 web: 刚崩溃过，已重启", ModelDetail: "容器 web: 刚崩溃过，已重启（RecentCrash）"}}}
	if out := describeEntityRisk(detail); !strings.Contains(out, "刚崩溃过，已重启（RecentCrash）") {
		t.Errorf("实体详情：%s", out)
	}
}

// 交给模型的影响数字：累计重启次数是这些 Pod 起来以来的总数，字段名与那一句都照这个意思写（不读成窗口内的次数）；
// 没有近期重启过的成员时不写这一项；页面那一份原样（阳性对照）
func TestIncidentDetailForModel_RestartsSincePodStart(t *testing.T) {
	f := newQuestionFixture()
	pods, total := 2, 30
	f.incidentDetail = &aiops.IncidentDetail{Incident: *f.incidents[0],
		Impact: aiops.IncidentImpact{RestartedPods: &pods, RestartsTotal: &total, RestartWindowSeconds: 86400}}
	got := askTool(t, f, "get_incident", `{"incident_id":"inc-0000000000000001"}`, allowAll)
	if s := pathOf(got, "impact", "restarts"); s != "近 24 小时内重启过的成员 Pod 2 个（这些 Pod 起来以来共重启 30 次）" {
		t.Errorf("重启那一句：%v", s)
	}
	if n := pathOf(got, "impact", "restartsSincePodStart"); n != float64(30) {
		t.Errorf("起来以来的重启次数：%v", n)
	}
	if v := pathOf(got, "impact", "restartsTotal"); v != nil {
		t.Errorf("不应再有容易读成窗口内次数的 restartsTotal：%v", v)
	}
	if d := f.incidentDetail; d.Impact.RestartsTotal == nil || *d.Impact.RestartsTotal != 30 {
		t.Errorf("页面的详情被改了：%+v", d.Impact)
	}

	f.incidentDetail = &aiops.IncidentDetail{Incident: *f.incidents[0], Impact: aiops.IncidentImpact{RestartWindowSeconds: 86400}}
	got = askTool(t, f, "get_incident", `{"incident_id":"inc-0000000000000001"}`, allowAll)
	if s := pathOf(got, "impact", "restarts"); s != nil {
		t.Errorf("没有近期重启过的成员时不写：%v", s)
	}
}
