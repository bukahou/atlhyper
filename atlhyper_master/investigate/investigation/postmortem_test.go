package investigation

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/model"
)

func TestPostmortemUserPrompt_Times(t *testing.T) {
	n := int64(185)
	p := prompts.BuildPostmortemUserPrompt(&prompts.IncidentPromptContext{}, prompts.PostmortemTimes{Notify: &n}, "", nil)
	for _, want := range []string{"通知（开立 → 第一次发出通知）：3 分 5 秒", "接手（第一次通知 → 有人认领；没人认领时取第一次有人批准方案）：没有人认领、也没有人批准方案", "这起事件没有调查结论"} {
		if !strings.Contains(p, want) {
			t.Errorf("用户消息里应有 %q", want)
		}
	}
}

// 模型没交复盘稿：归为「没交报告」（ai_no_report），⛔ 不说成模型服务出错
func TestDraftPostmortem_NoDraftIsNoReport(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, &textOnlyAIService{newMockAIService(`{}`)})
	_, err := e.DraftPostmortem(context.Background(), "inc-test-001", model.PostmortemTimes{}, nil)
	if !errors.Is(err, ai.ErrNoReport) || ai.ErrorCode(err) != ai.CodeNoReport {
		t.Errorf("没交稿应归为没交报告：%v（%s）", err, ai.ErrorCode(err))
	}
}

// 复盘起草的材料里，分两栏的原因只写一遍，不再另说「根因」
func TestFindingsText_CausesOnce(t *testing.T) {
	box := &report.ReportBox{}
	raw := reporttest.ReportWithCauses(reporttest.CauseJSON("查询接口变慢", 0.9), reporttest.CauseJSON("存储慢", 0.4), "看不到存储自己的指标")
	if _, err := report.NewReportTool(box, "", nil, report.ReportCode{}).Call(context.Background(), "c1", casefiletest.AllowAll, []byte(raw)); err != nil {
		t.Fatalf("应收下：%v", err)
	}
	if got := findingsText(box.Take().InvestigationFindings); strings.Count(got, "查询接口变慢") != 1 || strings.Contains(got, "根因") {
		t.Errorf("复盘起草的材料：%s", got)
	}
}
