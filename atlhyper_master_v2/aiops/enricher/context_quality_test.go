package enricher

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// A1：核心层风险是 [0,1]，界面显示 [0,100]（gateway/handler/aiops/scale_risk.go）。
// 给模型的提示词必须与界面同一刻度：0.48 曾被 %.0f 写成「峰值风险: 0」，模型据此报告「峰值风险为 0」。
func TestBuildIncidentContext_RiskUsesDisplayScale(t *testing.T) {
	inc := &database.AIOpsIncident{ID: "inc-1", State: "stable", PeakRisk: 0.48, StartedAt: time.Now(), RootCause: "ns/pod/a"}
	entities := []*database.AIOpsIncidentEntity{
		{IncidentID: "inc-1", EntityKey: "ns/pod/a", Role: "root_cause", RLocal: 0.31, RFinal: 0.48},
		{IncidentID: "inc-1", EntityKey: "ns/svc/b", Role: "affected", RFinal: 0.2},
	}
	ctx := BuildIncidentContext(inc, entities, nil, nil)

	if !strings.Contains(ctx.IncidentSummary, "峰值风险: 48") {
		t.Errorf("summary 应写 48（0-100 刻度）：%s", ctx.IncidentSummary)
	}
	if !strings.Contains(ctx.RootCauseEntity, "自身风险分 31") || !strings.Contains(ctx.RootCauseEntity, "传播后风险分 48") {
		t.Errorf("根因实体应为 0-100 刻度：%s", ctx.RootCauseEntity)
	}
	if !strings.Contains(ctx.AffectedEntities, "风险分 20") {
		t.Errorf("受影响实体应为 0-100 刻度：%s", ctx.AffectedEntities)
	}
	for _, s := range []string{ctx.IncidentSummary, ctx.RootCauseEntity, ctx.AffectedEntities} {
		if strings.Contains(s, "0.48") || strings.Contains(s, "峰值风险: 0 ") {
			t.Errorf("不得出现 [0,1] 刻度的值：%s", s)
		}
	}
}

// A2：相似历史事件按根因实体查询，必须排除当前事件本身（曾把自己当成「相同 ID 的历史事件」）
func TestExcludeIncident(t *testing.T) {
	list := []*database.AIOpsIncident{{ID: "inc-cur"}, {ID: "inc-old-001"}, {ID: "inc-old-002"}}
	got := excludeIncident(list, "inc-cur")
	if len(got) != 2 || got[0].ID != "inc-old-001" || got[1].ID != "inc-old-002" {
		t.Errorf("got %+v", got)
	}
	if got := excludeIncident(nil, "x"); len(got) != 0 {
		t.Errorf("nil → 空，得到 %+v", got)
	}
}

// 给模型的事件上下文用读得懂的说法：对象是「类型 名字」，角色、状态、严重度、时间线类型不写代码名（模型会照抄进正文）
func TestBuildIncidentContext_ReadableNames(t *testing.T) {
	inc := &database.AIOpsIncident{ID: "inc-1", State: "incident", Severity: "critical", PeakRisk: 0.8, StartedAt: time.Now(), RootCause: "atlhyper-dev/pod/plan-sandbox-1"}
	entities := []*database.AIOpsIncidentEntity{
		{IncidentID: "inc-1", EntityKey: "atlhyper-dev/pod/plan-sandbox-1", Role: "root_cause", RLocal: 0.7, RFinal: 0.8},
		{IncidentID: "inc-1", EntityKey: "_cluster/node/desk-zero", Role: "affected", RFinal: 0.1},
	}
	timeline := []*database.AIOpsIncidentTimeline{{IncidentID: "inc-1", Timestamp: time.Now(), EventType: "anomaly_detected", EntityKey: "atlhyper-dev/pod/plan-sandbox-1", Detail: "容器异常: 容器 web: CrashLoopBackOff"}}
	ctx := BuildIncidentContext(inc, entities, timeline, nil)
	all := ctx.IncidentSummary + ctx.RootCauseEntity + ctx.AffectedEntities + ctx.TimelineText
	for _, want := range []string{"Pod atlhyper-dev/plan-sandbox-1", "节点 desk-zero", "根因", "受影响", "发现异常", "严重", "进行中"} {
		if !strings.Contains(all, want) {
			t.Errorf("缺「%s」：\n%s", want, all)
		}
	}
	for _, internal := range []string{"R_local", "R_final", "root_cause", "affected", "anomaly_detected", "_cluster/", "critical", "状态: incident"} {
		if strings.Contains(all, internal) {
			t.Errorf("出现内部写法「%s」：\n%s", internal, all)
		}
	}
}

// 条件开的事件：峰值风险是按严重度换算的常数，提示词里不当风险写
func TestBuildIncidentContext_SeverityBasedRisk(t *testing.T) {
	inc := &database.AIOpsIncident{ID: "inc-1", State: "stable", Severity: "high", PeakRisk: 0.7, StartedAt: time.Now(), RootCause: "ns/pod/a", Source: database.IncidentSourceCondition}
	ctx := BuildIncidentContext(inc, nil, nil, nil)
	if strings.Contains(ctx.IncidentSummary, "峰值风险: 70") || !strings.Contains(ctx.IncidentSummary, "按严重度定级") {
		t.Errorf("条件事件不写峰值风险的数：%s", ctx.IncidentSummary)
	}
}
