package mcpserver

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	aitools "AtlHyper/atlhyper_master_v2/ai/tools"
	"AtlHyper/atlhyper_master_v2/auth/apitoken"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

const tokenLevel2 = "atlp_placeholder-level2-not-real"

// countingRunner 经 Agent 的指令：只数收到几条（被拦下的调用不该到这里）
type countingRunner struct{ n int }

func (r *countingRunner) ExecuteCommandSync(context.Context, *model.CreateCommandRequest, time.Duration) (*command.Result, error) {
	r.n++
	return &command.Result{Success: true, Output: "<REDACTED>-container-output"}, nil
}

// realQueryCluster 用真实的 query_cluster 起一个 MCP 入口：1 级能看原始对象、事件，2 级另有读容器日志与 Secret 类内容的权限
func realQueryCluster(t *testing.T) (*harness, *countingRunner) {
	t.Helper()
	runner := &countingRunner{}
	reg := toolkit.NewRegistry()
	aitools.Register(reg, aitools.Deps{Commands: runner, ToolTimeout: time.Second})
	h := &harness{
		clusters: &fakeClusters{ids: []string{"c1"}},
		audit:    &auditRecorder{},
		auth: &fakeAuthenticator{callers: map[string]apitoken.Caller{
			tokenLevel1: {UserID: 8, Username: "svc-one", Level: 1, TokenName: "t1"},
			tokenLevel2: {UserID: 9, Username: "svc-two", Level: 2, TokenName: "t2"},
		}},
	}
	base, err := toolbase.NewToolBase(reg, h.audit, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	level1 := []string{toolkit.PermWorkloadEnvRead, toolkit.PermEventsRead, toolkit.PermClusterRead}
	server, err := newServer(Config{
		Version: "test", Tools: reg, Base: base, Authenticator: h.auth, Clusters: h.clusters, Audit: h.audit,
		Allowed: func(level int, p string) bool { return level >= 2 || (level == 1 && slices.Contains(level1, p)) },
		Levels:  []int{1, 2},
	}, []string{"query_cluster"})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	h.url = ts.URL + "/mcp"
	return h, runner
}

// MCP 的清单由底座给：读容器日志、读 ConfigMap 内容不在枚举里，说明写明拿不到什么；
// 硬调被拦下的用法回错误码 withheld（有权限的）或 permission_denied（没权限的），都不下发、都记审计
func TestMCPWithheldCode(t *testing.T) {
	h, runner := realQueryCluster(t)
	two := h.mustConnect(t, tokenLevel2)

	listed, err := two.ListTools(context.Background(), nil)
	if err != nil || len(listed.Tools) != 1 {
		t.Fatalf("清单：%v %v", listed, err)
	}
	tool := listed.Tools[0]
	raw, _ := json.Marshal(tool.InputSchema)
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	_ = json.Unmarshal(raw, &schema)
	if actions := schema.Properties["action"].Enum; slices.Contains(actions, "get_logs") || slices.Contains(actions, "get_configmap") || !slices.Contains(actions, "describe") {
		t.Errorf("枚举：%v", actions)
	}
	if _, ok := schema.Properties["tail_lines"]; ok {
		t.Error("只配读容器日志的参数应拿掉")
	}
	if _, ok := schema.Properties[clusterArgument]; !ok {
		t.Error("cluster_id 要在")
	}
	if !strings.Contains(tool.Description, "这里拿不到（不交给 AI）：容器日志、ConfigMap 内容。") {
		t.Errorf("说明：%s", tool.Description)
	}

	for _, args := range []map[string]any{
		{"action": "get_logs", "kind": "Pod", "namespace": "shop", "name": "web-1", "tail_lines": 50},
		{"action": "get_configmap", "kind": "ConfigMap", "namespace": "shop", "name": "web-config"},
		{"action": "get", "kind": "ConfigMap", "namespace": "shop", "name": "web-config"},
	} {
		result := callTool(t, two, "query_cluster", args)
		if !result.IsError || result.Meta[MetaErrorCode] != CodeWithheld || !strings.Contains(resultText(result), "不交给 AI") {
			t.Errorf("硬调 %v：isError=%v meta=%v text=%s", args, result.IsError, result.Meta, resultText(result))
		}
		if strings.Contains(resultText(result), "<REDACTED>") {
			t.Errorf("被拦下的结果里不该有内容：%s", resultText(result))
		}
	}
	one := h.mustConnect(t, tokenLevel1)
	result := callTool(t, one, "query_cluster", map[string]any{"action": "get_logs", "kind": "Pod", "namespace": "shop", "name": "web-1"})
	if !result.IsError || result.Meta[MetaErrorCode] != CodePermissionDenied {
		t.Errorf("1 级硬调读容器日志先报权限不足：meta=%v", result.Meta)
	}
	if runner.n != 0 {
		t.Errorf("被拦下的调用下发了 %d 条指令", runner.n)
	}
	entries := h.audit.all()
	if len(entries) != 4 {
		t.Fatalf("审计 %d 行，want 4", len(entries))
	}
	for i, e := range entries {
		want := CodeWithheld
		if i == 3 {
			want = CodePermissionDenied
		}
		if e.Success || e.ErrorMessage != want || e.StatusCode != 403 || e.Source != auditSource {
			t.Errorf("第 %d 行审计：%+v", i, e)
		}
	}
}
