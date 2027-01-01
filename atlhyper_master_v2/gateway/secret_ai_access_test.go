package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/service/operations"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// AI（页面提问、自动调查、MCP 用的是同一套工具）按问的人的等级走，也拿不到 Secret 的内容：哪一级、哪种写法都不下发
func TestAITools_NoSecretContentAtAnyLevel(t *testing.T) {
	bus := &giveEverything{}
	run := operations.NewCommandService(bus, noHistory{}, onlineWith{&cluster.ClusterSnapshot{}})
	reg := toolkit.NewRegistry()
	aitools.Register(reg, aitools.Deps{Commands: run, ToolTimeout: time.Second})
	tool, ok := reg.Lookup("query_cluster")
	if !ok {
		t.Fatal("没有 query_cluster")
	}
	for level := middleware.RoleMember; level <= middleware.RoleAdmin; level++ {
		allow := func(p string) bool { return middleware.Allowed(level, middleware.Permission(p)) }
		for _, args := range []map[string]string{
			{"action": "get_secret", "kind": "Secret", "namespace": "ops", "name": "app"},
			{"action": "get", "kind": "Secret", "namespace": "ops", "name": "app"},
			{"action": "describe", "kind": "Secret", "namespace": "ops", "name": "app"},
			{"action": "list", "kind": "Secret", "namespace": "ops"},
			{"action": "get_configmap", "kind": "Secret", "namespace": "ops", "name": "app"},
		} {
			raw, _ := json.Marshal(args)
			out, err := tool.Call(context.Background(), "c1", allow, raw)
			if err == nil || strings.Contains(out, contentPlaceholder) || len(bus.seen) != 0 {
				t.Errorf("%d 级 %s：err = %v，下发了 %v", level, raw, err, bus.seen)
			}
		}
	}
	// 绕过工具、直接以 AI 的来源下发也不行
	if _, err := run.CreateCommand(context.Background(), &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionGetSecret, Source: command.SourceAI, TargetNamespace: "ops", TargetName: "app"}); err == nil || len(bus.seen) != 0 {
		t.Errorf("来源 AI 读 Secret：err = %v，下发了 %v", err, bus.seen)
	}
}
