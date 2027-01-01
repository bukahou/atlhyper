package tools

import (
	"context"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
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
	inv.Allow, inv.Ceiling = allow, toolkit.S1Content                             // 字段级的内容按同一个权限判（四个通道的上限都是内容档）
	inv.Offered = func(name string) bool { _, ok := reg.Lookup(name); return ok } // 结果里点名别的工具：这份注册表就是清单
	return t.Call(toolkit.WithInvocation(ctx, inv), clusterID, allow, []byte(params))
}
