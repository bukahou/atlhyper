package enricher

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// previousReports 按事件给调查报告（按时间倒序，与库里的读法一致）
type previousReports struct {
	database.AIReportRepository
	byIncident map[string][]*database.AIReport
	asked      []string
}

func (r *previousReports) ListByIncident(_ context.Context, id string) ([]*database.AIReport, error) {
	r.asked = append(r.asked, id)
	return r.byIncident[id], nil
}

func findingsWithOpen(t *testing.T, open ...string) string {
	t.Helper()
	f := model.InvestigationFindings{Summary: "s", RootCause: model.InvestigationRoot{Statement: "就绪后仍回 404，原因未知"}, Confidence: 0.4,
		Confirmed: []model.InvestigationPoint{}, RuledOut: []model.InvestigationPoint{}, Open: []model.InvestigationPoint{}}
	for i, s := range open {
		f.Open = append(f.Open, model.InvestigationPoint{Statement: s, Basis: fmt.Sprintf("缺第 %d 样数据", i+1)})
	}
	out, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// previousOpenContext 当前事件 inc-now（主体 shop/ingress/gateway，开始于 now），同一主体的历史事件 history、报告 reports
func previousOpenContext(t *testing.T, history []*database.AIOpsIncident, reports map[string][]*database.AIReport) (*prompts.IncidentPromptContext, *previousReports) {
	t.Helper()
	now := time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)
	inc := &database.AIOpsIncident{ID: "inc-now", ClusterID: "cluster-a", State: "warning", Severity: "medium", StartedAt: now,
		Subject: "shop/ingress/gateway", RootCause: "shop/ingress/gateway", Source: database.IncidentSourceDetector}
	repo := &mockIncidentRepo{incident: inc, byEntity: history,
		entities: []*database.AIOpsIncidentEntity{{IncidentID: inc.ID, EntityKey: inc.Subject, Role: "root_cause"}}}
	rr := &previousReports{byIncident: reports}
	e := NewEnricher(repo, rr, newMockAIService("{}"))
	ev, err := e.assembleIncidentContext(context.Background(), inc.ID)
	if err != nil {
		t.Fatal(err)
	}
	return ev.promptContext(0), rr
}

func closedIncident(id string, started time.Time) *database.AIOpsIncident {
	resolved := started.Add(10 * time.Minute)
	return &database.AIOpsIncident{ID: id, ClusterID: "cluster-a", State: "stable", StartedAt: started, ResolvedAt: &resolved,
		Subject: "shop/ingress/gateway", RootCause: "shop/ingress/gateway", DurationS: 600}
}

func analysisReport(findings string, at time.Time) *database.AIReport {
	return &database.AIReport{Role: ai.RoleAnalysis, Findings: findings, CreatedAt: at}
}

// 同一对象上一起已结束事件的调查留下的「还不确定」最多 3 条带进这一次的上下文，写明是哪一起、什么时候、是上一次留下的；
// 后台摘要、深度分析、复盘三种提示词里都有这一节
func TestPreviousOpen_CarriedIntoNextInvestigation(t *testing.T) {
	prevStart := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	pc, _ := previousOpenContext(t, []*database.AIOpsIncident{closedIncident("inc-prev", prevStart)}, map[string][]*database.AIReport{
		"inc-prev": {analysisReport(findingsWithOpen(t, "是网关回的 404 还是应用回的", "新版本那个端口有没有这个路径", "网关路由是不是还没同步", "第四条"), prevStart.Add(5*time.Minute))},
	})
	got := pc.PreviousOpen
	for _, want := range []string{"inc-prev", "2026-12-17T03:00:00", "上一次", "是网关回的 404 还是应用回的", "缺第 1 样数据", "网关路由是不是还没同步", "共 4 条"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
	if strings.Contains(got, "第四条") {
		t.Errorf("最多 3 条：\n%s", got)
	}
	for name, user := range map[string]string{
		"后台摘要": prompts.BuildBackgroundPrompt(pc).User,
		"深度分析": prompts.BuildAnalysisUserPrompt(pc),
		"复盘":   prompts.BuildPostmortemUserPrompt(pc, prompts.PostmortemTimes{}, "", nil),
	} {
		if !strings.Contains(user, "是网关回的 404 还是应用回的") {
			t.Errorf("%s的提示词里没有上一次没查清的：\n%s", name, user)
		}
	}
}

// 没有上一次时不出现这一节：没有历史、上一起还没结束、上一起晚于这一起、上一次调查没有不确定的、只有旧的文字报告
func TestPreviousOpen_AbsentWithoutPrevious(t *testing.T) {
	prevStart := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	open := map[string][]*database.AIReport{"inc-prev": {analysisReport(findingsWithOpen(t, "还不确定的一条"), prevStart)}}
	ongoing := closedIncident("inc-prev", prevStart)
	ongoing.ResolvedAt, ongoing.State = nil, "incident"
	for _, tc := range []struct {
		name    string
		history []*database.AIOpsIncident
		reports map[string][]*database.AIReport
	}{
		{"没有历史", nil, open},
		{"上一起还没结束", []*database.AIOpsIncident{ongoing}, open},
		{"历史里那一起晚于这一起", []*database.AIOpsIncident{closedIncident("inc-prev", prevStart.Add(48*time.Hour))}, open},
		{"上一次调查没有不确定的", []*database.AIOpsIncident{closedIncident("inc-prev", prevStart)},
			map[string][]*database.AIReport{"inc-prev": {analysisReport(findingsWithOpen(t), prevStart)}}},
		{"只有旧的文字报告", []*database.AIOpsIncident{closedIncident("inc-prev", prevStart)},
			map[string][]*database.AIReport{"inc-prev": {{Role: ai.RoleAnalysis, Summary: "文字", CreatedAt: prevStart}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pc, _ := previousOpenContext(t, tc.history, tc.reports)
			if pc.PreviousOpen != "" || strings.Contains(prompts.BuildBackgroundPrompt(pc).User, "上一次没查清") {
				t.Errorf("不该有这一节：%q", pc.PreviousOpen)
			}
		})
	}
}

// 最近一起已结束的没有调查（如归进一组、没有自动调查）：往前找有调查的那一起（最多看 3 起）
func TestPreviousOpen_SkipsIncidentWithoutInvestigation(t *testing.T) {
	base := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	history := []*database.AIOpsIncident{
		closedIncident("inc-1", base), closedIncident("inc-3", base.Add(48*time.Hour)), closedIncident("inc-2", base.Add(24*time.Hour)),
	}
	pc, rr := previousOpenContext(t, history, map[string][]*database.AIReport{
		"inc-1": {analysisReport(findingsWithOpen(t, "最早那一次的"), base)},
		"inc-2": {analysisReport(findingsWithOpen(t, "第二次留下的"), base.Add(24*time.Hour))},
	})
	if !strings.Contains(pc.PreviousOpen, "inc-2") || !strings.Contains(pc.PreviousOpen, "第二次留下的") || strings.Contains(pc.PreviousOpen, "最早那一次的") {
		t.Errorf("应取最近一起有调查的：\n%s", pc.PreviousOpen)
	}
	if strings.Join(rr.asked, ",") != "inc-3,inc-2" {
		t.Errorf("从近到远找，找到就停：%v", rr.asked)
	}
}
