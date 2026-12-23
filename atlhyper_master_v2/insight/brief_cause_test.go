package insight

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// 总览里调查那一句：有查清的根本原因就给它，没有就给直接原因并写明根本原因还不确定，都没查清给最可能的或还差什么；
// 是上一轮的结论时前面先说清。以前只有一句的报告照旧（见 TestBrief_InvestigationSentence）
func TestBrief_TwoCauses(t *testing.T) {
	cause := func(statement string, confidence float64) model.InvestigationCause {
		return model.InvestigationCause{Statement: statement, Confidence: confidence}
	}
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{StartedAt: briefNow.Add(-4 * time.Hour)}}
	detail.RoundStartedAt = briefNow.Add(-8 * time.Minute)
	thisRound, earlier := briefNow.Add(-2*time.Minute).Format(time.RFC3339), briefNow.Add(-3*time.Hour).Format(time.RFC3339)
	for name, c := range map[string]struct {
		causes model.InvestigationCauses
		at     string
		codes  []string
		param  string // 最后一句的参数名
		want   string
	}{
		"查清了根本原因":   {model.InvestigationCauses{Direct: cause("内存超限被终止", 0.9), Root: cause("上限太小", 0.8)}, thisRound, []string{CodeBriefIncidentRootCause}, "statement", "上限太小"},
		"只查清了直接原因":  {model.InvestigationCauses{Direct: cause("内存超限被终止", 0.9), Root: cause("上限太小", 0.4), Gap: "差曲线"}, thisRound, []string{CodeBriefIncidentDirectCause}, "statement", "内存超限被终止"},
		"都没查清，有最可能": {model.InvestigationCauses{Direct: cause("内存超限被终止", 0.5), Root: cause("", 0.1), Gap: "差曲线"}, thisRound, []string{CodeBriefIncidentCauseLikely}, "statement", "内存超限被终止"},
		"什么都说不出":    {model.InvestigationCauses{Direct: cause("", 0), Root: cause("", 0), Gap: "差曲线"}, thisRound, []string{CodeBriefIncidentCauseGap}, "gap", "差曲线"},
		"上一轮的结论":    {model.InvestigationCauses{Direct: cause("内存超限被终止", 0.9), Root: cause("上限太小", 0.8)}, earlier, []string{CodeBriefIncidentCauseEarlier, CodeBriefIncidentRootCause}, "statement", "上限太小"},
	} {
		c.causes.MarkClear()
		src := briefSourceStub{detail: detail, inv: &model.IncidentInvestigation{Status: model.InvestigationDone, Structured: true, StartedAt: c.at,
			Findings: model.InvestigationFindings{Causes: &c.causes, RootCause: model.InvestigationRoot{Statement: "拼好的一段话"}}}}
		b, _ := NewBriefer(src).Brief(context.Background(), "c1", briefNow, true)
		var codes []string
		for _, p := range b.Body[len(b.Body)-len(c.codes):] {
			codes = append(codes, p.Code)
		}
		last := b.Body[len(b.Body)-1]
		if !slices.Equal(codes, c.codes) || last.Params[c.param] != c.want {
			t.Errorf("%s：%+v", name, b.Body)
		}
		if len(c.codes) == 2 && b.Body[len(b.Body)-2].Params["at"] != earlier {
			t.Errorf("%s：要写明是几点的结论：%+v", name, b.Body)
		}
		for _, p := range b.Body {
			if p.Params["statement"] == "拼好的一段话" {
				t.Errorf("%s：只给一样，不把拼好的那段话也写上：%+v", name, b.Body)
			}
		}
	}
}
