package mcpserver

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// dataKinds 权限 → 它在允许页上叫什么，按页面写出来的先后。开放的工具用到的权限都要在这里（visible_test.go 核对）
var dataKinds = []struct {
	permission string
	kind       model.MCPDataKind
}{
	{toolkit.PermAIOpsRead, model.MCPSeesIncidents},
	{toolkit.PermClusterRead, model.MCPSeesCluster},
	{toolkit.PermEventsRead, model.MCPSeesK8sEvents},
	{toolkit.PermMetricsRead, model.MCPSeesMetrics},
	{toolkit.PermAPMSummaryRead, model.MCPSeesServices},
	{toolkit.PermSLORead, model.MCPSeesSLO},
	{toolkit.PermLogsRead, model.MCPSeesLogs},
	{toolkit.PermTracesRead, model.MCPSeesTraces},
	{toolkit.PermWorkloadEnvRead, model.MCPSeesEnvValues},
	{toolkit.PermCommandsRead, model.MCPSeesOperations},
	{toolkit.PermCodeRead, model.MCPSeesCommits},
	{toolkit.PermPodLogsRead, model.MCPSeesContainerLogs},
	{toolkit.PermAIAnalyze, model.MCPSeesInvestigations},
}

// VisibleTo 这一级经 MCP 看得到哪几样：开放的工具里，权限够、又不超过 MCP 敏感上限的那些用法
func (s *Server) VisibleTo(level int) []model.MCPDataKind {
	used := permissionsInUse(s.cfg.Tools, s.exposed)
	kinds := []model.MCPDataKind{}
	for _, d := range dataKinds {
		if used[d.permission] && s.cfg.Allowed(level, d.permission) {
			kinds = append(kinds, d.kind)
		}
	}
	return kinds
}

// permissionsInUse 开放的工具在 MCP 上用得到的权限（超过敏感上限的用法不算：不会执行）
func permissionsInUse(registry *toolkit.Registry, names []string) map[string]bool {
	ceiling := toolbase.CeilingOf(toolbase.ChannelMCP)
	used := map[string]bool{}
	for _, name := range names {
		if tool, ok := registry.Lookup(name); ok {
			for _, c := range tool.Cases() {
				if c.Access.Sensitivity <= ceiling {
					used[c.Access.Permission] = true
				}
			}
		}
	}
	return used
}
