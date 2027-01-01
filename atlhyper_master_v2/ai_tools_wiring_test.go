package atlhyper_master_v2

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/investigate/mcpserver"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/shared/model"
)

// 「按工具」一栏的清单：现在登记的都在、交报告用的单独标、没开 MCP 入口时一个也不标开放；自己的身份与链路里报的同一份
func TestOwnAITools(t *testing.T) {
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "")
	cfg := &config.AppConfig{Telemetry: config.TelemetryConfig{ServiceName: "atlhyper-controller", PodNamespace: "atlhyper-dev"}}
	names := append(mcpserver.ExposedToolNames(), "draw_figure")
	own := ownAITools(cfg, names, true, nil)
	if own.Self != (model.ServiceIdentity{Name: "atlhyper-controller", Namespace: "atlhyper-dev", Environment: "dev"}) {
		t.Errorf("自己的身份：%+v", own.Self)
	}
	byName := map[string]model.GenAIOwnTool{}
	for _, x := range own.Tools {
		byName[x.Name] = x
	}
	if len(byName) != len(names)+4 || !byName["query_cluster"].MCP || byName["draw_figure"].MCP || !byName["submit_report"].Report || byName["submit_report"].MCP {
		t.Errorf("清单：%+v", own.Tools)
	}
	if off := ownAITools(cfg, names, false, nil); slices.ContainsFunc(off.Tools, func(x model.GenAIOwnTool) bool { return x.MCP }) {
		t.Errorf("没开 MCP 入口：%+v", off.Tools)
	}
}
