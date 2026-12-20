package enricher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/ai/llm"
	claude "AtlHyper/atlhyper_master_v2/ai/llm/anthropic"
	"AtlHyper/atlhyper_master_v2/model"
)

// claudeWireSchema 经 Claude 的适配层把工具定义（strict）发到假的服务端，取回请求里这个工具的 input_schema（与线上发出的字节相同）
func claudeWireSchema(t *testing.T, def llm.ToolDefinition) json.RawMessage {
	t.Helper()
	var (
		mu   sync.Mutex
		body []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		body = raw
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest) // 400 不重试
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"captured"}}`))
	}))
	defer srv.Close()
	client, err := claude.NewAnthropicClient(llm.Config{APIKey: "test", BaseURL: srv.URL, Model: "claude-haiku-5-5"})
	if err != nil {
		t.Fatal(err)
	}
	def.Strict = true
	ch, err := client.ChatStream(context.Background(), &llm.Request{
		Messages: []llm.Message{{Role: "user", Content: "交"}},
		Tools:    []llm.ToolDefinition{def},
	})
	if err == nil {
		for range ch {
		}
	}
	mu.Lock()
	defer mu.Unlock()
	var req struct {
		Tools []struct {
			Name        string          `json:"name"`
			Strict      bool            `json:"strict"`
			InputSchema json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &req); err != nil || len(req.Tools) != 1 || !req.Tools[0].Strict {
		t.Fatalf("没取到 strict 的工具定义：%v %s", err, body)
	}
	return req.Tools[0].InputSchema
}

// schemaOutline 结构的轮廓：每个节点一行（路径、类型、枚举；对象另写字段顺序、必填与 additionalProperties），按发出去的字段顺序
func schemaOutline(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var lines []string
	var walk func(path string, raw json.RawMessage)
	walk = func(path string, raw json.RawMessage) {
		var node map[string]json.RawMessage
		if err := json.Unmarshal(raw, &node); err != nil {
			t.Fatalf("%s：%v", path, err)
		}
		line := path + " " + string(node["type"])
		if enum, ok := node["enum"]; ok {
			var values []string
			_ = json.Unmarshal(enum, &values)
			line += " enum=" + strings.Join(values, ",")
		}
		props, isObject := node["properties"]
		var keys []string
		if isObject {
			keys = objectKeys(t, props)
			var required []string
			_ = json.Unmarshal(node["required"], &required)
			line += fmt.Sprintf(" {%s} required=[%s] additionalProperties=%s", strings.Join(keys, " "), strings.Join(required, " "), node["additionalProperties"])
		}
		lines = append(lines, line)
		if isObject {
			var children map[string]json.RawMessage
			_ = json.Unmarshal(props, &children)
			for _, k := range keys {
				walk(path+"."+k, children[k])
			}
		}
		if items, ok := node["items"]; ok {
			walk(path+"[]", items)
		}
	}
	walk("$", raw)
	return strings.Join(lines, "\n")
}

// objectKeys JSON 对象的键，按出现的顺序
func objectKeys(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, tok.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

// strict 下 Claude 按 schema 里字段的顺序生成参数，写过的字段之前的字段就回不去了：
// 发出去的顺序必须是结构体里的顺序（先写改什么、改哪个对象，再写容器、改成多少；先写判断，再写依据）。
// 字母序时 container 排在 kind 前、limits 排在 target 前，模型先写了 kind 和 target，就再也写不出这几项
const reportWireOutline = `$ "object" {summary rootCause confirmed ruledOut open confidence codeLocations codeFixes proposals} required=[summary rootCause confirmed ruledOut open confidence proposals] additionalProperties=false
$.summary "string"
$.rootCause "object" {statement entityKey} required=[statement] additionalProperties=false
$.rootCause.statement "string"
$.rootCause.entityKey "string"
$.confirmed "array"
$.confirmed[] "object" {statement basis entityKey key} required=[statement basis key] additionalProperties=false
$.confirmed[].statement "string"
$.confirmed[].basis "string"
$.confirmed[].entityKey "string"
$.confirmed[].key "string"
$.ruledOut "array"
$.ruledOut[] "object" {statement basis entityKey key} required=[statement basis key] additionalProperties=false
$.ruledOut[].statement "string"
$.ruledOut[].basis "string"
$.ruledOut[].entityKey "string"
$.ruledOut[].key "string"
$.open "array"
$.open[] "object" {statement basis entityKey key} required=[statement basis key] additionalProperties=false
$.open[].statement "string"
$.open[].basis "string"
$.open[].entityKey "string"
$.open[].key "string"
$.confidence "number"
$.codeLocations "array"
$.codeLocations[] "object" {repo revision path startLine endLine role statement basis} required=[repo path startLine endLine role statement basis revision] additionalProperties=false
$.codeLocations[].repo "string"
$.codeLocations[].revision "string"
$.codeLocations[].path "string"
$.codeLocations[].startLine "integer"
$.codeLocations[].endLine "integer"
$.codeLocations[].role "string" enum=error_site,caller,cause,config
$.codeLocations[].statement "string"
$.codeLocations[].basis "string"
$.codeFixes "array"
$.codeFixes[] "object" {key repo path startLine endLine title rationale suggestion} required=[key repo path startLine endLine title rationale suggestion] additionalProperties=false
$.codeFixes[].key "string"
$.codeFixes[].repo "string"
$.codeFixes[].path "string"
$.codeFixes[].startLine "integer"
$.codeFixes[].endLine "integer"
$.codeFixes[].title "string"
$.codeFixes[].rationale "string"
$.codeFixes[].suggestion "string"
$.proposals "array"
$.proposals[] "object" {title rationale command change} required=[title rationale] additionalProperties=false
$.proposals[].title "string"
$.proposals[].rationale "string"
$.proposals[].command "string"
$.proposals[].change ["null","object"] {kind target container replicas image requests limits} required=[kind target] additionalProperties=false
$.proposals[].change.kind "string" enum=scale,update_image,restart,set_resources,rollback_image
$.proposals[].change.target "object" {kind namespace name} required=[kind namespace name] additionalProperties=false
$.proposals[].change.target.kind "string" enum=Deployment,StatefulSet,DaemonSet
$.proposals[].change.target.namespace "string"
$.proposals[].change.target.name "string"
$.proposals[].change.container "string"
$.proposals[].change.replicas ["null","integer"]
$.proposals[].change.image "string"
$.proposals[].change.requests "object" {cpu memory} required=[] additionalProperties=false
$.proposals[].change.requests.cpu "string"
$.proposals[].change.requests.memory "string"
$.proposals[].change.limits "object" {cpu memory} required=[] additionalProperties=false
$.proposals[].change.limits.cpu "string"
$.proposals[].change.limits.memory "string"`

func TestReportTool_ClaudeWireSchema(t *testing.T) {
	if got := schemaOutline(t, claudeWireSchema(t, newReportTool(&reportBox{}, "", nil, reportCode{}).Definition())); got != reportWireOutline {
		t.Errorf("交报告工具发给 Claude 的结构变了：\n%s\n\n要：\n%s", got, reportWireOutline)
	}
}

const postmortemWireOutline = `$ "object" {sections actionItems} required=[sections actionItems] additionalProperties=false
$.sections "object" {summary impact rootCause recovery improvements} required=[summary impact rootCause recovery improvements] additionalProperties=false
$.sections.summary "string"
$.sections.impact "string"
$.sections.rootCause "string"
$.sections.recovery "string"
$.sections.improvements ["null","array"]
$.sections.improvements[] "string"
$.actionItems ["null","array"]
$.actionItems[] "object" {text} required=[text] additionalProperties=false
$.actionItems[].text "string"`

// 复盘稿：字段按结构体顺序；strict 去掉的字数、条数上限写进说明（模型看得到，服务端照常校验）
func TestPostmortemTool_ClaudeWireSchema(t *testing.T) {
	raw := claudeWireSchema(t, newPostmortemTool(&postmortemBox{}).Definition())
	if got := schemaOutline(t, raw); got != postmortemWireOutline {
		t.Errorf("复盘工具发给 Claude 的结构变了：\n%s\n\n要：\n%s", got, postmortemWireOutline)
	}
	var schema struct {
		Properties struct {
			Sections struct {
				Properties map[string]struct {
					Description string `json:"description"`
					Items       *struct {
						Description string `json:"description"`
					} `json:"items"`
				} `json:"properties"`
			} `json:"sections"`
			ActionItems struct {
				Description string `json:"description"`
			} `json:"actionItems"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	sec := schema.Properties.Sections.Properties
	for _, f := range []string{"summary", "impact", "rootCause", "recovery"} {
		if !strings.Contains(sec[f].Description, "maxLength: 2000") {
			t.Errorf("sections.%s 的说明里要有字数上限：%q", f, sec[f].Description)
		}
	}
	if !strings.Contains(sec["improvements"].Description, "maxItems: 10") || sec["improvements"].Items == nil || !strings.Contains(sec["improvements"].Items.Description, "maxLength: 300") {
		t.Errorf("improvements 的说明里要有条数与每条的字数上限：%+v", sec["improvements"])
	}
	if !strings.Contains(schema.Properties.ActionItems.Description, "maxItems: 10") {
		t.Errorf("actionItems 的说明里要有条数上限：%q", schema.Properties.ActionItems.Description)
	}
}

// liveShapedReport 改了字段顺序之后 claude-haiku-5-5 在 strict 下实际交上来的形状（合成的测试内容）：
// 字段按结构体顺序，改动里带着容器与改成多少
const liveShapedReport = `{"summary": "Deployment demo/web-app 的容器 web 最近 1 小时因内存超限被终止 12 次，当前 limits.memory 为 32Mi。",
 "rootCause": {"statement":"容器 web 的 limits.memory 为 32Mi，低于运行所需，反复被内存超限终止"},
 "confirmed": [{"statement":"容器 web 因内存超限被终止频繁发生","basis":"最近 1 小时被终止 12 次","entityKey":"demo/deployment/web-app","key":"oom-kill"}],
 "ruledOut": [], "open": [], "confidence": 0.8,
 "proposals": [{"title":"把容器 web 的 limits.memory 从 32Mi 提高到 64Mi","rationale":"32Mi 不够用，提高到 64Mi 以免反复被终止；requests 不改",
   "change":{"kind":"set_resources","target":{"kind":"Deployment","namespace":"demo","name":"web-app"},"container":"web","limits":{"memory":"64Mi"}}}]}`

// scriptedAIService 像真的模型一样交一份给定的报告
type scriptedAIService struct {
	*mockAIService
	report string
}

func (s *scriptedAIService) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	if _, err := req.Finish.Call(ctx, req.ClusterID, allowAll, []byte(s.report)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

type proposalSink struct{ got []model.InvestigationProposal }

func (s *proposalSink) ProposeFromReport(_ context.Context, _, _ string, _ int64, proposals []model.InvestigationProposal) error {
	s.got = append(s.got, proposals...)
	return nil
}

func (s *proposalSink) SupersedeProposals(context.Context, string, string, int64) error { return nil }

func (s *proposalSink) CheckTarget(string, model.PlanChange) (model.ChangeTargetCheck, error) {
	return model.ChangeTargetCheck{Skipped: model.TargetCheckNoSnapshot}, nil
}

// 模型按发出去的顺序交上来的改动能交上，容器与改成多少原样交给方案模块
func TestRunAnalysis_WireOrderedChangeReachesPlans(t *testing.T) {
	repo := &mockIncidentRepo{incident: makeTestIncident(), entities: makeTestEntities(), timeline: makeTestTimeline()}
	reports := &captureReportRepo{}
	sink := &proposalSink{}
	e := NewEnricher(repo, reports, &scriptedAIService{mockAIService: newMockAIService(`{}`), report: liveShapedReport})
	e.SetPlanSink(sink)
	if err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: TriggerManual}); err != nil {
		t.Fatal(err)
	}
	if len(sink.got) != 1 || sink.got[0].Change == nil {
		t.Fatalf("方案模块收到的建议：%+v", sink.got)
	}
	c := sink.got[0].Change
	if c.Kind != model.ChangeSetResources || c.Container != "web" || c.Limits["memory"] != "64Mi" || len(c.Requests) != 0 || c.Validate() != nil {
		t.Errorf("改动：%+v（%v）", c, c.Validate())
	}
}

// strict 的厂商把交报告的 schema 编成语法，语法太大整次调用被拒（「compiled grammar is too large」）；
// 可选字段与「几种类型之一」是让语法变大的分支。守住分支数不超过上线验过的那一版（可选 15 + 联合 6）
func TestReportTool_StrictGrammarBudget(t *testing.T) {
	var root map[string]any
	if err := json.Unmarshal(newReportTool(&reportBox{}, "", nil, reportCode{}).InputSchema(), &root); err != nil {
		t.Fatal(err)
	}
	optional, unions := 0, 0
	var walk func(s map[string]any)
	walk = func(s map[string]any) {
		if types, ok := s["type"].([]any); ok && len(types) > 1 {
			unions++
		}
		required := map[string]bool{}
		if rs, ok := s["required"].([]any); ok {
			for _, r := range rs {
				required[r.(string)] = true
			}
		}
		if props, ok := s["properties"].(map[string]any); ok {
			for name, p := range props {
				if !required[name] {
					optional++
				}
				walk(p.(map[string]any))
			}
		}
		if items, ok := s["items"].(map[string]any); ok {
			walk(items)
		}
	}
	walk(root)
	if optional+unions > 15+6 {
		t.Errorf("交报告的 schema 分支太多：可选 %d、联合 %d（上线验过的是 15 + 6）", optional, unions)
	}
	t.Logf("可选 %d、联合 %d", optional, unions)
}
