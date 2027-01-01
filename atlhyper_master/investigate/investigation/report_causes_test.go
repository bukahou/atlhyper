package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
)

// reportWithCauses 一份只有原因两栏不同的报告
func reportWithCauses(direct, root, gap string) string {
	return fmt.Sprintf(`{"failureExtent": "none", "summary": "查链路的页面变慢", "causes": {"direct": %s, "root": %s, "gap": %q},
  "confirmed": [], "ruledOut": [], "open": [], "proposals": []}`, direct, root, gap)
}

func causeJSON(statement string, confidence float64) string {
	return fmt.Sprintf(`{"statement": %q, "entityKey": "", "confidence": %g}`, statement, confidence)
}

// submitCauses 交一份报告，收下时返回它
func submitCauses(t *testing.T, box *reportBox, raw string) *report {
	t.Helper()
	if _, err := newReportTool(box, "", nil, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(raw)); err != nil {
		t.Fatalf("应收下：%v", err)
	}
	return box.take()
}

// 查清了、只查清直接原因、都没查清、什么都说不出：都收得下，各自查清没有、只放得下一句时给哪一样、拼成的那段话
func TestReportCauses_AcceptedKinds(t *testing.T) {
	for name, c := range map[string]struct {
		direct, root, gap string
		conclusion, lead  string
		leadStatement     string
		combined          string
	}{
		"都查清了": {causeJSON("查询接口变慢。", 0.9), causeJSON("新版本去掉了索引", 0.8), "",
			model.InvestigationStateFound, model.CauseKindRoot, "新版本去掉了索引", "直接原因：查询接口变慢。根本原因：新版本去掉了索引。"},
		"只查清直接原因，根本原因说不出": {causeJSON("查询接口变慢", 0.9), causeJSON("", 0.2), "看不到存储自己的指标",
			model.InvestigationStatePartial, model.CauseKindDirect, "查询接口变慢", "直接原因：查询接口变慢。根本原因还不确定。还差：看不到存储自己的指标。"},
		"只查清直接原因，根本原因有猜测": {causeJSON("查询接口变慢", 0.9), causeJSON("存储慢", 0.4), "看不到存储自己的指标",
			model.InvestigationStatePartial, model.CauseKindDirect, "查询接口变慢", "直接原因：查询接口变慢。根本原因还不确定（最可能：存储慢）。还差：看不到存储自己的指标。"},
		"都没查清": {causeJSON("查询接口变慢", 0.5), causeJSON("存储慢", 0.3), "样本太少",
			model.InvestigationStateUnclear, model.CauseKindUnclear, "查询接口变慢", "直接原因还不确定（最可能：查询接口变慢）。根本原因还不确定（最可能：存储慢）。还差：样本太少。"},
		"什么都说不出": {causeJSON("", 0), causeJSON("", 0), "这段时间没有链路和日志",
			model.InvestigationStateUnclear, model.CauseKindUnclear, "", "直接原因还不确定。根本原因还不确定。还差：这段时间没有链路和日志。"},
	} {
		r := submitCauses(t, &reportBox{}, reportWithCauses(c.direct, c.root, c.gap))
		if got := r.Conclusion(true); got != c.conclusion {
			t.Errorf("%s：查清没有 %q，要 %q", name, got, c.conclusion)
		}
		if lead := r.Causes.Lead(); lead.Kind != c.lead || lead.Statement != c.leadStatement || lead.Gap != c.gap {
			t.Errorf("%s：只给一句时 %+v", name, lead)
		}
		if r.RootCause.Statement != c.combined {
			t.Errorf("%s：拼成的那段话\n%s\n要\n%s", name, r.RootCause.Statement, c.combined)
		}
		if r.Confidence != r.Causes.Root.Confidence {
			t.Errorf("%s：总的把握说的是根本原因：%v", name, r.Confidence)
		}
	}
}

// 不合格的逐处退回：查清了却没写、没查清却没说差什么、两样写成同一句、把握超出范围；都指得到哪一处、哪一栏
func TestReportCauses_Rejections(t *testing.T) {
	for name, c := range map[string]struct {
		raw                 string
		field, section, cat string
	}{
		"直接原因把握高却没写":  {reportWithCauses(causeJSON("", 0.9), causeJSON("存储慢", 0.8), ""), "causes.direct.statement", SectionDirectCause, toolkit.IssueEmpty},
		"根本原因把握高却没写":  {reportWithCauses(causeJSON("接口慢", 0.9), causeJSON(" ", 0.7), ""), "causes.root.statement", SectionRootCause, toolkit.IssueEmpty},
		"没查清却没说差什么":   {reportWithCauses(causeJSON("接口慢", 0.9), causeJSON("", 0.3), " "), "causes.gap", SectionCauseGap, toolkit.IssueEmpty},
		"根本原因照抄直接原因":  {reportWithCauses(causeJSON("接口慢", 0.9), causeJSON("接口慢 ", 0.8), ""), "causes.root.statement", SectionRootCause, toolkit.IssueInvalidValue},
		"把握超出范围":      {reportWithCauses(causeJSON("接口慢", 1.2), causeJSON("存储慢", 0.8), ""), "causes.direct.confidence", SectionDirectCause, toolkit.IssueOutOfRange},
		"没查清的猜测也限字数":  {reportWithCauses(causeJSON("接口慢", 0.9), causeJSON(strings.Repeat("长", maxStatement+1), 0.3), "差指标"), "causes.root.statement", SectionRootCause, toolkit.IssueTooLong},
		"差什么里写了工具名":   {reportWithCauses(causeJSON("接口慢", 0.9), causeJSON("", 0.3), "query_logs 没有结果"), "causes.gap", SectionCauseGap, toolkit.IssueInvalidValue},
		"没查清的猜测写了工具名": {reportWithCauses(causeJSON("接口慢", 0.9), causeJSON("query_logs 说存储慢", 0.3), "差指标"), "causes.root.statement", SectionRootCause, toolkit.IssueInvalidValue},
	} {
		box := &reportBox{}
		_, err := newReportTool(box, "", nil, reportCode{}, "query_logs").Call(context.Background(), "c1", allowAll, []byte(c.raw))
		issues := toolkit.Issues(err)
		if !errors.Is(err, toolkit.ErrInvalidParams) || len(issues) != 1 || issues[0].Field != c.field || issues[0].Section != c.section || issues[0].Category != c.cat {
			t.Errorf("%s：应退回 %s / %s / %s，得到 %+v（%v）", name, c.field, c.section, c.cat, issues, err)
		}
		if box.take() != nil {
			t.Errorf("%s：不该收下", name)
		}
	}
}

// 后端自己定的几项模型交不了：查清没有、拼好的那段话、总的把握
func TestReportCauses_BackendFieldsNotAccepted(t *testing.T) {
	good := reportWithCauses(causeJSON("接口慢", 0.9), causeJSON("存储慢", 0.8), "")
	for name, raw := range map[string]string{
		"查清没有":   strings.Replace(good, `"confidence": 0.8}`, `"confidence": 0.8, "clear": true}`, 1),
		"拼好的那段话": strings.Replace(good, `"confirmed"`, `"rootCause": {"statement": "x"}, "confirmed"`, 1),
		"总的把握":   strings.Replace(good, `"confirmed"`, `"confidence": 0.99, "confirmed"`, 1),
	} {
		if raw == good {
			t.Fatalf("%s：样例没改到", name)
		}
		if _, err := newReportTool(&reportBox{}, "", nil, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(raw)); !errors.Is(err, toolkit.ErrInvalidParams) {
			t.Errorf("%s由模型交：应退回，得到 %v", name, err)
		}
	}
}

// 存库的形态：两样各带查清没有；拼好的那段话与总的把握照旧在，只认它们的地方读得到
func TestReportCauses_Stored(t *testing.T) {
	r := submitCauses(t, &reportBox{}, reportWithCauses(`{"statement": "接口慢", "entityKey": "shop/service/checkout", "confidence": 0.9}`, causeJSON("", 0.4), "差存储的指标"))
	findings, _, err := storedReport(r)
	if err != nil {
		t.Fatal(err)
	}
	var f model.InvestigationFindings
	if err := json.Unmarshal([]byte(findings), &f); err != nil {
		t.Fatal(err)
	}
	if f.Causes == nil || !f.Causes.Direct.Clear || f.Causes.Root.Clear || f.Causes.Gap != "差存储的指标" {
		t.Errorf("存下的两样：%s", findings)
	}
	if f.Confidence != 0.4 || f.RootCause.EntityKey != "shop/service/checkout" || !strings.Contains(f.RootCause.Statement, "根本原因还不确定") {
		t.Errorf("存下的那段话：%s", findings)
	}
}

// 拼成的那段话按写作语言写；能选的语言都要有说法
func TestCombinedCause_WritingLanguages(t *testing.T) {
	c := model.InvestigationCauses{Direct: model.InvestigationCause{Statement: "A", Clear: true}, Root: model.InvestigationCause{Statement: "B"}, Gap: "C"}
	seen := map[string]bool{}
	for _, language := range wording.Languages() {
		lang := string(language)
		w, ok := causeWordsByLanguage[lang]
		if !ok || w.direct == "" || w.directUnclear == "" || w.root == "" || w.rootUnclear == "" || w.gap == "" || strings.Count(w.likely, "%s") != 1 {
			t.Errorf("%s 没有说法或缺一项：%+v", lang, w)
		}
		got := combinedCause(c, lang)
		if seen[got] {
			t.Errorf("%s 与别的语言写得一样：%s", lang, got)
		}
		seen[got] = true
	}
	if combinedCause(c, "") != combinedCause(c, prompts.DefaultWritingLanguage) {
		t.Error("没给语言时按默认的写")
	}
	box := &reportBox{lang: "ja"}
	r := submitCauses(t, box, reportWithCauses(causeJSON("照会が遅い", 0.9), causeJSON("", 0.2), "指標がない"))
	if want := "直接の原因：照会が遅い。根本原因はまだ不明。足りない情報：指標がない。"; r.RootCause.Statement != want {
		t.Errorf("日文报告：%s", r.RootCause.Statement)
	}
}

// 带进提示词的几处（再次调查、复盘起草、受影响的一起看源头）：两样都写、各写各的把握，不重复说「根因」；以前只有一句的照旧
func TestCauseForModel(t *testing.T) {
	r := submitCauses(t, &reportBox{}, reportWithCauses(causeJSON("查询接口变慢", 0.9), causeJSON("存储慢", 0.4), "看不到存储自己的指标"))
	want := "直接原因：查询接口变慢。根本原因还不确定（最可能：存储慢）。还差：看不到存储自己的指标（把握：直接原因 90%，根本原因 40%）"
	if got := causeLineForModel(r.InvestigationFindings); got != want {
		t.Errorf("分两栏的：%s", got)
	}
	if got := findingsText(r.InvestigationFindings); strings.Count(got, "查询接口变慢") != 1 || strings.Contains(got, "根因") {
		t.Errorf("复盘起草的材料：%s", got)
	}
	old := model.InvestigationFindings{RootCause: model.InvestigationRoot{Statement: "内存上限 16Mi 不够"}, Confidence: 0.88}
	if got := causeLineForModel(old); got != "根因：内存上限 16Mi 不够（把握 88%）" {
		t.Errorf("以前只有一句的：%s", got)
	}
}

// 自动执行与沿用上一份结论的门槛（对根因的把握）看的是根本原因：直接原因再确定，根本原因没到门槛也不算有把握
func TestReportCauses_WellFoundedLooksAtRoot(t *testing.T) {
	point := `"confirmed": [{"statement": "内存超限", "basis": "重启 3 次", "key": "oom-kill"}]`
	for name, c := range map[string]struct {
		direct, root float64
		gap          string
		want         bool
	}{
		"直接原因很确定、根本原因不确定": {0.95, 0.5, "差内存曲线", false},
		"根本原因查清了但没到门槛":    {0.95, 0.75, "", false},
		"根本原因到了门槛":        {0.9, 0.85, "", true},
	} {
		raw := strings.Replace(reportWithCauses(causeJSON("内存超限被终止", c.direct), causeJSON("上限太小", c.root), c.gap), `"confirmed": []`, point, 1)
		if got := submitCauses(t, &reportBox{}, raw).WellFounded(); got != c.want {
			t.Errorf("%s：%v，要 %v", name, got, c.want)
		}
	}
}
