package enricher

import (
	"AtlHyper/atlhyper_master_v2/ai"
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
)

func allowAll(string) bool { return true }

const goodReport = `{
  "summary": "inventory-db-0 内存不够，被反复终止",
  "rootCause": {"statement": "内存上限 512Mi 不够用", "entityKey": "data/pod/inventory-db-0"},
  "confirmed": [{"statement": "它最早出问题", "basis": "比 checkout 早 1 分钟"}],
  "ruledOut": [{"statement": "不是发布引起的", "basis": "最近 24 小时没有变更"}],
  "open": [],
  "proposals": [{"title": "内存上限调到 1Gi", "rationale": "按数据量估算要 800Mi", "command": "kubectl set resources ..."}],
  "confidence": 0.8
}`

func TestReportTool_ValidatesAndKeeps(t *testing.T) {
	box := &reportBox{}
	tool := newReportTool(box)
	if tool.Name() != ReportName || !strings.Contains(string(tool.InputSchema()), `"rootCause"`) {
		t.Fatalf("schema：%s", tool.InputSchema())
	}
	for name, raw := range map[string]string{
		"缺根因":     `{"summary":"x","confirmed":[],"ruledOut":[],"open":[],"proposals":[],"confidence":0.5}`,
		"把握超出范围":  strings.Replace(goodReport, `"confidence": 0.8`, `"confidence": 3`, 1),
		"未知字段":    strings.Replace(goodReport, `"summary"`, `"extra": 1, "summary"`, 1),
		"根因一句话太长": strings.Replace(goodReport, "内存上限 512Mi 不够用", strings.Repeat("长", maxStatement+1), 1),
	} {
		if _, err := tool.Call(context.Background(), "c1", allowAll, []byte(raw)); !errors.Is(err, toolkit.ErrInvalidParams) {
			t.Errorf("%s：应退回，得到 %v", name, err)
		}
	}
	if box.take() != nil {
		t.Fatal("不合格的报告不该收下")
	}
	if _, err := tool.Call(context.Background(), "c1", allowAll, []byte(goodReport)); err != nil {
		t.Fatal(err)
	}
	r := box.take()
	if r == nil || r.RootCause.EntityKey != "data/pod/inventory-db-0" || len(r.Confirmed) != 1 || len(r.Proposals) != 1 {
		t.Fatalf("收下的报告：%+v", r)
	}
	findings, proposals, err := storedReport(r)
	if err != nil || !strings.Contains(findings, `"ruledOut":[{"statement":"不是发布引起的"`) || !strings.HasPrefix(proposals, `[{"title":"内存上限调到 1Gi"`) {
		t.Errorf("存库形态：%s / %s / %v", findings, proposals, err)
	}
	if s := reportAsSummary(r, "inc-1"); s.RootCauseAnalysis != "内存上限 512Mi 不够用" || s.Recommendations[0].Action != "内存上限调到 1Gi" {
		t.Errorf("旧三列：%+v", s)
	}
}

// 建议里的改动按执行前同一套规则校验：不合格的退回
func TestReportTool_ValidatesChange(t *testing.T) {
	box := &reportBox{}
	tool := newReportTool(box)
	bad := strings.Replace(goodReport, `"command": "kubectl set resources ..."`, `"change": {"kind": "set_resources", "target": {"kind": "Deployment", "namespace": "data", "name": "db"}, "container": "postgres", "limits": {"memory": "lots"}}`, 1)
	if _, err := tool.Call(context.Background(), "c1", allowAll, []byte(bad)); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("数量写错的改动要退回：%v", err)
	}
	good := strings.Replace(goodReport, `"command": "kubectl set resources ..."`, `"change": {"kind": "set_resources", "target": {"kind": "Deployment", "namespace": "data", "name": "db"}, "container": "postgres", "limits": {"memory": "1Gi"}}`, 1)
	if _, err := tool.Call(context.Background(), "c1", allowAll, []byte(good)); err != nil {
		t.Fatal(err)
	}
	if r := box.take(); r == nil || r.Proposals[0].Change == nil || r.Proposals[0].Change.Limits["memory"] != "1Gi" {
		t.Errorf("收下的改动：%+v", r)
	}
	if !strings.Contains(string(tool.InputSchema()), `"set_resources"`) {
		t.Error("schema 里要有改动类型的枚举")
	}
}

// 模型只输出文字、没有交报告：记失败（ai_no_report），不把文字当成报告存下
func TestRunAnalysis_TextWithoutReportFails(t *testing.T) {
	repo := &mockIncidentRepo{incident: makeTestIncident(), entities: makeTestEntities(), timeline: makeTestTimeline()}
	reports := &captureReportRepo{}
	e := NewEnricher(repo, reports, &textOnlyAIService{newMockAIService(`{}`)})
	err := e.runAnalysis(context.Background(), "inc-test-001", "manual")
	if !errors.Is(err, ai.ErrNoReport) || ai.ErrorCode(err) != ai.CodeNoReport {
		t.Errorf("应记没交报告：%v", err)
	}
	if len(reports.saved) != 0 {
		t.Errorf("不应存下报告：%d", len(reports.saved))
	}
}

type textOnlyAIService struct{ *mockAIService }

func (s *textOnlyAIService) Analyze(context.Context, *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	return &ai.AnalyzeResult{Response: `{"summary":"s","rootCauseAnalysis":"r"}`, ProviderName: "p", Model: "m"}, nil
}
