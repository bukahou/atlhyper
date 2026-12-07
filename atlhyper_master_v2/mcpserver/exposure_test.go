package mcpserver

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	aitools "AtlHyper/atlhyper_master_v2/ai/tools"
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
	tools, err := exposedFor(registry, base, exposedTools, func(string) bool { return true })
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

// 读探测结果的 query_probes 注册进了工具表，但不在开放名单里：MCP 上看不到（开放只看名单，不看注册了什么）
func TestExposedTools_ProbesStayOut(t *testing.T) {
	if slices.Contains(exposedTools, "query_probes") {
		t.Fatal("query_probes 不应在开放名单里")
	}
	registry, base := catalogBase(t)
	if _, ok := registry.Lookup("query_probes"); !ok {
		t.Fatal("query_probes 应已注册进工具表")
	}
	tools, err := exposedFor(registry, base, exposedTools, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.tool.Name() == "query_probes" {
			t.Error("query_probes 出现在 MCP 上")
		}
	}
}
