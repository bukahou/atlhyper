package investigation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/shared/model"
)

// CodeFindingsToolName 交代码两栏的工具：只在深度分析里与交报告一起给（不进注册表、不经 MCP），不开 strict
const CodeFindingsToolName = "submit_code_findings"

// 报告里的代码两栏（栏名即字段名；退回时按它说哪一栏不合格）与上限（写进字段说明给模型看，交上来后逐处检查）
const (
	fieldCodeLocations = "codeLocations"
	fieldCodeFixes     = "codeFixes"
	maxCodeLocations   = 8
	maxCodeFixes       = 5
	maxCodeSpan        = 200 // 一处位置最多跨几行
	maxSuggestionLines = 40  // 建议的写法最多几行
	maxSuggestionRunes = 4000
	// reportCodeCalls 核对代码位置时最多调几次代码托管（目录树与文件大多已在缓存里）
	reportCodeCalls = 30
)

// reportCode 交报告时核对代码两栏要的：这一次调查认得的仓库与提交、代码托管（nil = 不核对路径与行）、后端定位的新旧判断
type reportCode struct {
	seen   *aitools.SeenCode
	host   codehost.CodeHost
	origin *model.InvestigationCodeOrigin
}

// resolvedRef 一处位置核对后用的仓库与完整提交号
type resolvedRef struct{ repo, sha string }

// checkCode 两栏逐处检查：仓库与提交认不认得、路径在不在那个提交里、行号在不在文件里、角色、条数、长度、正文不出现工具名；
// 通过的补上完整提交号与链接（模型交的 url、revision 不用）。代码托管出错时不据此退回（核对不了 ≠ 不合格）
func (c reportCode) checkCode(ctx context.Context, r *model.InvestigationCodeColumns, text func(section, field, v string, n int), add func(section, field, cat, detail, value string)) {
	if len(r.CodeLocations) > maxCodeLocations {
		add(fieldCodeLocations, fieldCodeLocations, toolkit.IssueTooMany, fmt.Sprintf("最多 %d 处（有 %d 处），挑最要紧的", maxCodeLocations, len(r.CodeLocations)), strconv.Itoa(len(r.CodeLocations)))
	}
	if len(r.CodeFixes) > maxCodeFixes {
		add(fieldCodeFixes, fieldCodeFixes, toolkit.IssueTooMany, fmt.Sprintf("最多 %d 条（有 %d 条）", maxCodeFixes, len(r.CodeFixes)), strconv.Itoa(len(r.CodeFixes)))
	}
	ctx = codehost.WithCallBudget(ctx, reportCodeCalls)
	for i := range r.CodeLocations {
		l := &r.CodeLocations[i]
		at := fmt.Sprintf("%s[%d]", fieldCodeLocations, i)
		l.URL = ""
		if !slices.Contains(model.CodeLocationRoles, l.Role) {
			add(fieldCodeLocations, at+".role", toolkit.IssueInvalidValue, "要是 "+strings.Join(model.CodeLocationRoles, " / ")+" 之一", toolkit.ClipValue(l.Role))
		}
		text(fieldCodeLocations, at+".statement", l.Statement, maxStatement)
		text(fieldCodeLocations, at+".basis", l.Basis, maxBasis)
		if ref, ok := c.place(ctx, fieldCodeLocations, at, l.Repo, l.Revision, l.Path, l.StartLine, l.EndLine, add); ok {
			l.Repo, l.Revision, l.URL = ref.repo, ref.sha, codelocate.BlobURL(ref.repo, ref.sha, l.Path, l.StartLine, l.EndLine)
		}
	}
	for i := range r.CodeFixes {
		f := &r.CodeFixes[i]
		at := fmt.Sprintf("%s[%d]", fieldCodeFixes, i)
		f.URL, f.Revision = "", ""
		text(fieldCodeFixes, at+".title", f.Title, maxStatement)
		text(fieldCodeFixes, at+".rationale", f.Rationale, maxBasis)
		if key := strings.TrimSpace(f.Key); key == "" || utf8.RuneCountInString(key) > maxPointKey {
			add(fieldCodeFixes, at+".key", toolkit.IssueEmpty, fmt.Sprintf("要给一个不超过 %d 个字符的短标识", maxPointKey), "")
		}
		switch lines := strings.Count(strings.TrimRight(f.Suggestion, "\n"), "\n") + 1; {
		case f.Suggestion == "":
		case lines > maxSuggestionLines:
			add(fieldCodeFixes, at+".suggestion", toolkit.IssueTooLong, fmt.Sprintf("建议的写法最多 %d 行（有 %d 行）：只写要改的那几行", maxSuggestionLines, lines), "")
		case utf8.RuneCountInString(f.Suggestion) > maxSuggestionRunes:
			add(fieldCodeFixes, at+".suggestion", toolkit.IssueTooLong, fmt.Sprintf("建议的写法超过 %d 个字符", maxSuggestionRunes), "")
		}
		if ref, ok := c.place(ctx, fieldCodeFixes, at, f.Repo, "", f.Path, f.StartLine, f.EndLine, add); ok {
			f.Repo, f.Revision, f.URL = ref.repo, ref.sha, codelocate.BlobURL(ref.repo, ref.sha, f.Path, f.StartLine, f.EndLine)
		}
	}
}

// place 一处位置：仓库认不认得、用哪个提交、路径在不在、行号在不在文件里；不合格时 add 并返回 ok = false
func (c reportCode) place(ctx context.Context, section, at, repo, revision, path string, from, to int, add func(section, field, cat, detail, value string)) (resolvedRef, bool) {
	if c.seen == nil {
		add(section, at+".repo", toolkit.IssueInvalidValue, "这一次调查没有对到也没有读过任何代码：没有代码位置时不交代码两栏", toolkit.ClipValue(repo))
		return resolvedRef{}, false
	}
	name, commits, known := c.seen.Repo(repo)
	if !known {
		add(section, at+".repo", toolkit.IssueInvalidValue, "不是这起事件里服务的代码来源、也不是这一次调查读过的仓库：只能写上下文给的或读过的仓库", toolkit.ClipValue(repo))
		return resolvedRef{}, false
	}
	sha := ""
	switch {
	case revision != "":
		for _, s := range commits {
			if strings.HasPrefix(s, strings.ToLower(revision)) {
				sha = s
				break
			}
		}
		if sha == "" {
			add(section, at+".revision", toolkit.IssueInvalidValue, "不是这一次调查对到或读过的提交：不给 revision 时按上下文里的或读过的那个", toolkit.ClipValue(revision))
			return resolvedRef{}, false
		}
	case len(commits) > 0:
		sha = commits[0] // 上下文里后端定位用的在前
	default:
		add(section, at+".revision", toolkit.IssueInvalidValue, "这个仓库这一次没有读过哪个提交：先读那几行再写位置", "")
		return resolvedRef{}, false
	}
	clean, err := codehost.CleanPath(path, false)
	if err != nil {
		add(section, at+".path", toolkit.IssueInvalidValue, "路径不合格（仓库里的相对路径，不含 . / .. / 空段）", toolkit.ClipValue(path))
		return resolvedRef{}, false
	}
	if from < 1 || to < from || to-from+1 > maxCodeSpan {
		add(section, at+".startLine", toolkit.IssueOutOfRange, fmt.Sprintf("行号要从 1 起、endLine 不小于 startLine、一处最多 %d 行", maxCodeSpan), fmt.Sprintf("%d-%d", from, to))
		return resolvedRef{}, false
	}
	ref := resolvedRef{repo: name, sha: sha}
	if c.host == nil {
		return ref, true
	}
	if tree, err := c.host.Tree(ctx, name, sha); err == nil && !tree.Truncated && !slices.Contains(tree.Paths, clean) {
		add(section, at+".path", toolkit.IssueInvalidValue, fmt.Sprintf("提交 %s 里没有这个文件", sha[:7]), toolkit.ClipValue(clean))
		return resolvedRef{}, false
	}
	f, err := c.host.ReadFile(ctx, name, clean, sha)
	switch {
	case errors.Is(err, codehost.ErrNotFound):
		add(section, at+".path", toolkit.IssueInvalidValue, fmt.Sprintf("提交 %s 里没有这个文件", sha[:7]), toolkit.ClipValue(clean))
		return resolvedRef{}, false
	case err != nil:
		return ref, true // 核对不了（限流、出错）：照收
	}
	if lines := lineCount(f.Content); to > lines {
		add(section, at+".endLine", toolkit.IssueOutOfRange, fmt.Sprintf("这个文件只有 %d 行", lines), strconv.Itoa(to))
		return resolvedRef{}, false
	}
	return ref, true
}

func lineCount(content string) int {
	n := strings.Count(content, "\n")
	if content != "" && !strings.HasSuffix(content, "\n") {
		n++
	}
	return n
}

// refineCodeColumns 交代码两栏的 schema：两栏都要给（没有就交空数组、只认数组），说明与上限；后端补的几项（url、建议的 revision）不给模型。
// 这个工具不开 strict：可不填的项（位置的 revision、建议的 suggestion）照结构体可以不给
func refineCodeColumns(s *jsonschema.Schema) {
	s.Required = []string{fieldCodeLocations, fieldCodeFixes}
	locs := s.Properties[fieldCodeLocations]
	arrayOnly(locs)
	locs.Description += fmt.Sprintf("（最多 %d 处；没有就交空数组）", maxCodeLocations)
	delete(locs.Items.Properties, "url")
	roles := make([]any, len(model.CodeLocationRoles))
	for i, r := range model.CodeLocationRoles {
		roles[i] = r
	}
	locs.Items.Properties["role"].Enum = roles
	locs.Items.Properties["role"].Description += "：error_site = 出错的地方，caller = 调用方，cause = 真正的原因所在，config = 配置"
	locs.Items.Properties["endLine"].Description += fmt.Sprintf("（一处最多 %d 行）", maxCodeSpan)
	describeTextLimit(locs.Items, "statement", maxStatement)
	describeTextLimit(locs.Items, "basis", maxBasis)
	fixes := s.Properties[fieldCodeFixes]
	arrayOnly(fixes)
	fixes.Description += fmt.Sprintf("（最多 %d 条；没有就交空数组）", maxCodeFixes)
	delete(fixes.Items.Properties, "url")
	delete(fixes.Items.Properties, "revision")
	describeTextLimit(fixes.Items, "key", maxPointKey)
	describeTextLimit(fixes.Items, "title", maxStatement)
	describeTextLimit(fixes.Items, "rationale", maxBasis)
	fixes.Items.Properties["suggestion"].Description += fmt.Sprintf("（最多 %d 行；是建议，没编译也没测试）", maxSuggestionLines)
}

// arrayOnly 数组参数只认数组（Go 的切片推出来是「数组或 null」）
func arrayOnly(s *jsonschema.Schema) {
	s.Types, s.Type = nil, "array"
}

// codeSection 交代码两栏的参数里顶层字段属于哪一栏（结构不合时按它说是哪一栏）
func codeSection(field string) string {
	switch field {
	case fieldCodeLocations:
		return SectionCodeLocs
	case fieldCodeFixes:
		return SectionCodeFixes
	}
	return SectionStructure
}

// newCodeFindingsTool 只给这一次深度分析用的交代码两栏工具：逐处核对（与交报告同一套写法），收下的放进 box，交报告时并进报告。
// 结构不合（对象写成字符串、缺字段、类型不对）时按栏与位置逐处退回；toolNames 同交报告（正文里出现就退回）
func newCodeFindingsTool(box *reportBox, code reportCode, toolNames ...string) *toolkit.Tool {
	names := append(slices.Clone(toolNames), ReportName, CodeFindingsToolName)
	return toolkit.MustDefine(toolkit.Spec[model.InvestigationCodeColumns]{
		Name: CodeFindingsToolName,
		Description: "判断是应用自身的问题、对到了代码时，用它交出错的代码位置与代码修改建议；不是应用自身的问题、没有代码位置时不调用。" +
			"仓库、提交、路径与行号只能写这一次上下文给的或读过的；各字段的字数、条数上限写在字段说明里，不合格的逐处退回，改了再交。" +
			"再交一次会整个替换上一次收下的；被退回时上一次收下的不变。只能交报告的那几轮里不再执行，要在那之前交。",
		Mentions:    []toolkit.Mention{{Tools: []string{ReportName}, Text: "收下的两栏在用 %s 交报告时并进报告：先交这两栏再交报告，交报告之后再调用不会执行。"}},
		Permission:  toolkit.PermNone,
		Sensitivity: toolkit.S0Shape, // 方向是模型 → 服务端，不读数据（读代码托管只为核对位置）
		SectionOf:   codeSection,
		Refine:      refineCodeColumns,
		Handler: func(ctx context.Context, _ string, cols model.InvestigationCodeColumns) (string, error) {
			issues := &issueList{toolNames: names}
			code.checkCode(ctx, &cols, issues.text, issues.add)
			if err := issues.err(); err != nil {
				return "", err // 逐处说清哪里不合格（⛔ 不悄悄丢掉）
			}
			box.keepCode(cols)
			return fmt.Sprintf("代码两栏已收下（代码位置 %d 处、修改建议 %d 条），交报告时并进报告。", len(cols.CodeLocations), len(cols.CodeFixes)), nil
		},
	})
}

// reportCodeFor 一次深度分析：建这一次的 Run（读代码的工具与交报告共用），先记下上下文里后端定位用的仓库与提交
func (e *Enricher) reportCodeFor(ev *incidentEvidence) (*toolkit.Run, reportCode) {
	run := toolkit.NewRun()
	seen := aitools.SeenCodeIn(run)
	for _, ref := range ev.code.seen() {
		seen.Add(ref[0], ref[1])
	}
	c := reportCode{seen: seen, origin: ev.code.primaryOrigin()}
	if e.code != nil {
		c.host = e.code.host
	}
	return run, c
}
