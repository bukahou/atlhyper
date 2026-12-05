package toolkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

type probeParams struct {
	Action string `json:"action" jsonschema:"操作"`
	Limit  int    `json:"limit,omitempty" jsonschema:"条数"`
}

func probeTool(t *testing.T) (*Tool, *probeParams) {
	t.Helper()
	got := &probeParams{}
	tool, err := Define(Spec[probeParams]{
		Name:        "probe",
		Description: "测试用",
		Permission:  PermWorkloadEnvRead,
		Cases: []AccessCase{
			{When: map[string]string{"action": "logs"}, Access: Access{Permission: PermPodLogsRead, Sensitivity: S2Credential}, Label: "container_logs"},
			{When: map[string]string{"action": "get"}, Access: Access{Permission: PermWorkloadEnvRead, Sensitivity: S1Content}, Label: "workload_object"},
		},
		Refine: func(s *jsonschema.Schema) {
			s.Properties["action"].Enum = []any{"get", "logs"}
			max := 50.0
			s.Properties["limit"].Maximum = &max
		},
		Handler: func(_ context.Context, _ string, p probeParams) (string, error) {
			*got = p
			return "ok", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return tool, got
}

// execProbe 取工具、校验参数、按命中的用法查权限并执行（底座之外的直接调用，同 Tool.Call）
func execProbe(reg *Registry, allow PermissionCheck, name, params string) (string, error) {
	t, ok := reg.Lookup(name)
	if !ok {
		return "", ErrUnknownTool
	}
	return t.Call(context.Background(), "c1", allow, []byte(params))
}

func allowOnly(perms ...string) PermissionCheck {
	return func(p string) bool {
		for _, x := range perms {
			if x == p {
				return true
			}
		}
		return false
	}
}

// 发给模型的 schema 与服务端校验是同一份：必填、枚举、上限、未知字段都在服务端拦下
func TestExecute_ValidatesAgainstTheSameSchema(t *testing.T) {
	tool, got := probeTool(t)
	reg := NewRegistry()
	reg.Register(tool)
	all := allowOnly(PermWorkloadEnvRead, PermPodLogsRead)

	cases := []struct {
		name   string
		params string
	}{
		{"缺必填", `{}`},
		{"不在枚举里", `{"action":"delete"}`},
		{"超上限", `{"action":"get","limit":500}`},
		{"未知字段", `{"action":"get","extra":1}`},
		{"类型不对", `{"action":"get","limit":"ten"}`},
		{"不是 JSON", `{"action":`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := execProbe(reg, all, "probe", c.params)
			if !errors.Is(err, ErrInvalidParams) {
				t.Errorf("err = %v, want ErrInvalidParams", err)
			}
		})
	}

	out, err := execProbe(reg, all, "probe", `{"action":"get","limit":5}`)
	if err != nil || out != "ok" || got.Action != "get" || got.Limit != 5 {
		t.Errorf("合法参数: out=%q err=%v got=%+v", out, err, got)
	}

	// 发给模型的定义里有同样的约束
	var schema map[string]any
	_ = json.Unmarshal(tool.Definition().Parameters, &schema)
	props := schema["properties"].(map[string]any)
	if props["action"].(map[string]any)["enum"] == nil || schema["required"] == nil {
		t.Errorf("发给模型的 schema 缺枚举或必填: %s", tool.Definition().Parameters)
	}
}

// 权限：按参数细分；没有权限时拒绝；allow 为 nil 一律拒绝；未注册的工具单独分类
func TestExecute_Permissions(t *testing.T) {
	tool, _ := probeTool(t)
	reg := NewRegistry()
	reg.Register(tool)

	readOnly := allowOnly(PermWorkloadEnvRead)
	if _, err := execProbe(reg, readOnly, "probe", `{"action":"logs"}`); !errors.Is(err, ErrPermissionDenied) {
		t.Errorf("看日志需要日志权限: err = %v", err)
	}
	if _, err := execProbe(reg, readOnly, "probe", `{"action":"get"}`); err != nil {
		t.Errorf("有权限时应通过: %v", err)
	}
	if _, err := execProbe(reg, nil, "probe", `{"action":"get"}`); !errors.Is(err, ErrPermissionDenied) {
		t.Errorf("allow 为 nil 应拒绝: %v", err)
	}
	if _, err := execProbe(reg, readOnly, "nope", ""); !errors.Is(err, ErrUnknownTool) {
		t.Errorf("未注册的工具: %v", err)
	}
}

// 全部权限可列出（给网关核对）：看得见的权限与各用法的权限
func TestRegistry_Permissions(t *testing.T) {
	tool, _ := probeTool(t)
	reg := NewRegistry()
	reg.Register(tool)
	perms := reg.Permissions()
	if len(perms) != 2 || perms[0] != PermPodLogsRead || perms[1] != PermWorkloadEnvRead {
		t.Errorf("Permissions = %v", perms)
	}
}

func TestRegister_DuplicatePanics(t *testing.T) {
	tool, _ := probeTool(t)
	reg := NewRegistry()
	reg.Register(tool)
	defer func() {
		if recover() == nil {
			t.Error("重名注册应 panic")
		}
	}()
	reg.Register(tool)
}

// 工具的效果只在定义上标一处：不标 = 只读；对外入口（MCP 的注解、确认闸）都从这里取
func TestTool_Effect(t *testing.T) {
	read, _ := probeTool(t)
	if read.Effect() != EffectRead {
		t.Errorf("没标效果的工具应是只读，得到 %q", read.Effect())
	}
	write := MustDefine(Spec[probeParams]{
		Name: "writer", Description: "测试用", Permission: PermNone, Sensitivity: S0Shape, Effect: EffectDestructive,
		Handler: func(context.Context, string, probeParams) (string, error) { return "", nil },
	})
	if write.Effect() != EffectDestructive {
		t.Errorf("Effect = %q, want %q", write.Effect(), EffectDestructive)
	}
}

// 不针对某个集群的工具（如列出集群）要标出来：调用方据此不要求、也不解析集群
func TestTool_ClusterScope(t *testing.T) {
	scoped, _ := probeTool(t)
	if !scoped.NeedsCluster() {
		t.Error("默认的工具针对一个集群")
	}
	global := MustDefine(Spec[probeParams]{
		Name: "global", Description: "测试用", Permission: PermNone, Sensitivity: S0Shape, NoCluster: true,
		Handler: func(context.Context, string, probeParams) (string, error) { return "", nil },
	})
	if global.NeedsCluster() {
		t.Error("NoCluster 的工具不需要集群")
	}
}

// 清单的可见性与 Definitions 同一条规则（基础权限），供别的入口逐个工具判断
func TestTool_VisibleTo(t *testing.T) {
	tool, _ := probeTool(t)
	cases := []struct {
		name  string
		allow PermissionCheck
		want  bool
	}{
		{"有基础权限", allowOnly(PermWorkloadEnvRead), true},
		{"只有细分权限、没有基础权限", allowOnly(PermPodLogsRead), false},
		{"没给权限判断", nil, false},
	}
	for _, c := range cases {
		if got := tool.VisibleTo(c.allow); got != c.want {
			t.Errorf("%s: VisibleTo = %v, want %v", c.name, got, c.want)
		}
	}
	open := MustDefine(Spec[probeParams]{
		Name: "open", Description: "测试用", Permission: PermNone, Sensitivity: S0Shape,
		Handler: func(context.Context, string, probeParams) (string, error) { return "", nil },
	})
	if !open.VisibleTo(allowOnly()) {
		t.Error("不需要权限的工具对任何已识别的调用者可见")
	}
}

func TestRegistry_ToolsAndLookup(t *testing.T) {
	reg := NewRegistry()
	tool, _ := probeTool(t)
	reg.Register(tool)
	if got := reg.Tools(); len(got) != 1 || got[0].Name() != "probe" {
		t.Fatalf("Tools() = %v", got)
	}
	if found, ok := reg.Lookup("probe"); !ok || found != tool {
		t.Errorf("Lookup(probe) = (%v, %v)", found, ok)
	}
	if _, ok := reg.Lookup("missing"); ok {
		t.Error("没注册的工具不应查到")
	}
	if tool.Description() != "测试用" {
		t.Errorf("Description = %q", tool.Description())
	}
	var schema map[string]any
	if err := json.Unmarshal(tool.InputSchema(), &schema); err != nil || schema["type"] != "object" {
		t.Errorf("InputSchema 应是对象 schema 的 JSON: %v %v", schema["type"], err)
	}
}

// 参数被退回时说清哪一处、哪一类（给日志用，不带参数原文）：处理函数报的按它给的；schema 校验没过算 schema 一类；不是参数问题没有
func TestParamIssues(t *testing.T) {
	tool, _ := probeTool(t)
	_, err := tool.Call(context.Background(), "c1", allowOnly(PermWorkloadEnvRead), []byte(`{"kind":"cat"}`))
	if got := Issues(err); len(got) != 1 || got[0].Category != IssueSchema {
		t.Errorf("schema 没过：%+v（%v）", got, err)
	}
	issues := &ParamIssuesError{Issues: []ParamIssue{
		{Field: "confirmed[0].basis", Category: IssueTooLong, Detail: "超过 500 字（有 734 字）"},
		{Field: "proposals[1].change", Category: IssueInvalidValue, Detail: "requests or limits is required"},
	}}
	wrapped := fmt.Errorf("交报告：%w", issues)
	if !errors.Is(wrapped, ErrInvalidParams) {
		t.Error("参数问题要能按 ErrInvalidParams 判断")
	}
	if got := Issues(wrapped); len(got) != 2 || got[0].Field != "confirmed[0].basis" || got[1].Category != IssueInvalidValue {
		t.Errorf("处理函数报的：%+v", got)
	}
	if msg := wrapped.Error(); !strings.Contains(msg, "confirmed[0].basis") || !strings.Contains(msg, "超过 500 字") || !strings.Contains(msg, "proposals[1].change") {
		t.Errorf("退回给模型的话要逐处说清：%s", msg)
	}
	if got := Issues(errors.New("timeout")); got != nil {
		t.Errorf("不是参数问题：%+v", got)
	}
}

// 用法表：不标档启动即失败；按参数细分时全部枚举组合（含不填）都要命中某一条；命中按顺序取第一条
func TestDefine_AccessTable(t *testing.T) {
	handler := func(context.Context, string, probeParams) (string, error) { return "ok", nil }
	refine := func(s *jsonschema.Schema) { s.Properties["action"].Enum = []any{"get", "logs"} }
	if _, err := Define(Spec[probeParams]{Name: "unmarked", Permission: PermNone, Handler: handler}); err == nil {
		t.Error("没标数据档应报错")
	}
	if _, err := Define(Spec[probeParams]{Name: "both", Sensitivity: S0Shape, Refine: refine, Handler: handler,
		Cases: []AccessCase{{Access: Access{Sensitivity: S0Shape}}}}); err == nil {
		t.Error("Sensitivity 与 Cases 只给一个")
	}
	if _, err := Define(Spec[probeParams]{Name: "gap", Refine: refine, Handler: handler,
		Cases: []AccessCase{{When: map[string]string{"action": "get"}, Access: Access{Sensitivity: S0Shape}}}}); err == nil || !strings.Contains(err.Error(), "action=logs") {
		t.Errorf("没覆盖 action=logs 应报错并说出是哪一种：%v", err)
	}
	if _, err := Define(Spec[probeParams]{Name: "noenum", Handler: handler,
		Cases: []AccessCase{{When: map[string]string{"action": "get"}, Access: Access{Sensitivity: S0Shape}}, {Access: Access{Sensitivity: S0Shape}}}}); err == nil {
		t.Error("没有枚举的参数不能用来细分")
	}
	if _, err := Define(Spec[probeParams]{Name: "badvalue", Refine: refine, Handler: handler,
		Cases: []AccessCase{{When: map[string]string{"action": "delete"}, Access: Access{Sensitivity: S0Shape}}, {Access: Access{Sensitivity: S0Shape}}}}); err == nil {
		t.Error("When 的取值不在枚举里应报错")
	}
	if _, err := Define(Spec[probeParams]{Name: "unmarkedcase", Refine: refine, Handler: handler,
		Cases: []AccessCase{{Access: Access{Permission: PermNone}}}}); err == nil {
		t.Error("某一种用法没标档应报错")
	}

	tool, _ := probeTool(t)
	for params, want := range map[string]AccessCase{
		`{"action":"logs"}`: {Access: Access{Permission: PermPodLogsRead, Sensitivity: S2Credential}, Label: "container_logs"},
		`{"action":"get"}`:  {Access: Access{Permission: PermWorkloadEnvRead, Sensitivity: S1Content}, Label: "workload_object"},
	} {
		r, err := tool.Resolve([]byte(params))
		if err != nil {
			t.Fatalf("%s: %v", params, err)
		}
		if r.Case.Access != want.Access || r.Case.Label != want.Label {
			t.Errorf("%s 命中 %+v，want %+v", params, r.Case, want)
		}
	}
	if len(tool.Cases()) != 2 {
		t.Errorf("Cases = %+v", tool.Cases())
	}
}

// 数据档的稳定写法：存库、审计、步骤 JSON 都用它，认不出的报错
func TestSensitivity_Text(t *testing.T) {
	for s, name := range map[Sensitivity]string{S0Shape: "S0", S1Content: "S1", S2Credential: "S2"} {
		b, _ := json.Marshal(Access{Permission: "p", Sensitivity: s})
		if !strings.Contains(string(b), `"sensitivity":"`+name+`"`) {
			t.Errorf("%v → %s", s, b)
		}
		var back Access
		if err := json.Unmarshal(b, &back); err != nil || back.Sensitivity != s {
			t.Errorf("读回 %s：%v %v", b, back, err)
		}
	}
	var bad Access
	if err := json.Unmarshal([]byte(`{"sensitivity":"S9"}`), &bad); err == nil {
		t.Error("认不出的档应报错")
	}
}

// 字段级的内容：调用者有权限且档不超过通道上限才给；ctx 里没有调用信息时一律不给
func TestFieldAllowed(t *testing.T) {
	content := Access{Permission: PermTracesRead, Sensitivity: S1Content}
	with := func(allow PermissionCheck, ceiling Sensitivity) context.Context {
		return WithInvocation(context.Background(), &Invocation{Allow: allow, Ceiling: ceiling})
	}
	all := func(string) bool { return true }
	none := func(string) bool { return false }
	if !FieldAllowed(with(all, S2Credential), content) {
		t.Error("有权限、不超过上限：给")
	}
	if FieldAllowed(with(none, S2Credential), content) {
		t.Error("没权限：不给")
	}
	if FieldAllowed(with(all, S0Shape), content) {
		t.Error("超过上限：不给")
	}
	if FieldAllowed(context.Background(), content) {
		t.Error("没有调用信息：不给")
	}
}
