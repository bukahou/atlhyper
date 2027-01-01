package casefile

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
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
	return previousContextOf(t, "", history, reports)
}

// previousContextOf 同上，happened 是当前事件记下的「出了什么事」
func previousContextOf(t *testing.T, happened string, history []*database.AIOpsIncident, reports map[string][]*database.AIReport) (*prompts.IncidentPromptContext, *previousReports) {
	t.Helper()
	now := time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)
	inc := &database.AIOpsIncident{ID: "inc-now", ClusterID: "cluster-a", State: "warning", Severity: "medium", StartedAt: now,
		Subject: "shop/ingress/gateway", RootCause: "shop/ingress/gateway", Source: database.IncidentSourceDetector, HappenedJSON: happened}
	repo := &casefiletest.MockIncidentRepo{Incident: inc, ByEntity: history,
		Entities: []*database.AIOpsIncidentEntity{{IncidentID: inc.ID, EntityKey: inc.Subject, Role: "root_cause"}}}
	rr := &previousReports{byIncident: reports}
	e := &Sources{IncidentRepo: repo, ReportRepo: rr}
	ev, err := e.AssembleIncidentContext(context.Background(), inc.ID)
	if err != nil {
		t.Fatal(err)
	}
	return ev.PromptContext(0), rr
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
	got := pc.Previous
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
			if pc.Previous != "" || strings.Contains(prompts.BuildBackgroundPrompt(pc).User, "上一次没查清") {
				t.Errorf("不该有这一节：%q", pc.Previous)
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
	if !strings.Contains(pc.Previous, "inc-2") || !strings.Contains(pc.Previous, "第二次留下的") || strings.Contains(pc.Previous, "最早那一次的") {
		t.Errorf("应取最近一起有调查的：\n%s", pc.Previous)
	}
	if strings.Join(rr.asked, ",") != "inc-3,inc-2" {
		t.Errorf("从近到远找，找到就停：%v", rr.asked)
	}
}

// probeKind 从外面打不开（自带检测）的事件记下的那一份；slowKind 是另一种事
const (
	probeKind = `{"latest":{"at":"2026-12-17T03:00:00Z","detector":{"key":"probe_unreachable","target":"shop.example.com"}},"worst":{"at":"2026-12-17T03:00:00Z","detector":{"key":"probe_unreachable","target":"shop.example.com"}}}`
	slowKind  = `{"latest":{"at":"2026-12-17T03:00:00Z","detector":{"key":"cert_expiring","target":"shop.example.com"}},"worst":{"at":"2026-12-17T03:00:00Z","detector":{"key":"cert_expiring","target":"shop.example.com"}}}`
)

func stuckReport(t *testing.T, gap string, at time.Time) *database.AIReport {
	t.Helper()
	causes := &model.InvestigationCauses{Direct: model.InvestigationCause{Statement: "发布后入口回 404", Confidence: 0.9},
		Root: model.InvestigationCause{Statement: "", Confidence: 0.2}, Gap: gap}
	causes.MarkClear()
	out, err := json.Marshal(model.InvestigationFindings{Summary: "s", Causes: causes,
		Confirmed: []model.InvestigationPoint{{Statement: "发布在打不开之前 40 秒"}},
		RuledOut:  []model.InvestigationPoint{{Statement: "不是证书"}, {Statement: "不是节点"}, {Statement: "不是网关重启"}, {Statement: "第四条排除"}},
		Open:      []model.InvestigationPoint{}})
	if err != nil {
		t.Fatal(err)
	}
	return analysisReport(string(out), at)
}

// 发布后入口回 404 反复查、反复卡在同一处：带上次的结论、还差什么、证实与排除过的，写明查过几次、几次没查清，
// 并要求先补上次缺的、写的这一份单独读得懂；上次没有列「还不确定」也带
func TestPrevious_SameMatterCarriesGap(t *testing.T) {
	base := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	kinds := []string{probeKind, slowKind, probeKind, probeKind}
	history, reports := []*database.AIOpsIncident{}, map[string][]*database.AIReport{}
	for i, kind := range kinds {
		at := base.Add(time.Duration(i) * 24 * time.Hour)
		h := closedIncident(fmt.Sprintf("inc-%d", i), at)
		h.HappenedJSON = kind
		history = append(history, h)
		reports[h.ID] = []*database.AIReport{stuckReport(t, fmt.Sprintf("第 %d 次：没读到新版本那个端口有没有这个路径", i), at.Add(5*time.Minute))}
	}
	reports["inc-3"] = nil // 最近那起归在一组里、没有自己的调查：用代表那一起的
	history[3].CoGroupID = "inc-head"
	reports["inc-head"] = []*database.AIReport{stuckReport(t, "代表那一起：没读到路由的状态", base.Add(72*time.Hour))}

	pc, _ := previousContextOf(t, probeKind, history, reports)
	for _, want := range []string{"同一对象的同一种事，以前最近几起里查过 3 次，其中 3 次没查清根本原因", "inc-3", "发布后入口回 404", "直接原因 90%，根本原因 20%",
		"那次还差：代表那一起：没读到路由的状态", "发布在打不开之前 40 秒", "不是网关重启", "共 4 条，列出前 3 条"} {
		if !strings.Contains(pc.Previous, want) {
			t.Errorf("缺「%s」：\n%s", want, pc.Previous)
		}
	}
	if strings.Contains(pc.Previous, "第四条排除") {
		t.Errorf("裁掉的不写：\n%s", pc.Previous)
	}
	user := prompts.BuildAnalysisUserPrompt(pc)
	for _, want := range []string{"## 同一件事上一次查到哪了", "不当成这一次的原因", "先补它缺的", "这一份要单独读得懂"} {
		if !strings.Contains(user, want) {
			t.Errorf("深度分析的消息里缺「%s」", want)
		}
	}

	// 同一对象、但不是同一种事：不带结论（上一次没有「还不确定」时整节不出现）
	if pc, _ := previousContextOf(t, slowKind, history[2:], reports); pc.Previous != "" || pc.PreviousRepeats {
		t.Errorf("不是同一种事不带结论：\n%s", pc.Previous)
	}
}

// 带着上一次的调查时，都要求这一份单独读得懂，不教它拿上一次作比
func TestPrompts_EachReportStandsAlone(t *testing.T) {
	previous := func(repeats bool) string {
		return prompts.BuildAnalysisUserPrompt(&prompts.IncidentPromptContext{IncidentSummary: "s", Previous: "还差：没读到路由的状态", PreviousRepeats: repeats})
	}
	for name, text := range map[string]string{"同一件事": previous(true), "同一对象别的事": previous(false),
		"人补充说明后重新调查": prompts.BuildReinvestigationNote("alice", "看看网关", &prompts.PreviousConclusion{At: "03:00", Cause: "c"})} {
		if !strings.Contains(text, "这一份要单独读得懂") || strings.Contains(text, "和上次一样") {
			t.Errorf("%s：%s", name, text)
		}
	}
}
