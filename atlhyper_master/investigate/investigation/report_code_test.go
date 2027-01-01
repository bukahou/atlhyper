package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/shared/model"
)

const codeSHA = "3333333333333333333333333333333333333333"

// codeHost 一个提交下两个文件（api.go 300 行）
type codeHost struct{ codehost.CodeHost }

func (codeHost) Tree(_ context.Context, _, sha string) (*codehost.Tree, error) {
	return &codehost.Tree{SHA: sha, Paths: []string{"internal/checkout/api.go", "internal/checkout/db.go"}}, nil
}

func (codeHost) ReadFile(_ context.Context, _, path, _ string) (*codehost.File, error) {
	if path == "internal/checkout/api.go" {
		return &codehost.File{Path: path, Content: strings.Repeat("x\n", 300)}, nil
	}
	return nil, codehost.ErrNotFound
}

func seenWith(refs ...[2]string) *aitools.SeenCode {
	s := aitools.SeenCodeIn(toolkit.NewRun())
	for _, r := range refs {
		s.Add(r[0], r[1])
	}
	return s
}

// codeColumnsJSON 交代码两栏的参数
func codeColumnsJSON(locations, fixes string) string {
	return `{"codeLocations": [` + locations + `], "codeFixes": [` + fixes + `]}`
}

const goodLocation = `{"repo": "Example-Org/Example-Repo", "revision": "", "path": "internal/checkout/api.go", "startLine": 180, "endLine": 190, "role": "error_site", "statement": "这里没判空", "basis": "调用栈第 0 帧"}`
const goodFix = `{"key": "nil-check", "repo": "example-org/example-repo", "path": "internal/checkout/api.go", "startLine": 188, "endLine": 188, "title": "先判空", "rationale": "空购物车时会走到这里", "suggestion": "if cart == nil {\n\treturn ErrEmptyCart\n}"}`

func knownCode() reportCode {
	return reportCode{seen: seenWith([2]string{"example-org/example-repo", codeSHA}), host: codeHost{}}
}

// findingsKeys 存进 ai_reports.findings 的 JSON：顶层有哪些键
func findingsKeys(t *testing.T, r *report) map[string]json.RawMessage {
	t.Helper()
	findings, _, err := storedReport(r)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(findings), &keys); err != nil {
		t.Fatal(err)
	}
	return keys
}

// 代码两栏合格时收下：仓库写法、提交号、链接由后端补；交报告时并进报告，新旧判断由后端存（模型交的不用）
func TestCodeFindings_AcceptsAndFills(t *testing.T) {
	origin := &model.InvestigationCodeOrigin{Fingerprint: "0123456789abcdef", Origin: model.CodeOrigin{Verdict: "introduced", Reasons: []string{}}}
	code := knownCode()
	code.origin = origin
	box := &reportBox{}
	// 交报告的参数里没有新旧判断与代码两栏：写了按结构不合退回
	withOrigin := strings.Replace(goodReport, `"open": []`, `"open": [], "codeOrigin": {"fingerprint": "ffffffffffffffff", "origin": {"verdict": "preexisting"}}`, 1)
	withCode := strings.Replace(goodReport, `"open": []`, `"open": [], "codeLocations": [`+goodLocation+`], "codeFixes": []`, 1)
	for name, raw := range map[string]string{"新旧判断": withOrigin, "代码两栏": withCode} {
		if _, err := newReportTool(box, "", nil, code).Call(context.Background(), "c1", allowAll, []byte(raw)); !errors.Is(err, toolkit.ErrInvalidParams) {
			t.Errorf("交报告时写了%s：%v", name, err)
		}
	}
	out, err := newCodeFindingsTool(box, code).Call(context.Background(), "c1", allowAll, []byte(codeColumnsJSON(goodLocation, goodFix)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "代码位置 1 处、修改建议 1 条") {
		t.Errorf("回执：%s", out)
	}
	if box.take() != nil {
		t.Fatal("只交代码两栏不算交报告")
	}
	if _, err := newReportTool(box, "", nil, code).Call(context.Background(), "c1", allowAll, []byte(goodReport)); err != nil {
		t.Fatal(err)
	}
	r := box.take()
	l, f := r.CodeLocations[0], r.CodeFixes[0]
	if l.Repo != "example-org/example-repo" || l.Revision != codeSHA || !strings.HasSuffix(l.URL, "/blob/"+codeSHA+"/internal/checkout/api.go#L180-L190") {
		t.Errorf("位置：%+v", l)
	}
	if f.Revision != codeSHA || !strings.HasSuffix(f.URL, "#L188") || f.Suggestion == "" {
		t.Errorf("建议：%+v", f)
	}
	if r.CodeOrigin == nil || r.CodeOrigin.Fingerprint != "0123456789abcdef" || r.CodeOrigin.Origin.Verdict != "introduced" {
		t.Errorf("新旧判断由后端存：%+v", r.CodeOrigin)
	}
	// 位置的 revision、建议的写法可以不给（这个工具不开 strict）
	optional := codeColumnsJSON(strings.Replace(goodLocation, `"revision": "", `, "", 1), strings.Replace(goodFix, `, "suggestion": "if cart == nil {\n\treturn ErrEmptyCart\n}"`, "", 1))
	if _, err := newCodeFindingsTool(&reportBox{}, code).Call(context.Background(), "c1", allowAll, []byte(optional)); err != nil {
		t.Errorf("不给 revision 与写法：%v", err)
	}
}

// 每一种不合格各退回一处，说在哪一栏、哪里不合格；退回的不收下
func TestCodeFindings_Rejections(t *testing.T) {
	many := strings.TrimSuffix(strings.Repeat(goodLocation+",", maxCodeLocations+1), ",")
	manyFixes := strings.TrimSuffix(strings.Repeat(goodFix+",", maxCodeFixes+1), ",")
	longSuggestion := strings.Replace(goodFix, `if cart == nil {\n\treturn ErrEmptyCart\n}`, strings.Repeat(`x\n`, maxSuggestionLines+1), 1)
	for name, c := range map[string]struct {
		locs, fixes         string
		field, section, cat string
	}{
		"不认得的仓库":   {strings.Replace(goodLocation, "Example-Org/Example-Repo", "example-org/other", 1), "", "codeLocations[0].repo", SectionCodeLocs, toolkit.IssueInvalidValue},
		"不认得的提交":   {strings.Replace(goodLocation, `"revision": ""`, `"revision": "9999999"`, 1), "", "codeLocations[0].revision", SectionCodeLocs, toolkit.IssueInvalidValue},
		"那个提交里没有":  {strings.Replace(goodLocation, "internal/checkout/api.go", "internal/gone.go", 1), "", "codeLocations[0].path", SectionCodeLocs, toolkit.IssueInvalidValue},
		"超出文件的行":   {strings.Replace(goodLocation, `"endLine": 190`, `"endLine": 301`, 1), "", "codeLocations[0].endLine", SectionCodeLocs, toolkit.IssueOutOfRange},
		"跨太多行":     {strings.Replace(strings.Replace(goodLocation, `"startLine": 180`, `"startLine": 1`, 1), `"endLine": 190`, `"endLine": 250`, 1), "", "codeLocations[0].startLine", SectionCodeLocs, toolkit.IssueOutOfRange},
		"行段倒了":     {strings.Replace(goodLocation, `"startLine": 180`, `"startLine": 191`, 1), "", "codeLocations[0].startLine", SectionCodeLocs, toolkit.IssueOutOfRange},
		"角色不对":     {strings.Replace(goodLocation, "error_site", "culprit", 1), "", "codeLocations[0].role", SectionCodeLocs, toolkit.IssueSchema},
		"位置太多":     {many, "", "codeLocations", SectionCodeLocs, toolkit.IssueTooMany},
		"建议太多":     {"", manyFixes, "codeFixes", SectionCodeFixes, toolkit.IssueTooMany},
		"说明写了工具名":  {strings.Replace(goodLocation, "调用栈第 0 帧", "submit_report 之前看到的", 1), "", "codeLocations[0].basis", SectionCodeLocs, toolkit.IssueInvalidValue},
		"说明写了本工具名": {strings.Replace(goodLocation, "调用栈第 0 帧", "submit_code_findings 交的", 1), "", "codeLocations[0].basis", SectionCodeLocs, toolkit.IssueInvalidValue},
		"路径走出仓库":   {strings.Replace(goodLocation, "internal/checkout/api.go", "../etc/passwd", 1), "", "codeLocations[0].path", SectionCodeLocs, toolkit.IssueInvalidValue},
		"建议的写法太长":  {"", longSuggestion, "codeFixes[0].suggestion", SectionCodeFixes, toolkit.IssueTooLong},
		"建议没有标识":   {"", strings.Replace(goodFix, `"key": "nil-check"`, `"key": ""`, 1), "codeFixes[0].key", SectionCodeFixes, toolkit.IssueEmpty},
		"建议的理由是空的": {"", strings.Replace(goodFix, "空购物车时会走到这里", "", 1), "codeFixes[0].rationale", SectionCodeFixes, toolkit.IssueEmpty},
	} {
		box := &reportBox{}
		_, err := newCodeFindingsTool(box, knownCode()).Call(context.Background(), "c1", allowAll, []byte(codeColumnsJSON(c.locs, c.fixes)))
		issues := toolkit.Issues(err)
		if !errors.Is(err, toolkit.ErrInvalidParams) || len(issues) == 0 || issues[0].Field != c.field || issues[0].Section != c.section || issues[0].Category != c.cat {
			t.Errorf("%s：应退回 %s / %s / %s，得到 %+v", name, c.section, c.field, c.cat, issues)
			continue
		}
		if box.code.CodeLocations != nil || box.code.CodeFixes != nil {
			t.Errorf("%s：不合格的两栏不该收下", name)
		}
	}
	// 这一次没有对到也没读过代码：写了位置就退回；阳性对照：两栏都是空的照收
	if _, err := newCodeFindingsTool(&reportBox{}, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(codeColumnsJSON(goodLocation, ""))); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("没读过代码却写了位置：%v", err)
	}
	if _, err := newCodeFindingsTool(&reportBox{}, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(codeColumnsJSON("", ""))); err != nil {
		t.Errorf("两栏都是空的：%v", err)
	}
}

// 结构不合（对象写成字符串、缺字段、类型不对、多出字段）：明确退回，说在哪一栏哪一处；⛔ 不悄悄丢掉、不落成零值
func TestCodeFindings_StructureRejections(t *testing.T) {
	asString := strings.ReplaceAll(goodLocation, `"`, `'`)
	for name, c := range map[string]struct {
		raw, field, section, detail string
	}{
		"位置写成了字符串": {`{"codeLocations": ["` + asString + `"], "codeFixes": []}`, "codeLocations[0]", SectionCodeLocs, "要是 object，交的是 string"},
		"整栏写成了字符串": {`{"codeLocations": "[` + asString + `]", "codeFixes": []}`, "codeLocations", SectionCodeLocs, "要是 array，交的是 string"},
		"建议写成了字符串": {`{"codeLocations": [], "codeFixes": ["先判空"]}`, "codeFixes[0]", SectionCodeFixes, "要是 object，交的是 string"},
		"整栏是 null": {`{"codeLocations": [], "codeFixes": null}`, "codeFixes", SectionCodeFixes, "要是 array，交的是 null"},
		"缺了一整栏":    {`{"codeLocations": [` + goodLocation + `]}`, "codeFixes", SectionCodeFixes, "缺这一项"},
		"位置缺了路径":   {codeColumnsJSON(strings.Replace(goodLocation, `"path": "internal/checkout/api.go", `, "", 1), ""), "codeLocations[0].path", SectionCodeLocs, "缺这一项"},
		"行号写成了字符串": {codeColumnsJSON(strings.Replace(goodLocation, `"startLine": 180`, `"startLine": "180"`, 1), ""), "codeLocations[0].startLine", SectionCodeLocs, "要是 integer，交的是 string"},
		"建议的行号是小数": {codeColumnsJSON("", strings.Replace(goodFix, `"endLine": 188`, `"endLine": 188.5`, 1)), "codeFixes[0].endLine", SectionCodeFixes, "要是 integer，交的是 number"},
		"位置带了链接":   {codeColumnsJSON(strings.Replace(goodLocation, `"revision": ""`, `"url": "https://example.com/x"`, 1), ""), "codeLocations[0].url", SectionCodeLocs, "不认识这一项"},
		"建议带了提交号":  {codeColumnsJSON("", strings.Replace(goodFix, `"key": "nil-check"`, `"key": "nil-check", "revision": "3333333"`, 1)), "codeFixes[0].revision", SectionCodeFixes, "不认识这一项"},
		"多出一栏":     {`{"codeLocations": [], "codeFixes": [], "codeOrigin": {}}`, "codeOrigin", SectionStructure, "不认识这一项"},
	} {
		box := &reportBox{}
		_, err := newCodeFindingsTool(box, knownCode()).Call(context.Background(), "c1", allowAll, []byte(c.raw))
		issues := toolkit.Issues(err)
		if !errors.Is(err, toolkit.ErrInvalidParams) || len(issues) != 1 {
			t.Errorf("%s：应退回一处，得到 %+v（%v）", name, issues, err)
			continue
		}
		is := issues[0]
		if is.Field != c.field || is.Section != c.section || is.Category != toolkit.IssueSchema || !strings.Contains(is.Detail, c.detail) {
			t.Errorf("%s：%+v", name, is)
		}
		if strings.Contains(is.Detail, "这里没判空") || strings.Contains(is.Value, "这里没判空") {
			t.Errorf("%s：退回的说明里带了交上来的正文：%+v", name, is)
		}
		if box.code.CodeLocations != nil || box.code.CodeFixes != nil {
			t.Errorf("%s：不合格的两栏不该收下", name)
		}
	}
}

// 先交代码两栏再交报告、只交报告、交报告之后再交两栏：存进 findings 的 JSON 里三栏各是什么
func TestCodeFindings_OrderWithReport(t *testing.T) {
	origin := &model.InvestigationCodeOrigin{Fingerprint: "0123456789abcdef", Origin: model.CodeOrigin{Verdict: "introduced", Reasons: []string{}}}
	code := knownCode()
	code.origin = origin
	submit := func(box *reportBox, tool string, raw string) {
		t.Helper()
		var err error
		if tool == ReportName {
			_, err = newReportTool(box, "", nil, code).Call(context.Background(), "c1", allowAll, []byte(raw))
		} else {
			_, err = newCodeFindingsTool(box, code).Call(context.Background(), "c1", allowAll, []byte(raw))
		}
		if err != nil {
			t.Fatalf("%s：%v", tool, err)
		}
	}

	// 先交两栏再交报告：三栏都在
	box := &reportBox{}
	submit(box, CodeFindingsToolName, codeColumnsJSON(goodLocation, goodFix))
	submit(box, ReportName, goodReport)
	keys := findingsKeys(t, box.take())
	if keys[fieldCodeLocations] == nil || keys[fieldCodeFixes] == nil || keys["codeOrigin"] == nil {
		t.Errorf("先交两栏再交报告：%v", keys)
	}

	// 只交报告：没有代码两栏的键（与以前的报告一样不画），新旧判断照旧由后端存
	box = &reportBox{}
	submit(box, ReportName, goodReport)
	keys = findingsKeys(t, box.take())
	if keys[fieldCodeLocations] != nil || keys[fieldCodeFixes] != nil || keys["codeOrigin"] == nil {
		t.Errorf("只交报告：%v", keys)
	}

	// 交报告之后再交两栏（循环里不会执行；直接调也不改已经收下的报告）
	box = &reportBox{}
	submit(box, ReportName, goodReport)
	submit(box, CodeFindingsToolName, codeColumnsJSON(goodLocation, goodFix))
	keys = findingsKeys(t, box.take())
	if keys[fieldCodeLocations] != nil || keys[fieldCodeFixes] != nil {
		t.Errorf("交报告之后再交两栏：%v", keys)
	}

	// 交了两次：后一次整个替换前一次；被退回的那次不动已收下的
	box = &reportBox{}
	submit(box, CodeFindingsToolName, codeColumnsJSON(goodLocation, goodFix))
	submit(box, CodeFindingsToolName, codeColumnsJSON(goodLocation, ""))
	if _, err := newCodeFindingsTool(box, code).Call(context.Background(), "c1", allowAll, []byte(codeColumnsJSON("", "\"先判空\""))); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Fatalf("第三次应退回：%v", err)
	}
	submit(box, ReportName, goodReport)
	r := box.take()
	if len(r.CodeLocations) != 1 || len(r.CodeFixes) != 0 {
		t.Errorf("以最后收下的为准：位置 %d 处、建议 %d 条", len(r.CodeLocations), len(r.CodeFixes))
	}
}

// 以前存的报告（没有三栏的 JSON）读出来不变：三栏为空、序列化回去也不多出键
func TestReportCode_OldReportUnchanged(t *testing.T) {
	old := `{"summary":"s","rootCause":{"statement":"r"},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.5}`
	var f model.InvestigationFindings
	if err := json.Unmarshal([]byte(old), &f); err != nil {
		t.Fatal(err)
	}
	if f.CodeLocations != nil || f.CodeFixes != nil || f.CodeOrigin != nil {
		t.Errorf("旧报告多出了三栏：%+v", f)
	}
	b, _ := json.Marshal(f)
	if string(b) != old {
		t.Errorf("旧报告读出来变了：%s", b)
	}
}

// 交代码两栏的 schema：两栏必给、只认数组；后端补的几项与新旧判断不给模型
func TestCodeFindings_SchemaHidesBackendFields(t *testing.T) {
	tool := newCodeFindingsTool(&reportBox{}, reportCode{})
	schema := string(tool.InputSchema())
	for _, hidden := range []string{"codeOrigin", `"url"`} {
		if strings.Contains(schema, hidden) {
			t.Errorf("schema 里有 %s", hidden)
		}
	}
	var root struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			Type  any `json:"type"`
			Items struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(tool.InputSchema(), &root); err != nil {
		t.Fatal(err)
	}
	if strings.Join(root.Required, ",") != "codeLocations,codeFixes" || root.Properties[fieldCodeLocations].Type != "array" || root.Properties[fieldCodeFixes].Type != "array" {
		t.Errorf("两栏：%+v", root)
	}
	if !strings.Contains(schema, "error_site") || root.Properties[fieldCodeFixes].Items.Properties["revision"] != nil {
		t.Errorf("角色枚举、建议的提交号：%s", schema)
	}
	if def := tool.Definition(); !strings.Contains(def.Description, ReportName) || def.Strict {
		t.Errorf("说明里点名交报告的工具、不开 strict：%+v", def)
	}
}

// codeScriptedAI 像真的模型一样：读过一段代码，先交代码两栏，再交报告
type codeScriptedAI struct {
	*mockAIService
	system string
	parts  []string
}

func (s *codeScriptedAI) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	s.system = req.System(func(string) bool { return true })
	for _, p := range req.ReportParts {
		s.parts = append(s.parts, p.Name())
	}
	aitools.SeenCodeIn(req.Run).Add("example-org/example-repo", codeSHA) // 读代码的工具记下的
	if _, err := req.ReportParts[0].Call(ctx, req.ClusterID, allowAll, []byte(codeColumnsJSON(goodLocation, goodFix))); err != nil {
		return nil, err
	}
	if _, err := req.Finish.Call(ctx, req.ClusterID, allowAll, []byte(goodReport)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

// 深度分析：交代码两栏的工具与交报告一起给，系统提示词点名它；先交的两栏随报告存进 findings
func TestRunAnalysis_CodeFindingsSavedWithReport(t *testing.T) {
	repo := &mockIncidentRepo{incident: makeTestIncident(), entities: makeTestEntities(), timeline: makeTestTimeline()}
	reports := &captureReportRepo{}
	svc := &codeScriptedAI{mockAIService: newMockAIService(`{}`)}
	e := NewEnricher(repo, reports, svc)
	if err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: TriggerManual}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(svc.parts, ",") != CodeFindingsToolName {
		t.Errorf("先交的部分：%v", svc.parts)
	}
	if !strings.Contains(svc.system, "用 "+CodeFindingsToolName+" 交，先交它再交报告") {
		t.Errorf("系统提示词要点名交代码两栏的工具：\n%s", svc.system)
	}
	if len(reports.saved) != 1 {
		t.Fatalf("存了 %d 份报告", len(reports.saved))
	}
	var f model.InvestigationFindings
	if err := json.Unmarshal([]byte(reports.saved[0].Findings), &f); err != nil {
		t.Fatal(err)
	}
	if len(f.CodeLocations) != 1 || f.CodeLocations[0].Revision != codeSHA || len(f.CodeFixes) != 1 || f.Summary == "" {
		t.Errorf("findings：%s", reports.saved[0].Findings)
	}
}

// 深度分析的系统提示词点名交代码两栏的工具（按清单），同一份清单两次渲染逐字相同；复盘不点名它（两栏写进正文）
func TestAnalysisPrompt_NamesCodeFindingsTool(t *testing.T) {
	offered := func(n string) bool { return n == CodeFindingsToolName || n == aitools.CodeReadFileToolName }
	sys := prompts.BuildAnalysisPrompt(ai.MaxToolCallsPerRound, ReportName, codeReading(true), offered)
	if sys != prompts.BuildAnalysisPrompt(ai.MaxToolCallsPerRound, ReportName, codeReading(true), offered) {
		t.Error("同一份清单两次渲染不同")
	}
	if !strings.Contains(sys, "用 "+CodeFindingsToolName+" 交，先交它再交报告") {
		t.Errorf("深度分析没点名交代码两栏的工具：\n%s", sys)
	}
	without := prompts.BuildAnalysisPrompt(ai.MaxToolCallsPerRound, ReportName, codeReading(true), func(n string) bool { return n == aitools.CodeReadFileToolName })
	if strings.Contains(without, CodeFindingsToolName) {
		t.Error("清单上没有时不点名")
	}
	pm := prompts.BuildPostmortemPrompt(model.MaxPostmortemItems, ai.MaxToolCallsPerRound, PostmortemToolName, codeReading(false), offered)
	if strings.Contains(pm, CodeFindingsToolName) || !strings.Contains(pm, "写进正文") {
		t.Errorf("复盘不点名交代码两栏的工具：\n%s", pm)
	}
}
