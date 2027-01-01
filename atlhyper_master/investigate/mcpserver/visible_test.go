package mcpserver

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
)

// 允许页说的「它能看什么」取自真实的开放名单与权限表：每一级看得到的都列出来，看不到的不列；
// 开放的工具用到的权限都有说法（加了新权限而没写说法时这里会红）
func TestVisibleTo_FollowsTheExposedTools(t *testing.T) {
	registry, base := catalogBase(t)
	allowed := func(level int, permission string) bool {
		return middleware.Allowed(level, middleware.Permission(permission))
	}
	s, err := NewServer(Config{Tools: registry, Base: base, Authenticator: &fakeAuthenticator{}, Programs: &fakePrograms{}, Clusters: &fakeClusters{},
		Audit: &auditRecorder{}, Allowed: allowed, Levels: middleware.RoleLevels()})
	if err != nil {
		t.Fatal(err)
	}
	// 有哪些 ConfigMap（只有名字，内容不经 MCP 给）：归在「工作负载与配置」里，不单独写
	named := map[string]bool{"secret.read": true}
	for _, d := range dataKinds {
		named[d.permission] = true
	}
	for permission := range permissionsInUse(registry, exposedTools) {
		if !named[permission] {
			t.Errorf("开放的工具用到了 %s，允许页上没有它的说法", permission)
		}
	}
	everyone := []model.MCPDataKind{model.MCPSeesIncidents, model.MCPSeesCluster, model.MCPSeesK8sEvents, model.MCPSeesMetrics, model.MCPSeesServices, model.MCPSeesSLO}
	content := []model.MCPDataKind{model.MCPSeesLogs, model.MCPSeesTraces, model.MCPSeesEnvValues}
	for level, want := range map[int][]model.MCPDataKind{0: everyone, 1: slices.Concat(everyone, content), 2: append(slices.Concat(everyone, content), model.MCPSeesContainerLogs)} {
		if got := s.VisibleTo(level); !slices.Equal(got, want) {
			t.Errorf("%d 级：%v，应为 %v", level, got, want)
		}
	}
}
