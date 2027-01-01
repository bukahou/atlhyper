package investigation

import (
	"context"
	"flag"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/goldenfile"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

var updateModelRequest = flag.Bool("update-model-request", false, "按现在的代码重写 testdata/model_request.golden")

// everyOptional 可选的依赖都给上（只为让全部工具都登记，不会真的去读）
type everyOptional struct {
	aitools.ChainReader
	aitools.SnapshotReader
	aitools.CodeSourceReader
}

type noAudit struct{}

func (noAudit) Create(context.Context, *database.AuditLog) error { return nil }

// boundaryNumber 界线的编号每个进程不同
var boundaryNumber = regexp.MustCompile(`编号="[0-9a-f]{12}"`)

// 深入调查、复盘起草、初步看法交给模型的与对照文件逐行相同：系统提示词、给的工具（名字、说明、参数结构）、用户消息里固定的文字（材料的位置写的是字段名）。
// 系统提示词与交结果的工具从真的走一遍发出来的请求上取；查数据的工具从真的底座按那个请求的通道与权限取
func TestModelRequest_SameAsRecorded(t *testing.T) {
	registry := toolkit.NewRegistry()
	every := everyOptional{}
	aitools.Register(registry, aitools.Deps{Chains: every, Snapshots: every, CodeSources: every, GitHub: struct{ codehost.CodeHost }{}})
	base, err := toolbase.NewToolBase(registry, noAudit{}, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	audience := middleware.MinLevelFor(middleware.PermAIAnalyze) // 与主控的装配同一级
	allow := func(p string) bool { return middleware.Allowed(audience, middleware.Permission(p)) }

	var b strings.Builder
	section := func(title, body string) { fmt.Fprintf(&b, "=== %s ===\n%s\n", title, body) }
	// investigate 一次多轮的请求：系统提示词，与它能用的工具（查数据的、先交的、交结果的，次序与发给模型的相同）
	investigate := func(who string, req *ai.AnalyzeRequest) []goldenfile.Tool {
		tools := recordedTools(base.Definitions(toolbase.Caller{Channel: req.Channel, Actor: req.Actor, Allow: req.Allow}))
		if len(tools) < 20 {
			t.Fatalf("%s只拿到 %d 个工具，登记的办法可能失效了", who, len(tools))
		}
		for _, part := range req.ReportParts {
			tools = append(tools, recordedTools([]llm.ToolDefinition{part.Definition()})...)
		}
		offered := func(name string) bool {
			return slices.ContainsFunc(tools, func(tool goldenfile.Tool) bool { return tool.Name == name })
		}
		section(who+"的系统提示词", goldenfile.Text(req.System(offered)))
		finish := recordedTools([]llm.ToolDefinition{req.Finish.Definition()})
		return append(tools, finish...)
	}

	analysis := &recordingAIService{mockAIService: newMockAIService(`{}`)}
	e := NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}, ReportRepo: &casefiletest.HistoryReportRepo{}}, analysis)
	e.sources.AnalysisLevel, e.sources.AnalysisAllow = audience, allow
	if err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerManual}); err != nil {
		t.Fatal(err)
	}
	analysisTools := investigate("深入调查", analysis.req)
	section("深入调查的系统提示词里「查代码」一段，没有接 GitHub 时", goldenfile.Text(casefile.CodeReading(true).Render(func(name string) bool { return name == report.CodeFindingsToolName })))

	draft := &recordingPostmortemAI{mockAIService: newMockAIService("")}
	e = NewEnricher(casefile.Sources{IncidentRepo: casefiletest.SandboxIncident(), ReportRepo: &casefiletest.HistoryReportRepo{}}, draft)
	e.sources.AnalysisLevel, e.sources.AnalysisAllow = audience, allow
	if _, err := e.DraftPostmortem(context.Background(), "inc-1", model.PostmortemTimes{}, nil); err != nil {
		t.Fatal(err)
	}
	postmortemTools := investigate("复盘起草", draft.req)

	look := &recordingComplete{mockAIService: newMockAIService(throttleSummary)}
	e = NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}, look)
	if _, err := e.Summarize(context.Background(), "inc-test-001"); err != nil {
		t.Fatal(err)
	}
	section("初步看法的系统提示词", goldenfile.Text(look.req.SystemPrompt))

	material := namedMaterial()
	user := func(title, text string) {
		section(title, goldenfile.Text(boundaryNumber.ReplaceAllString(text, `编号="000000000000"`)))
	}
	user("深入调查的用户消息", prompts.BuildAnalysisUserPrompt(material))
	user("深入调查的用户消息后面接的，补充说明后重新调查", prompts.BuildReinvestigationNote("alice", "（说明）", &prompts.PreviousConclusion{At: "（几点）", Cause: "（原因）", Open: []string{"（还不确定）"}, Proposals: []string{"（改动）"}}))
	user("深入调查的用户消息后面接的，补充说明后重新调查，上一次没给改动", prompts.BuildReinvestigationNote("", "（说明）", &prompts.PreviousConclusion{At: "（几点）", Cause: "（原因）"}))
	seconds := int64(90)
	user("复盘起草的用户消息", prompts.BuildPostmortemUserPrompt(material, prompts.PostmortemTimes{Detect: &seconds, Notify: &seconds, Ack: &seconds, Recover: &seconds}, "（调查结论）", []string{"（通知策略）"}))
	user("复盘起草的用户消息，还在恢复观察、别的都没有时", prompts.BuildPostmortemUserPrompt(&prompts.IncidentPromptContext{}, prompts.PostmortemTimes{Observing: true}, "", nil))
	user("复盘起草的用户消息，因失联关闭的", prompts.BuildPostmortemUserPrompt(&prompts.IncidentPromptContext{}, prompts.PostmortemTimes{LostClosedAt: "（几点）"}, "", nil))
	material.PreviousRepeats = true
	user("初步看法的用户消息，同一件事以前查过", prompts.BuildBackgroundPrompt(material).User)
	for _, language := range wording.Languages() {
		user("用户消息的最后一行，写作语言 "+string(language), prompts.WritingLanguageLine(string(language)))
	}

	b.WriteString(goldenfile.ToolList("深入调查", analysisTools, nil))
	b.WriteString(goldenfile.ToolList("复盘起草", postmortemTools, analysisTools))
	b.WriteString(goldenfile.ToolList("初步看法", recordedTools([]llm.ToolDefinition{look.req.Finish.Definition()}), nil))
	goldenfile.Check(t, "testdata/model_request.golden", b.String(), *updateModelRequest, "go test . -run TestModelRequest_SameAsRecorded -update-model-request")
}

// namedMaterial 每一节材料都有，写的是它自己的字段名：模板里固定的文字全都出得来，哪一节放在哪也看得出
func namedMaterial() *prompts.IncidentPromptContext {
	out := &prompts.IncidentPromptContext{}
	v := reflect.ValueOf(out).Elem()
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.String {
			f.SetString("（" + v.Type().Field(i).Name + "）")
		}
	}
	return out
}

func recordedTools(defs []llm.ToolDefinition) []goldenfile.Tool {
	out := make([]goldenfile.Tool, len(defs))
	for i, d := range defs {
		out[i] = goldenfile.Tool{Name: d.Name, Description: d.Description, Parameters: d.Parameters}
	}
	return out
}
