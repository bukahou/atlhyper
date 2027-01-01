package tools

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/model_v3/command"
)

// 每个工具的每种用法都标了数据档（Define 不标就失败，这里再按目录核一遍），稳定键都在登记的键里
func TestEveryToolDeclaresSensitivity(t *testing.T) {
	tools := catalog()
	if len(tools) < 15 {
		t.Fatalf("目录里只有 %d 个工具，取目录的办法可能失效了", len(tools))
	}
	for _, tool := range tools {
		cases := tool.Cases()
		if len(cases) == 0 {
			t.Errorf("%s 没有用法表", tool.Name())
		}
		for i, c := range cases {
			if !c.Access.Sensitivity.Valid() {
				t.Errorf("%s 的第 %d 种用法没标档", tool.Name(), i+1)
			}
			if c.Access.Sensitivity != toolkit.S0Shape && c.Label == "" {
				t.Errorf("%s 的第 %d 种用法是 %s，要有稳定键（页面与审计按它说是哪类数据）", tool.Name(), i+1, c.Access.Sensitivity)
			}
			if c.Label != "" && !slices.Contains(toolkit.Labels(), c.Label) {
				t.Errorf("%s 的稳定键 %q 没登记", tool.Name(), c.Label)
			}
			if c.Access.Sensitivity == toolkit.S2Credential && c.Instead == "" {
				t.Errorf("%s 的第 %d 种用法是凭据档，在每个通道上都被拦下，要写替代办法", tool.Name(), i+1)
			}
		}
	}
}

// 每个稳定键都有给模型看的叫法（说明末尾「这里拿不到」、被拦下时的话、回放都用它）
func TestEveryLabelHasName(t *testing.T) {
	for _, label := range toolkit.Labels() {
		if toolkit.LabelName(label) == toolkit.LabelName("") {
			t.Errorf("稳定键 %s 没有叫法", label)
		}
	}
}

// query_cluster 每种动作 × 资源类型命中的权限与档（表驱动；改档要先改这张表）
func TestQueryClusterAccessTable(t *testing.T) {
	tool := queryClusterTool(Deps{})
	cases := []struct {
		params string
		want   toolkit.Access
		label  string
	}{
		{`{"action":"get_logs","kind":"Pod","namespace":"ns","name":"p","previous":true}`, toolkit.Access{Permission: toolkit.PermPodLogsRead, Sensitivity: toolkit.S1Content}, toolkit.LabelContainerLogs},
		{`{"action":"get_configmap","kind":"ConfigMap","namespace":"ns","name":"c"}`, toolkit.Access{Permission: toolkit.PermSecretRead, Sensitivity: toolkit.S2Credential}, toolkit.LabelConfigMapData},
		{`{"action":"get","kind":"ConfigMap","namespace":"ns","name":"c"}`, toolkit.Access{Permission: toolkit.PermSecretRead, Sensitivity: toolkit.S2Credential}, toolkit.LabelConfigMapData},
		// ConfigMap 的现状是形状（与页面 ConfigMap 详情对 0 级给的同一份）
		{`{"action":"describe","kind":"ConfigMap","namespace":"ns","name":"c"}`, toolkit.Access{Permission: toolkit.PermClusterRead, Sensitivity: toolkit.S0Shape}, ""},
		{`{"action":"list","kind":"ConfigMap"}`, toolkit.Access{Permission: toolkit.PermSecretRead, Sensitivity: toolkit.S0Shape}, ""},
		{`{"action":"get_events","kind":"Event"}`, toolkit.Access{Permission: toolkit.PermEventsRead, Sensitivity: toolkit.S0Shape}, ""},
		{`{"action":"list","kind":"Pod"}`, toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S0Shape}, ""},
		{`{"action":"get","kind":"Deployment","namespace":"ns","name":"d"}`, toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, toolkit.LabelWorkloadObject},
		{`{"action":"describe","kind":"Pod","namespace":"ns","name":"p"}`, toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, toolkit.LabelWorkloadObject},
	}
	for _, c := range cases {
		r, err := tool.Resolve([]byte(c.params))
		if err != nil {
			t.Fatalf("%s: %v", c.params, err)
		}
		if r.Case.Access != c.want || r.Case.Label != c.label {
			t.Errorf("%s 命中 %+v / %q，want %+v / %q", c.params, r.Case.Access, r.Case.Label, c.want, c.label)
		}
	}
	// 每种动作（不论资源类型）都有对应的用法；看得见工具要 workload.env.read
	for _, action := range queryClusterActions {
		for _, kind := range command.AIReadableKinds {
			if _, err := tool.Resolve([]byte(`{"action":"` + action + `","kind":"` + kind + `"}`)); err != nil {
				t.Errorf("%s %s 没有用法：%v", action, kind, err)
			}
		}
	}
	if !tool.VisibleTo(func(p string) bool { return p == toolkit.PermWorkloadEnvRead }) || tool.VisibleTo(func(p string) bool { return p == toolkit.PermEventsRead }) {
		t.Error("看得见 query_cluster 要 workload.env.read")
	}
}

// 读代码的工具要 code.read（与页面上看代码同一项权限）：没有时看不见、调不了；都是内容档（凭据类文件整份是凭据档）
func TestCodeToolsNeedCodeRead(t *testing.T) {
	gh := newScopeFake()
	tools := append(codeTools(gh, NewGitHubRepoScope(gh, nil), nil), codeSourceTool(nil))
	if len(tools) != len(CodeToolNames) {
		t.Fatalf("读代码的工具 %d 个，名单 %d 个", len(tools), len(CodeToolNames))
	}
	for _, tool := range tools {
		if !slices.Contains(CodeToolNames, tool.Name()) {
			t.Errorf("%s 不在 CodeToolNames 里", tool.Name())
		}
	}
	noCode := func(p string) bool { return p != toolkit.PermCodeRead }
	reg := toolkit.NewRegistry()
	reg.Register(tools...)
	for _, tool := range tools {
		if tool.VisibleTo(noCode) {
			t.Errorf("%s 没有 code.read 也看得见", tool.Name())
		}
		if !tool.VisibleTo(func(p string) bool { return p == toolkit.PermCodeRead }) {
			t.Errorf("%s 有 code.read 应看得见", tool.Name())
		}
		for _, c := range tool.Cases() {
			if c.Access.Permission != toolkit.PermCodeRead {
				t.Errorf("%s 要的权限 %q，want code.read", tool.Name(), c.Access.Permission)
			}
			want := toolkit.S1Content
			switch {
			case c.Label == toolkit.LabelCredentialFile: // 凭据类文件整份是凭据档
				want = toolkit.S2Credential
			}
			if c.Access.Sensitivity != want {
				t.Errorf("%s 的档 %s，want %s", tool.Name(), c.Access.Sensitivity, want)
			}
		}
	}
	if _, err := execTool(context.Background(), reg, "c1", noCode, "code_read_file", `{"repo":"owner/public-repo","path":"main.go"}`); !errors.Is(err, toolkit.ErrPermissionDenied) || gh.reads != 0 {
		t.Errorf("没有 code.read 不应读文件：err=%v reads=%d", err, gh.reads)
	}
}

// 经 Agent 的工具：ctx 里没有「替谁做」就不下发；有时下发者、历史来源、指令编号都照它填，编号记回去
func TestRunCommandWithoutInvocationFails(t *testing.T) {
	runner := &recordingRunner{}
	reg := clusterRegistry(runner)
	tool, _ := reg.Lookup("query_cluster")
	_, err := tool.Call(context.Background(), "c1", allowAll, []byte(`{"action":"list","kind":"Pod"}`))
	if !errors.Is(err, ErrNoIssuer) || len(runner.reqs) != 0 {
		t.Fatalf("没有下发者：err=%v 下发 %d 条", err, len(runner.reqs))
	}

	inv := &toolkit.Invocation{UserID: 0, Issuer: "analysis:incident:inc-1:system", HistorySource: "ai"}
	if _, err := tool.Call(toolkit.WithInvocation(context.Background(), inv), "c1", allowAll, []byte(`{"action":"list","kind":"Pod"}`)); err != nil {
		t.Fatal(err)
	}
	req := runner.reqs[0]
	if req.UserID != 0 || req.Issuer != "analysis:incident:inc-1:system" || req.HistorySource != "ai" || req.CommandID == "" {
		t.Errorf("下发的指令：%+v", req)
	}
	if ids := inv.CommandIDs(); len(ids) != 1 || ids[0] != req.CommandID {
		t.Errorf("指令编号没记回：%v vs %s", ids, req.CommandID)
	}
}

// 观测类工具（链路、日志、链路瀑布图）同样经 runCommand：都带下发者
func TestObserveToolsCarryIssuer(t *testing.T) {
	runner := &recordingRunner{}
	reg := toolkit.NewRegistry()
	reg.Register(observeTools(Deps{Commands: runner, ToolTimeout: time.Second})...)
	for name, params := range map[string]string{"query_traces": `{}`, "query_logs": `{}`} {
		if _, err := execTool(context.Background(), reg, "c1", allowAll, name, params); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for _, req := range runner.reqs {
		if req.Issuer != testInvocation().Issuer || req.UserID != testInvocation().UserID {
			t.Errorf("%s 没带下发者：%+v", req.Action, req)
		}
	}
}
