package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/model/command"
)

func allowAll(string) bool { return true }

const goodReport = `{
  "failureExtent": "none", "summary": "inventory-db-0 内存不够，被反复终止",
  "causes": {
    "direct": {"statement": "容器内存超限被终止", "entityKey": "data/pod/inventory-db-0", "confidence": 0.95},
    "root": {"statement": "内存上限 512Mi 不够用", "entityKey": "data/statefulset/inventory-db", "confidence": 0.8},
    "gap": ""
  },
  "confirmed": [{"statement": "它最早出问题", "basis": "比 checkout 早 1 分钟", "key": "db-first"}],
  "ruledOut": [{"statement": "不是发布引起的", "basis": "最近 24 小时没有变更", "key": "recent-deploy"}],
  "open": [],
  "proposals": [{"title": "内存上限调到 1Gi", "rationale": "按数据量估算要 800Mi", "command": "kubectl set resources ..."}]
}`

func TestReportTool_ValidatesAndKeeps(t *testing.T) {
	box := &reportBox{}
	tool := newReportTool(box, "", nil, reportCode{})
	if tool.Name() != ReportName || !strings.Contains(string(tool.InputSchema()), `"causes"`) {
		t.Fatalf("schema：%s", tool.InputSchema())
	}
	for name, raw := range map[string]string{
		"缺原因":     `{"failureExtent": "none", "summary":"x","confirmed":[],"ruledOut":[],"open":[],"proposals":[]}`,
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
	if r == nil || r.RootCause.EntityKey != "data/statefulset/inventory-db" || r.Confidence != 0.8 || len(r.Confirmed) != 1 || len(r.Proposals) != 1 {
		t.Fatalf("收下的报告：%+v", r)
	}
	findings, proposals, err := storedReport(r)
	if err != nil || !strings.Contains(findings, `"ruledOut":[{"statement":"不是发布引起的"`) || !strings.HasPrefix(proposals, `[{"title":"内存上限调到 1Gi"`) {
		t.Errorf("存库形态：%s / %s / %v", findings, proposals, err)
	}
	if s := reportAsSummary(r); s.RootCauseAnalysis != "直接原因：容器内存超限被终止。根本原因：内存上限 512Mi 不够用。" || s.Recommendations[0].Action != "内存上限调到 1Gi" {
		t.Errorf("旧三列：%+v", s)
	}
}

// 建议里的改动按执行前同一套规则校验：不合格的退回
func TestReportTool_ValidatesChange(t *testing.T) {
	box := &reportBox{}
	tool := newReportTool(box, "", nil, reportCode{})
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
	err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: "manual"})
	if !errors.Is(err, ai.ErrNoReport) || ai.ErrorCode(err) != ai.CodeNoReport {
		t.Errorf("应记没交报告：%v", err)
	}
	if len(reports.saved) != 0 {
		t.Errorf("不应存下报告：%d", len(reports.saved))
	}
}

type textOnlyAIService struct{ *mockAIService }

func (s *textOnlyAIService) Analyze(context.Context, *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	return &ai.AnalyzeResult{Response: `{"failureExtent": "none", "summary":"s","rootCauseAnalysis":"r"}`, ProviderName: "p", Model: "m"}, nil
}

// 交报告的参数结构要能原样交给 strict 的厂商（Claude 的 strict 工具只认结构）：
// 每个对象都不许有任意键（任意键的对象在 strict 下只能交 {}，改资源的建议就怎么也交不对）；
// 长度、条数、取值范围这些 strict 会去掉的约束不放在结构里，写进说明（模型看得到）、由服务端逐处检查
func TestReportTool_SchemaSurvivesStrict(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal(newReportTool(&reportBox{}, "", nil, reportCode{}).InputSchema(), &schema); err != nil {
		t.Fatal(err)
	}
	var walk func(path string, node map[string]any)
	walk = func(path string, node map[string]any) {
		for _, kw := range []string{"maxLength", "minLength", "maxItems", "minItems", "minimum", "maximum"} {
			if _, ok := node[kw]; ok {
				t.Errorf("%s 带 %s：strict 下模型看不到，改写进说明", path, kw)
			}
		}
		if ap, ok := node["additionalProperties"]; ok && ap != false {
			t.Errorf("%s 是任意键的对象（additionalProperties = %v）：strict 下只能交空对象", path, ap)
		}
		if props, ok := node["properties"].(map[string]any); ok {
			for name, p := range props {
				if m, ok := p.(map[string]any); ok {
					walk(path+"."+name, m)
				}
			}
		}
		if items, ok := node["items"].(map[string]any); ok {
			walk(path+"[]", items)
		}
	}
	walk("$", schema)

	change := schema["properties"].(map[string]any)["proposals"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)["change"].(map[string]any)
	for _, part := range []string{"requests", "limits"} {
		props, _ := change["properties"].(map[string]any)[part].(map[string]any)["properties"].(map[string]any)
		if props["cpu"] == nil || props["memory"] == nil || len(props) != len(command.ResourceKeys) {
			t.Errorf("%s 要把能改的资源项列成字段：%v", part, props)
		}
	}
	desc := func(path ...string) string {
		node := schema
		for _, p := range path {
			node = node[p].(map[string]any)
		}
		d, _ := node["description"].(string)
		return d
	}
	if d := desc("properties", "summary"); !strings.Contains(d, strconv.Itoa(maxBasis)) {
		t.Errorf("说明里要写上限：%q", d)
	}
	if d := desc("properties", "confirmed"); !strings.Contains(d, strconv.Itoa(maxFindings)) {
		t.Errorf("说明里要写条数上限：%q", d)
	}
}

// 模型常见的几种交法：超长、空的依据、条数太多、改资源却没写改成多少。都退回，逐处说清哪里、哪一类；退回的话里不带报告原文
func TestReportTool_RejectionsSayWhereAndWhy(t *testing.T) {
	long := strings.Repeat("长", maxBasis+1)
	var points []string
	for i := 0; i <= maxFindings; i++ {
		points = append(points, fmt.Sprintf(`{"statement": "s", "basis": "b", "key": "k%d"}`, i))
	}
	nine := strings.Join(points, ",")
	for name, c := range map[string]struct {
		raw        string
		field, cat string
	}{
		"依据太长":      {strings.Replace(goodReport, "比 checkout 早 1 分钟", long, 1), "confirmed[0].basis", toolkit.IssueTooLong},
		"不确定的没写依据":  {strings.Replace(goodReport, `"open": []`, `"open": [{"statement": "是否还有别的原因", "basis": "", "key": "other-cause"}]`, 1), "open[0].basis", toolkit.IssueEmpty},
		"证实了的太多":    {strings.Replace(goodReport, `"confirmed": [{"statement": "它最早出问题", "basis": "比 checkout 早 1 分钟", "key": "db-first"}]`, `"confirmed": [`+nine+`]`, 1), "confirmed", toolkit.IssueTooMany},
		"把握超出范围":    {strings.Replace(goodReport, `"confidence": 0.8`, `"confidence": 3`, 1), "causes.root.confidence", toolkit.IssueOutOfRange},
		"改资源没写改成多少": {strings.Replace(goodReport, `"command": "kubectl set resources ..."`, `"change": {"kind": "set_resources", "target": {"kind": "Deployment", "namespace": "data", "name": "db"}, "container": "postgres", "limits": {}}`, 1), "proposals[0].change", toolkit.IssueInvalidValue},
	} {
		box := &reportBox{}
		_, err := newReportTool(box, "", nil, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(c.raw))
		issues := toolkit.Issues(err)
		if !errors.Is(err, toolkit.ErrInvalidParams) || len(issues) != 1 || issues[0].Field != c.field || issues[0].Category != c.cat {
			t.Errorf("%s：应退回 %s / %s，得到 %+v（%v）", name, c.field, c.cat, issues, err)
			continue
		}
		if strings.Contains(err.Error(), long) {
			t.Errorf("%s：退回的话不带报告原文", name)
		}
		if box.take() != nil {
			t.Errorf("%s：不合格的报告不该收下", name)
		}
	}
}

// 字数超了：退回的话给出留了余量的目标字数（模型数不准字数，只说「改短」常常改完还超、反复重交）
func TestReportTool_TooLongGivesTargetWithMargin(t *testing.T) {
	raw := strings.Replace(goodReport, "比 checkout 早 1 分钟", strings.Repeat("长", maxBasis+40), 1)
	_, err := newReportTool(&reportBox{}, "", nil, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(raw))
	issues := toolkit.Issues(err)
	if len(issues) != 1 || !strings.Contains(issues[0].Detail, fmt.Sprintf("删到 %d 字以内", maxBasis*4/5)) {
		t.Errorf("退回的话：%+v", issues)
	}
}

// 正文里出现工具名（名字来自注册表）：退回，说清是哪一栏、哪个名字，让模型改写成查的是什么
func TestReportTool_RejectsToolNamesInText(t *testing.T) {
	box := &reportBox{}
	tool := newReportTool(box, "", nil, reportCode{}, "query_logs", "query_traces")
	raw := strings.Replace(goodReport, "最近 24 小时没有变更", "query_logs 在该时段没有任何日志", 1)
	_, err := tool.Call(context.Background(), "c1", allowAll, []byte(raw))
	var issues *toolkit.ParamIssuesError
	if !errors.As(err, &issues) || len(issues.Issues) != 1 {
		t.Fatalf("应退回一处：%v", err)
	}
	if got := issues.Issues[0]; got.Field != "ruledOut[0].basis" || got.Section != SectionRuledOut || got.Category != toolkit.IssueInvalidValue || got.Value != "query_logs" || !strings.Contains(got.Detail, "query_logs") {
		t.Errorf("退回的那一处：%+v", got)
	}
	if box.take() != nil {
		t.Fatal("不收")
	}
	if _, err := tool.Call(context.Background(), "c1", allowAll, []byte(goodReport)); err != nil {
		t.Fatalf("没有工具名的照收：%v", err)
	}
}
