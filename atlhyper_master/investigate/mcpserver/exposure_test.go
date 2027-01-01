package mcpserver

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
)

func catalogBase(t *testing.T) (*toolkit.Registry, toolbase.Base) {
	t.Helper()
	registry := toolkit.NewRegistry()
	aitools.Register(registry, aitools.Deps{}) // 只取定义，处理函数不会被调用
	base, err := toolbase.NewToolBase(registry, &auditRecorder{}, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return registry, base
}

// 真实的开放名单对着真实的工具目录核对：每个都已注册、都是只读、在 MCP 上至少一种用法可用、参数里没有 cluster_id；
// 有全部权限的一级看得到名单里的每一个
func TestExposedTools_ResolveAgainstRealCatalog(t *testing.T) {
	registry, base := catalogBase(t)
	if err := checkExposedTools(registry, base, exposedTools); err != nil {
		t.Fatal(err)
	}
	tools, _, err := exposedFor(registry, base, exposedTools, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != len(exposedTools) {
		t.Fatalf("解析出 %d 个, want %d", len(tools), len(exposedTools))
	}
}

// 会调大模型并写报告的 analyze_incident 不是只读：不在名单里，硬加进去启动也会失败
func TestExposedTools_AnalyzeIncidentStaysOut(t *testing.T) {
	if slices.Contains(exposedTools, "analyze_incident") {
		t.Fatal("analyze_incident 不应在开放名单里")
	}
	registry, base := catalogBase(t)
	if err := checkExposedTools(registry, base, []string{"analyze_incident"}); err == nil {
		t.Error("analyze_incident 不是只读，开放它应失败")
	}
}

// 新开放的几个只读查询都在名单里；读代码的 github_* 与会调大模型的 analyze_incident 不在
func TestExposedTools_ReadOnlyQueriesOpenedCodeAndAnalysisStayOut(t *testing.T) {
	for _, name := range openedReadOnly {
		if !slices.Contains(exposedTools, name) {
			t.Errorf("%s 应在开放名单里", name)
		}
	}
	for _, name := range exposedTools {
		if strings.HasPrefix(name, "github_") || name == "analyze_incident" {
			t.Errorf("%s 不应在开放名单里", name)
		}
	}
}

// openedReadOnly 变更、错误分组、节点、容量、集群底层、环境体检、外部探测、入口与服务名的对应、服务详情
var openedReadOnly = []string{"list_changes", "query_errors", "query_machines", "query_middleware", "query_nodes", "query_capacity", "query_platform", "query_environment", "query_probes", "query_routing", "query_service"}

// 真实的目录、开放名单与权限表：每一级的清单按等级（0 级没有链路、日志正文与 K8s 实时对象），新开放的 9 个每一级都有；
// 各级拿到的说明、参数说明（含 cluster_id）与用法说明里点名的工具都在这一级的清单上。
// 阳性对照：往 0 级的说明里塞一句点名 query_traces，核对要报出来
func TestMCP_ListsByLevelAndNamesOnlyListedTools(t *testing.T) {
	h := newIncidentHarness(t)
	level0 := []string{"get_cluster_overview", "get_cluster_risk", "get_entity_detail", "get_event_history", "get_incident", "get_recent_incidents",
		"list_changes", "list_clusters", "query_capacity", "query_environment", "query_errors", "query_machines", "query_middleware", "query_nodes", "query_platform", "query_probes", "query_routing", "query_service", "query_slo"}
	upper := slices.Sorted(slices.Values(append(slices.Clone(level0), "query_cluster", "query_logs", "query_traces")))
	registry, _ := catalogBase(t)
	names := registry.Names()

	for token, want := range map[string][]string{tokenLevel0: level0, tokenLevel1: upper, tokenLevel2: upper} {
		session := h.mustConnect(t, token)
		listed, err := session.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		texts := map[string]string{"instructions": session.InitializeResult().Instructions}
		var got []string
		for _, tool := range listed.Tools {
			got = append(got, tool.Name)
			schema, _ := json.Marshal(tool.InputSchema)
			texts[tool.Name] = tool.Description + "\n" + string(schema)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s 的清单：%v\n要：%v", token, got, want)
		}
		if bad := unlistedMentions(texts, names, got); len(bad) > 0 {
			t.Errorf("%s 点名了清单上没有的工具：%v", token, bad)
		}
		if token == tokenLevel0 {
			texts["query_slo"] += "具体的慢请求用 query_traces。"
			if bad := unlistedMentions(texts, names, got); len(bad) != 1 || bad[0] != "query_slo: query_traces" {
				t.Errorf("阳性对照没报出来：%v", bad)
			}
		}
	}
}

func unlistedMentions(texts map[string]string, names, listed []string) []string {
	var out []string
	for _, where := range slices.Sorted(maps.Keys(texts)) {
		for _, name := range toolkit.UnlistedMentions(texts[where], names, listed) {
			out = append(out, where+": "+name)
		}
	}
	return out
}
