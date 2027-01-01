package query

import (
	"strings"
	"testing"
)

// fillSystemInfo 的 uname 查询原本没有任何时间过滤：ORDER BY TimeUnix DESC LIMIT 1
// 无法用主键（TimeUnix 排在 Map 列之后），于是扫全部 7 天分区（实测 128,789 行 / 45 MiB，
// 每 30s × 每节点 × 每 agent）。uname 每 15s 上报一次，15 分钟窗口必有值。
func TestUnameQuery_HasTimeWindow(t *testing.T) {
	if !strings.Contains(unameQuery, "TimeUnix >= now() - INTERVAL 15 MINUTE") {
		t.Fatalf("uname 查询必须带 15 分钟时间窗，否则扫全部分区:\n%s", unameQuery)
	}
	if !strings.Contains(unameQuery, "node_uname_info") || !strings.Contains(unameQuery, "LIMIT 1") {
		t.Fatalf("uname 查询主体不应改变:\n%s", unameQuery)
	}
}
