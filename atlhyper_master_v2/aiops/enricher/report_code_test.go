package enricher

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	aitools "AtlHyper/atlhyper_master_v2/ai/tools"
	"AtlHyper/atlhyper_master_v2/codehost"
	"AtlHyper/atlhyper_master_v2/model"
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

func reportWithCode(locations, fixes string) string {
	return strings.Replace(goodReport, `"confidence": 0.8`, `"confidence": 0.8, "codeLocations": [`+locations+`], "codeFixes": [`+fixes+`]`, 1)
}

const goodLocation = `{"repo": "Example-Org/Example-Repo", "revision": "", "path": "internal/checkout/api.go", "startLine": 180, "endLine": 190, "role": "error_site", "statement": "这里没判空", "basis": "调用栈第 0 帧"}`
const goodFix = `{"key": "nil-check", "repo": "example-org/example-repo", "path": "internal/checkout/api.go", "startLine": 188, "endLine": 188, "title": "先判空", "rationale": "空购物车时会走到这里", "suggestion": "if cart == nil {\n\treturn ErrEmptyCart\n}"}`

// 代码两栏合格时收下：仓库写法、提交号、链接由后端补；新旧判断由后端存（模型交的不用）
func TestReportCode_AcceptsAndFills(t *testing.T) {
	origin := &model.InvestigationCodeOrigin{Fingerprint: "0123456789abcdef", Origin: model.CodeOrigin{Verdict: "introduced", Reasons: []string{}}}
	code := reportCode{seen: seenWith([2]string{"example-org/example-repo", codeSHA}), host: codeHost{}, origin: origin}
	// 模型自己写新旧判断：schema 里没有这一栏，按结构不合退回
	withOrigin := strings.Replace(reportWithCode(goodLocation, goodFix), `"confidence": 0.8,`, `"confidence": 0.8, "codeOrigin": {"fingerprint": "ffffffffffffffff", "origin": {"verdict": "preexisting"}},`, 1)
	if _, err := newReportTool(&reportBox{}, "", nil, code).Call(context.Background(), "c1", allowAll, []byte(withOrigin)); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("模型交的新旧判断：%v", err)
	}
	box := &reportBox{}
	if _, err := newReportTool(box, "", nil, code).Call(context.Background(), "c1", allowAll, []byte(reportWithCode(goodLocation, goodFix))); err != nil {
		t.Fatal(err)
	}
	r := box.take()
	l, f := r.CodeLocations[0], r.CodeFixes[0]
	if l.Repo != "example-org/example-repo" || l.Revision != codeSHA || !strings.HasSuffix(l.URL, "/blob/"+codeSHA+"/internal/checkout/api.go#L180-L190") {
		t.Errorf("位置：%+v", l)
	}
	if f.Revision != codeSHA || !strings.HasSuffix(f.URL, "#L188") {
		t.Errorf("建议：%+v", f)
	}
	if r.CodeOrigin == nil || r.CodeOrigin.Fingerprint != "0123456789abcdef" || r.CodeOrigin.Origin.Verdict != "introduced" {
		t.Errorf("新旧判断由后端存：%+v", r.CodeOrigin)
	}
}

// 每一种不合格各退回一处，说在哪一栏、哪里不合格
func TestReportCode_Rejections(t *testing.T) {
	code := reportCode{seen: seenWith([2]string{"example-org/example-repo", codeSHA}), host: codeHost{}}
	many := strings.TrimSuffix(strings.Repeat(goodLocation+",", maxCodeLocations+1), ",")
	longSuggestion := strings.Replace(goodFix, `if cart == nil {\n\treturn ErrEmptyCart\n}`, strings.Repeat(`x\n`, maxSuggestionLines+1), 1)
	for name, c := range map[string]struct {
		locs, fixes string
		field, cat  string
	}{
		"不认得的仓库":   {strings.Replace(goodLocation, "Example-Org/Example-Repo", "example-org/other", 1), "", "codeLocations[0].repo", toolkit.IssueInvalidValue},
		"不认得的提交":   {strings.Replace(goodLocation, `"revision": ""`, `"revision": "9999999"`, 1), "", "codeLocations[0].revision", toolkit.IssueInvalidValue},
		"那个提交里没有":  {strings.Replace(goodLocation, "internal/checkout/api.go", "internal/gone.go", 1), "", "codeLocations[0].path", toolkit.IssueInvalidValue},
		"超出文件的行":   {strings.Replace(goodLocation, `"endLine": 190`, `"endLine": 301`, 1), "", "codeLocations[0].endLine", toolkit.IssueOutOfRange},
		"跨太多行":     {strings.Replace(strings.Replace(goodLocation, `"startLine": 180`, `"startLine": 1`, 1), `"endLine": 190`, `"endLine": 250`, 1), "", "codeLocations[0].startLine", toolkit.IssueOutOfRange},
		"行段倒了":     {strings.Replace(goodLocation, `"startLine": 180`, `"startLine": 191`, 1), "", "codeLocations[0].startLine", toolkit.IssueOutOfRange},
		"角色不对":     {strings.Replace(goodLocation, "error_site", "culprit", 1), "", "", toolkit.IssueSchema}, // 枚举由 schema 先拦
		"位置太多":     {many, "", "codeLocations", toolkit.IssueTooMany},
		"说明写了工具名":  {strings.Replace(goodLocation, "调用栈第 0 帧", "submit_report 之前看到的", 1), "", "codeLocations[0].basis", toolkit.IssueInvalidValue},
		"路径走出仓库":   {strings.Replace(goodLocation, "internal/checkout/api.go", "../etc/passwd", 1), "", "codeLocations[0].path", toolkit.IssueInvalidValue},
		"建议的写法太长":  {"", longSuggestion, "codeFixes[0].suggestion", toolkit.IssueTooLong},
		"建议没有标识":   {"", strings.Replace(goodFix, `"key": "nil-check"`, `"key": ""`, 1), "codeFixes[0].key", toolkit.IssueEmpty},
		"建议的理由是空的": {"", strings.Replace(goodFix, "空购物车时会走到这里", "", 1), "codeFixes[0].rationale", toolkit.IssueEmpty},
	} {
		box := &reportBox{}
		_, err := newReportTool(box, "", nil, code).Call(context.Background(), "c1", allowAll, []byte(reportWithCode(c.locs, c.fixes)))
		issues := toolkit.Issues(err)
		if !errors.Is(err, toolkit.ErrInvalidParams) || len(issues) == 0 || issues[0].Field != c.field || issues[0].Category != c.cat {
			t.Errorf("%s：应退回 %s / %s，得到 %+v", name, c.field, c.cat, issues)
			continue
		}
		if box.take() != nil {
			t.Errorf("%s：不合格的报告不该收下", name)
		}
	}
	// 这一次没有对到也没读过代码：写了位置就退回；阳性对照：不写两栏照收
	if _, err := newReportTool(&reportBox{}, "", nil, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(reportWithCode(goodLocation, ""))); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("没读过代码却写了位置：%v", err)
	}
	if _, err := newReportTool(&reportBox{}, "", nil, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(goodReport)); err != nil {
		t.Errorf("不写两栏：%v", err)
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

// 交报告的 schema：后端补的几项与新旧判断不给模型
func TestReportCode_SchemaHidesBackendFields(t *testing.T) {
	schema := string(newReportTool(&reportBox{}, "", nil, reportCode{}).InputSchema())
	for _, hidden := range []string{"codeOrigin", `"url"`} {
		if strings.Contains(schema, hidden) {
			t.Errorf("schema 里有 %s", hidden)
		}
	}
	if !strings.Contains(schema, "codeLocations") || !strings.Contains(schema, "error_site") {
		t.Error("schema 里没有代码位置一栏")
	}
}
