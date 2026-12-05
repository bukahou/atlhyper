package tools

import (
	"context"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
)

// testInvocation 测试里「这次调用替谁做」：经 Agent 的工具没有它不下发
func testInvocation() *toolkit.Invocation {
	return &toolkit.Invocation{UserID: 7, Issuer: "chat:conv:1:user:7", HistorySource: "ai"}
}

// execTool 取工具、校验参数、按命中的用法查权限并执行（带上下发者；底座之外的直接调用）
func execTool(ctx context.Context, reg *toolkit.Registry, clusterID string, allow toolkit.PermissionCheck, name, params string) (string, error) {
	t, ok := reg.Lookup(name)
	if !ok {
		return "", toolkit.ErrUnknownTool
	}
	inv := testInvocation()
	inv.Allow, inv.Ceiling = allow, toolkit.S2Credential // 字段级的内容按同一个权限判（通道上限现在是 S2）
	return t.Call(toolkit.WithInvocation(ctx, inv), clusterID, allow, []byte(params))
}
