package toolkit

import (
	"context"
	"slices"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

func TestMentionedNames_WholeTokensOnly(t *testing.T) {
	names := []string{"query_logs", "query_traces", "get_incident"}
	cases := map[string][]string{
		"且 query_logs 在该时段没有任何日志":              {"query_logs"},
		"先用query_traces看链路，再 get_incident。":    {"query_traces", "get_incident"},
		"query_logs_v2 不是工具；my_query_logs 也不是": nil,
		"查了日志，这段时间查不到这个服务的日志":                  nil,
		"「query_logs」与（query_logs）只算一次":        {"query_logs"},
	}
	for text, want := range cases {
		got := MentionedNames(text, names)
		if !slices.Equal(got, want) {
			t.Errorf("%q：%v，要 %v", text, got, want)
		}
	}
}

// 引用别的工具：在清单上的按 Tools 的顺序点名、用「 或 」连起来；一个都不在时换成 Otherwise（空 = 不说）；offered 为 nil 当作一个都没有
func TestMentionRender(t *testing.T) {
	m := Mention{Tools: []string{"query_traces", "query_service"}, Text: "服务之间的调用质量用 %s。", Otherwise: "（看不到服务之间的调用）"}
	only := func(names ...string) func(string) bool {
		return func(n string) bool { return slices.Contains(names, n) }
	}
	cases := []struct {
		offered func(string) bool
		want    string
	}{
		{only("query_traces", "query_service"), "服务之间的调用质量用 query_traces 或 query_service。"},
		{only("query_service", "query_traces"), "服务之间的调用质量用 query_traces 或 query_service。"},
		{only("query_service"), "服务之间的调用质量用 query_service。"},
		{only("query_logs"), "（看不到服务之间的调用）"},
		{nil, "（看不到服务之间的调用）"},
	}
	for _, c := range cases {
		if got := m.Render(c.offered); got != c.want {
			t.Errorf("得到 %q，要 %q", got, c.want)
		}
	}
	if got := (Mention{Tools: []string{"x"}, Text: "用 %s。"}).Render(only("y")); got != "" {
		t.Errorf("没有 Otherwise 时这一处不说：%q", got)
	}
}

// 说明里的引用接在说明后面、「这里拿不到」之前，按这次的清单渲染；Definition() 按全部都在渲染
func TestDefinitionRendersMentionsByOffered(t *testing.T) {
	tool, err := Define(Spec[probeParams]{
		Name: "probe", Description: "看探测。", Permission: PermWorkloadEnvRead,
		Cases: []AccessCase{
			{When: map[string]string{"action": "logs"}, Access: Access{Permission: PermPodLogsRead, Sensitivity: S2Credential}, Label: "container_logs", Instead: "改看事件。"},
			{When: map[string]string{"action": "get"}, Access: Access{Permission: PermWorkloadEnvRead, Sensitivity: S1Content}, Label: "workload_object"},
		},
		Mentions: []Mention{
			{Tools: []string{"query_slo"}, Text: "入口的 5xx 用 %s。"},
			{Tools: []string{"query_nodes"}, Text: "节点用 %s。", Otherwise: "节点另看。"},
		},
		Refine:  func(s *jsonschema.Schema) { s.Properties["action"].Enum = []any{"get", "logs"} },
		Handler: func(context.Context, string, probeParams) (string, error) { return "ok", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	got := tool.DefinitionFor(S1Content, func(n string) bool { return n == "query_slo" }).Description
	want := "看探测。入口的 5xx 用 query_slo。节点另看。\n这里拿不到（不交给 AI）：" + LabelName("container_logs") + "。改看事件。"
	if got != want {
		t.Errorf("说明：\n%q\n要\n%q", got, want)
	}
	if got := tool.DefinitionFor(S2Credential, nil).Description; got != "看探测。节点另看。" {
		t.Errorf("什么都没提供时：%q", got)
	}
	if got := tool.Definition().Description; got != "看探测。入口的 5xx 用 query_slo。节点用 query_nodes。" {
		t.Errorf("Definition()：%q", got)
	}
}

// 引用写错是编程错误：Define 报错（启动即失败）
func TestDefineRejectsBadMentions(t *testing.T) {
	bad := []Mention{
		{Tools: nil, Text: "用 %s。"},
		{Tools: []string{""}, Text: "用 %s。"},
		{Tools: []string{"query_slo"}, Text: "用 query_slo。"},
		{Tools: []string{"query_slo"}, Text: "用 %s 或 %s。"},
		{Tools: []string{"query_slo"}, Text: "用 %s。", Otherwise: "别用 %s。"},
		{Tools: []string{"self"}, Text: "用 %s。"},
	}
	for _, m := range bad {
		_, err := Define(Spec[struct{}]{Name: "self", Description: "测试用", Permission: PermNone, Sensitivity: S0Shape,
			Mentions: []Mention{m}, Handler: func(context.Context, string, struct{}) (string, error) { return "", nil }})
		if err == nil {
			t.Errorf("%+v 应被拒绝", m)
		}
	}
}

// 结果里点名别的工具按这次调用方的清单（ctx 里的 Invocation.Offered）；没有 Invocation 时一个都不点名
func TestMentionIn(t *testing.T) {
	m := Mention{Tools: []string{"query_routing"}, Text: "（可以用 %s 查）", Otherwise: ""}
	inv := &Invocation{Offered: func(n string) bool { return n == "query_routing" }}
	if got := MentionIn(WithInvocation(context.Background(), inv), m); got != "（可以用 query_routing 查）" {
		t.Errorf("清单上有：%q", got)
	}
	if got := MentionIn(WithInvocation(context.Background(), &Invocation{}), m); got != "" {
		t.Errorf("清单上没有：%q", got)
	}
	if got := MentionIn(context.Background(), m); got != "" {
		t.Errorf("没有 Invocation：%q", got)
	}
}

// 核对用的：text 里点名了、却不在清单上的工具
func TestUnlistedMentions(t *testing.T) {
	names := []string{"query_logs", "query_traces", "get_incident"}
	if got := UnlistedMentions("先用 query_traces，再 get_incident。", names, []string{"get_incident"}); !slices.Equal(got, []string{"query_traces"}) {
		t.Errorf("得到 %v", got)
	}
	if got := UnlistedMentions("先用 query_traces。", names, []string{"query_traces"}); got != nil {
		t.Errorf("都在清单上：%v", got)
	}
}
