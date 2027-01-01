package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

const codeTestSHA = "3333333333333333333333333333333333333333"

// fakeCode 假的代码托管：一个公开仓库、一个私有仓库；记下每种调用的次数
type fakeCode struct {
	codehost.CodeHost
	files map[string]string
	calls map[string]int
}

func (f *fakeCode) hit(op string) {
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[op]++
}

func (f *fakeCode) IsPrivateRepo(_ context.Context, repo string) (bool, error) {
	return repo == "example-org/private", nil
}

func (f *fakeCode) ResolveCommit(_ context.Context, _, ref string) (string, error) {
	f.hit("resolve")
	return codeTestSHA, nil
}

func (f *fakeCode) ReadFile(_ context.Context, _, path, _ string) (*codehost.File, error) {
	f.hit("file")
	if c, ok := f.files[path]; ok {
		return &codehost.File{Path: path, Content: c}, nil
	}
	return nil, codehost.ErrNotFound
}

func (f *fakeCode) Tree(_ context.Context, _, sha string) (*codehost.Tree, error) {
	f.hit("tree")
	return &codehost.Tree{SHA: sha, Paths: []string{"internal/checkout/api.go", "internal/checkout/xapi.go", "web/api.go"}}, nil
}

func (f *fakeCode) GetCommit(_ context.Context, _, sha string) (*codehost.CommitDetail, error) {
	f.hit("commit")
	return &codehost.CommitDetail{Commit: codehost.Commit{SHA: codeTestSHA, Message: "改结算"}, Files: []codehost.CommitFile{
		{Path: "internal/checkout/api.go", Status: "modified", Additions: 1, Deletions: 1, Patch: strings.Repeat("+a\n", 1500)},
		{Path: "deploy/.env", Status: "modified", Patch: "+PASSWORD=x"},
		{Path: "deploy/secret.yaml", Status: "modified", Patch: "+kind: Secret\n+data:\n+  token: c2VjcmV0\n"},
	}}, nil
}

func (f *fakeCode) Blame(_ context.Context, _, sha, path string) ([]codehost.BlameRange, error) {
	f.hit("blame")
	return []codehost.BlameRange{{StartLine: 1, EndLine: 9, Commit: codehost.Commit{SHA: sha, Message: "改 " + path}}}, nil
}

func (f *fakeCode) ListCommits(_ context.Context, _ string, q codehost.CommitQuery) ([]codehost.Commit, error) {
	f.hit("commits")
	return []codehost.Commit{{SHA: q.Ref, Message: "改 " + q.Path}}, nil
}

// fakeServiceErrors 按服务名给的错误：环境没说清 / 给错环境 / 没见过
var fakeServiceErrors = map[string]error{
	"multi": &codelocate.ServiceEnvError{Kind: codelocate.ErrEnvironmentRequired, Environments: []codelocate.ServiceEnvironment{{Environment: "dev", Revision: "3333333"}, {Environment: "prod", Revision: "1111111"}}},
	"other": &codelocate.ServiceEnvError{Kind: codelocate.ErrEnvironmentUnknown, Environments: []codelocate.ServiceEnvironment{{Environment: "dev", Revision: "3333333"}}},
	"nope":  codelocate.ErrServiceNotFound,
}

// fakeLocator 按服务认仓库与提交；shop/checkout 能读，shop/blocked 读不了
type fakeLocator struct{ resolved []codelocate.CodeTarget }

func (f *fakeLocator) Resolve(_ context.Context, t codelocate.CodeTarget) (codelocate.ResolvedCode, error) {
	f.resolved = append(f.resolved, t)
	if t.Service == "blocked" {
		return codelocate.ResolvedCode{}, codelocate.ErrCodeNotReadable
	}
	if err := fakeServiceErrors[t.Service]; err != nil {
		return codelocate.ResolvedCode{}, err
	}
	env := "dev"
	if t.Env != nil {
		env = *t.Env
	}
	return codelocate.ResolvedCode{Repo: "example-org/example-repo", SHA: codeTestSHA, Service: codelocate.ServiceID{Namespace: t.Namespace, Name: t.Service, Environment: env}}, nil
}

func (f *fakeLocator) LocateError(context.Context, codelocate.ErrorQuery) (*model.ErrorCodeView, error) {
	return &model.ErrorCodeView{Method: model.CodeMethodNone, Reasons: []string{model.CodeLocNoCodeSource},
		Origin: model.CodeOrigin{Verdict: "unknown", Reasons: []string{model.CodeLocNoCodeSource}}}, nil
}

func (f *fakeLocator) PathHistory(context.Context, codelocate.CodeTarget, string, int) (*codelocate.CodeRead[model.CodePathHistory], error) {
	return &codelocate.CodeRead[model.CodePathHistory]{}, nil
}

func codeRegistry(host codehost.CodeHost, loc CodeLocator) *toolkit.Registry {
	reg := toolkit.NewRegistry()
	reg.Register(codeTools(host, NewGitHubRepoScope(&fakeCode{}, nil), loc)...)
	return reg
}

func manyLines(n int, line string) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString(line + "\n")
	}
	return b.String()
}

// 读文件：按服务读 / 按仓库读只给一种；结果第一行写明读的是什么，步骤只记这一行；行数与字符有上限；私有仓库不在名单里不读
func TestCodeReadFile(t *testing.T) {
	host := &fakeCode{files: map[string]string{"internal/checkout/api.go": manyLines(1000, "x := 1"), "web/long.go": manyLines(50, strings.Repeat("长", 400))}}
	loc := &fakeLocator{}
	reg := codeRegistry(host, loc)
	ctx := context.Background()
	for _, params := range []string{`{"path":"internal/checkout/api.go"}`, `{"repo":"example-org/example-repo","namespace":"shop","service":"checkout","path":"a.go"}`} {
		if _, err := execTool(ctx, reg, "c1", allowAll, CodeReadFileToolName, params); !errors.Is(err, toolkit.ErrInvalidParams) {
			t.Errorf("%s：%v", params, err)
		}
	}
	if _, err := execTool(ctx, reg, "c1", allowAll, CodeReadFileToolName, `{"repo":"example-org/example-repo"}`); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("缺 path 不落成空路径去读：%v", err)
	}
	raw, err := execTool(ctx, reg, "c1", allowAll, CodeReadFileToolName, `{"namespace":"shop","service":"checkout","path":"internal/checkout/api.go","startLine":10}`)
	full, record, ok := toolkit.SplitRecord(raw)
	if err != nil || !ok {
		t.Fatalf("%v %q", err, raw)
	}
	if record != "仓库 example-org/example-repo @ 3333333（服务线上跑的提交，环境 dev）· internal/checkout/api.go · 第 10–409 行（共 1000 行）" || strings.Contains(record, "x := 1") {
		t.Errorf("记下的：%q", record)
	}
	if n := strings.Count(full, "\tx := 1"); n != codelocate.ReadMaxLines || !strings.Contains(full, "\n10\tx := 1") || !strings.Contains(full, "后面还有到第 1000 行") {
		t.Errorf("一次最多 %d 行：给了 %d 行", codelocate.ReadMaxLines, n)
	}
	if len(loc.resolved) != 1 || loc.resolved[0].Namespace != "shop" || loc.resolved[0].Service != "checkout" {
		t.Errorf("按服务读经定位到代码认仓库：%+v", loc.resolved)
	}
	raw, _ = execTool(ctx, reg, "c1", allowAll, CodeReadFileToolName, `{"repo":"example-org/example-repo","path":"web/long.go"}`)
	full, _, _ = toolkit.SplitRecord(raw)
	if n := len([]rune(full)); n > codelocate.ReadMaxRunes+500 || !strings.Contains(full, "接着读从 startLine=") || !strings.Contains(full, "仓库默认分支") {
		t.Errorf("一次最多 %d 个字符：%d", codelocate.ReadMaxRunes, n)
	}
	before := host.calls["file"]
	if _, err := execTool(ctx, reg, "c1", allowAll, CodeReadFileToolName, `{"repo":"example-org/private","path":"main.go"}`); err == nil || host.calls["file"] != before {
		t.Errorf("私有仓库不在名单里：%v", err)
	}
	if _, err := execTool(ctx, reg, "c1", allowAll, CodeReadFileToolName, `{"namespace":"shop","service":"blocked","path":"main.go"}`); !errors.Is(err, codelocate.ErrCodeNotReadable) {
		t.Errorf("这个服务的代码读不了：%v", err)
	}
	// 凭据类文件：处理函数也不读（经底座时用法表先拦下，见 TestCodeTools_CredentialFileWithheld）
	out, err := execTool(ctx, reg, "c1", allowAll, CodeReadFileToolName, `{"repo":"example-org/example-repo","path":"deploy/.env"}`)
	if err != nil || host.calls["file"] != before || !strings.Contains(out, "凭据类文件，不给内容") {
		t.Errorf("凭据类文件：%v %q", err, out)
	}
}

// 经底座：凭据类文件按用法表是凭据档，各通道都不执行
func TestCodeTools_CredentialFileWithheld(t *testing.T) {
	host := &fakeCode{files: map[string]string{}}
	b, err := toolbase.NewToolBase(codeRegistry(host, &fakeLocator{}), &auditRows{}, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := toolbase.Caller{Actor: toolbase.SystemActor(2), Channel: toolbase.ChannelAnalysis, Allow: allowAll, Run: toolkit.NewRun()}
	_, err = b.Invoke(context.Background(), c, toolbase.Call{Name: CodeReadFileToolName, Params: `{"repo":"example-org/example-repo","path":"deploy/.env"}`})
	if !errors.Is(err, toolbase.ErrWithheld) || host.calls["file"] != 0 {
		t.Errorf("%v %v", err, host.calls)
	}
}

// 一次调查里代码工具最多调用 30 次：第 31 次不执行，失败码 code_budget_exhausted、模型看得到为什么；下一次调查重新计
func TestCodeTools_InvestigationBudget(t *testing.T) {
	host := &fakeCode{}
	b, err := toolbase.NewToolBase(codeRegistry(host, &fakeLocator{}), &auditRows{}, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := toolbase.Caller{Actor: toolbase.SystemActor(2), Channel: toolbase.ChannelAnalysis, Allow: allowAll, Run: toolkit.NewRun()}
	call := toolbase.Call{Name: codeFindPathsToolName, Params: `{"repo":"example-org/example-repo","suffix":"api.go"}`}
	for i := 0; i < codelocate.InvestigationCodeTools; i++ {
		if _, err := b.Invoke(context.Background(), c, call); err != nil {
			t.Fatalf("第 %d 次：%v", i+1, err)
		}
	}
	trees := host.calls["tree"]
	_, err = b.Invoke(context.Background(), c, call)
	if !errors.Is(err, toolkit.ErrCodeBudgetExhausted) || toolbase.FailureCode(err) != toolbase.CodeCodeBudgetExhausted ||
		!strings.Contains(err.Error(), fmt.Sprint(codelocate.InvestigationCodeTools)) || host.calls["tree"] != trees {
		t.Errorf("第 31 次：%v", err)
	}
	c.Run = toolkit.NewRun()
	if _, err := b.Invoke(context.Background(), c, call); err != nil {
		t.Errorf("下一次调查重新计：%v", err)
	}
}

// 一次调查里对代码托管的实际请求最多 80 次（缓存命中不算）：用完后的工具调用按 code_budget_exhausted 回答
func TestCodeTools_HostBudget(t *testing.T) {
	inner := &fakeCode{}
	host := codehost.NewCachedCodeHost(inner)
	b, err := toolbase.NewToolBase(codeRegistry(host, &fakeLocator{}), &auditRows{}, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := toolbase.Caller{Actor: toolbase.SystemActor(2), Channel: toolbase.ChannelAnalysis, Allow: allowAll, Run: toolkit.NewRun()}
	var last error
	calls := 0
	for i := 0; i < codelocate.InvestigationCodeTools && last == nil; i++ {
		// 按仓库看修改历史：解析默认分支（分支名不缓存）+ 一个新文件的按行追溯 + 列它的提交 = 每次 3 次请求
		_, last = b.Invoke(context.Background(), c, toolbase.Call{Name: CodeHistoryToolName,
			Params: fmt.Sprintf(`{"repo":"example-org/example-repo","path":"f%d.go","startLine":1,"endLine":5}`, i)})
		calls++
	}
	if !errors.Is(last, toolkit.ErrCodeBudgetExhausted) || !strings.Contains(last.Error(), fmt.Sprint(codelocate.InvestigationGitHubCalls)) {
		t.Fatalf("用完 %d 次请求后：第 %d 次 %v", codelocate.InvestigationGitHubCalls, calls, last)
	}
	if got := inner.calls["resolve"] + inner.calls["blame"] + inner.calls["commits"]; got != codelocate.InvestigationGitHubCalls {
		t.Errorf("实际发出的请求 %d 次", got)
	}
}

// 读一个提交：改了哪些文件与改动；凭据类文件不给改动、Secret 清单的值替换、每个文件与合计都有上限
func TestReadCommit_FilesAndPatch(t *testing.T) {
	out, err := execTool(context.Background(), codeRegistry(&fakeCode{}, nil), "c1", allowAll, ReadCommitToolName, `{"repo":"example-org/example-repo","sha":"3333333"}`)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Files []commitFile `json:"files"`
	}
	if err := json.Unmarshal([]byte(out), &page); err != nil || len(page.Files) != 3 {
		t.Fatalf("%v %s", err, out)
	}
	if n := len([]rune(page.Files[0].Patch)); n > maxCommitPatchRunes+1 || page.Files[0].Additions != 1 {
		t.Errorf("每个文件的改动最多 %d 个字符：%d", maxCommitPatchRunes, n)
	}
	if page.Files[1].Withheld != "credential_file" || page.Files[1].Patch != "" {
		t.Errorf("凭据类文件：%+v", page.Files[1])
	}
	if strings.Contains(page.Files[2].Patch, "c2VjcmV0") {
		t.Errorf("Secret 清单的值：%q", page.Files[2].Patch)
	}
}

// 找路径：按整段路径名匹配（api.go 不匹配 xapi.go）；suffix 与 dir 只给一种
func TestCodeFindPaths(t *testing.T) {
	reg := codeRegistry(&fakeCode{}, nil)
	out, err := execTool(context.Background(), reg, "c1", allowAll, codeFindPathsToolName, `{"repo":"example-org/example-repo","suffix":"api.go"}`)
	if err != nil || !strings.Contains(out, `"internal/checkout/api.go"`) || !strings.Contains(out, `"web/api.go"`) || strings.Contains(out, "xapi.go") {
		t.Errorf("%v %s", err, out)
	}
	if _, err := execTool(context.Background(), reg, "c1", allowAll, codeFindPathsToolName, `{"repo":"example-org/example-repo"}`); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("都没给：%v", err)
	}
}

// 定位一种错误：指纹不合格不调；定位不到时把原因写成话
func TestCodeLocateError(t *testing.T) {
	reg := codeRegistry(&fakeCode{}, &fakeLocator{})
	if _, err := execTool(context.Background(), reg, "c1", allowAll, codeLocateErrorToolName, `{"fingerprint":"xyz"}`); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("指纹：%v", err)
	}
	out, err := execTool(context.Background(), reg, "c1", allowAll, codeLocateErrorToolName, `{"fingerprint":"0123456789abcdef"}`)
	if err != nil || !strings.Contains(out, "不知道这个服务的仓库") || strings.Contains(out, `"repo"`) {
		t.Errorf("%v %s", err, out)
	}
}

// serviceErrorSources 「代码来源」按服务名给同一套错误
type serviceErrorSources struct{}

func (serviceErrorSources) ServiceSources(_ context.Context, _, _, name string, _ *string) ([]model.ServiceCodeSource, error) {
	return nil, fakeServiceErrors[name]
}

// 能按服务问的每个读代码的工具：环境没说清、给错环境、没见过是三种不同的错误，写明有哪几个环境与线上的提交；
// 不给 environment 时按「没说」问（⛔ 不当成没报环境的那一个）
func TestCodeTools_ServiceEnvironmentErrors(t *testing.T) {
	host := &fakeCode{files: map[string]string{"internal/checkout/api.go": "package checkout\n"}}
	loc := &fakeLocator{}
	reg := codeRegistry(host, loc)
	reg.Register(codeSourceTool(serviceErrorSources{}))
	params := map[string]string{
		codeSourceToolName:    `{"namespace":"shop","service":"%s"}`,
		CodeReadFileToolName:  `{"namespace":"shop","service":"%s","path":"internal/checkout/api.go"}`,
		CodeHistoryToolName:   `{"namespace":"shop","service":"%s","path":"internal/checkout/api.go"}`,
		codeFindPathsToolName: `{"namespace":"shop","service":"%s","suffix":"api.go"}`,
	}
	covered := 0
	for _, name := range CodeToolNames {
		tool, ok := reg.Lookup(name)
		if !ok {
			t.Fatalf("没有登记 %s", name)
		}
		if _, byService := schemaProps(t, tool)["service"]; !byService {
			continue
		}
		covered++
		p, ok := params[name]
		if !ok {
			t.Errorf("%s 能按服务问，这条测试没有覆盖它", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			run := func(service string) error {
				_, err := execTool(context.Background(), reg, "c1", allowAll, name, fmt.Sprintf(p, service))
				return err
			}
			if err := run("multi"); !errors.Is(err, codelocate.ErrEnvironmentRequired) || !errors.Is(err, toolkit.ErrInvalidParams) ||
				!strings.Contains(err.Error(), "dev（线上 3333333）") || !strings.Contains(err.Error(), "prod（线上 1111111）") {
				t.Errorf("几个环境跑的不一样：%v", err)
			}
			if err := run("other"); !errors.Is(err, codelocate.ErrEnvironmentUnknown) || !errors.Is(err, toolkit.ErrNotFound) || !strings.Contains(err.Error(), "dev（线上 3333333）") {
				t.Errorf("给错环境：%v", err)
			}
			if err := run("nope"); !errors.Is(err, toolkit.ErrNotFound) || errors.Is(err, codelocate.ErrEnvironmentUnknown) || !strings.Contains(err.Error(), "没见过") {
				t.Errorf("没见过：%v", err)
			}
		})
	}
	if covered != len(params) {
		t.Errorf("能按服务问的工具有 %d 个，覆盖了 %d 个", covered, len(params))
	}
	for _, r := range loc.resolved {
		if r.Env != nil {
			t.Errorf("不给 environment 时按没说问：%q", *r.Env)
		}
	}
}

func schemaProps(t *testing.T, tool *toolkit.Tool) map[string]any {
	t.Helper()
	var s struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(tool.InputSchema(), &s); err != nil {
		t.Fatal(err)
	}
	return s.Properties
}
