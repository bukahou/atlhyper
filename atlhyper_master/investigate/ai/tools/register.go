package tools

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

// Register 把当前部署可用的工具注册进注册表：可选依赖缺失（没配置 GitHub）的工具不注册，
// 发给模型的清单里也就没有它（⛔ 不再出现「清单里有、调用才回未启用」）
func Register(reg *toolkit.Registry, d Deps) {
	reg.Register(coreTools(d)...)
	if d.Chains != nil && d.Snapshots != nil {
		reg.Register(figureTool(d.Chains, d.Snapshots, d))
	}
	if d.CodeSources != nil {
		reg.Register(codeSourceTool(d.CodeSources))
	}
	if d.GitHub != nil {
		reg.Register(codeTools(d.GitHub, d.GitHubScope, d.CodeLocator)...)
	}
}

// coreTools 不依赖可选组件的工具
func coreTools(d Deps) []*toolkit.Tool {
	tools := overviewTools(d)
	tools = append(tools, queryClusterTool(d))
	tools = append(tools, aiopsTools(d)...)
	tools = append(tools, observeTools(d)...)
	tools = append(tools, probeTool(d))
	tools = append(tools, changesTool(d.Changes, d.Incidents, d.Snapshots))
	tools = append(tools, errorsTool(d))
	tools = append(tools, infraTools(d)...)
	tools = append(tools, platformTool(d), environmentTool(d), machineTool(d), middlewareTool(d), programsTool(d))
	tools = append(tools, serviceTools(d)...)
	return append(tools, eventHistoryTool(d.Events, d.Snapshots), adviceTool())
}

// catalog 全部工具（含可选的）；只用于列出定义与权限，处理函数不会被调用
func catalog() []*toolkit.Tool {
	return append(append(coreTools(Deps{}), figureTool(nil, nil, Deps{}), codeSourceTool(nil)), codeTools(nil, nil, nil)...)
}

// PermissionNames 全部工具可能要求的权限（给网关测试核对它们都在权限表里）
func PermissionNames() []string {
	reg := toolkit.NewRegistry()
	reg.Register(catalog()...)
	return reg.Permissions()
}
