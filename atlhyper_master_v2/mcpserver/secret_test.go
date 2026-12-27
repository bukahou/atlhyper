package mcpserver

import (
	"strings"
	"testing"
)

// MCP 按令牌的等级走，也拿不到 Secret 的内容：权限全有的令牌，哪种写法都不下发
func TestMCP_NoSecretContent(t *testing.T) {
	h, runner := realQueryCluster(t)
	session := h.mustConnect(t, tokenLevel2) // 这一级在测试里什么权限都有
	for _, args := range []map[string]any{
		{"action": "get_secret", "kind": "Secret", "namespace": "shop", "name": "db"},
		{"action": "get", "kind": "Secret", "namespace": "shop", "name": "db"},
		{"action": "describe", "kind": "Secret", "namespace": "shop", "name": "db"},
		{"action": "list", "kind": "Secret", "namespace": "shop"},
	} {
		if result := callTool(t, session, "query_cluster", args); !result.IsError || strings.Contains(resultText(result), "<REDACTED>") || runner.n != 0 {
			t.Errorf("%v：isError=%v 下发 %d 条 %s", args, result.IsError, runner.n, resultText(result))
		}
	}
}
