package correlator

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// Fingerprint 依赖图的拓扑指纹：节点与边相同的两张图指纹相同。
//
// 不含构建时间，也不受节点 / 边的排列顺序影响 —— 依赖图每份快照都重建一次，
// 调用方用指纹判断拓扑是否真的变了。calls 边的「最近没调用」算在内（只在跨过查询窗口时变），
// 最后见到的时刻不算（每轮都在变，算进来图快照就每轮重存）。
func Fingerprint(graph *aiops.DependencyGraph) string {
	lines := make([]string, 0, len(graph.Nodes)+len(graph.Edges))
	for key, node := range graph.Nodes {
		lines = append(lines, fmt.Sprintf("n\x00%s\x00%s\x00%s\x00%s\x00%s",
			key, node.Type, node.Namespace, node.Name, sortedPairs(node.Metadata)))
	}
	for _, edge := range graph.Edges {
		line := fmt.Sprintf("e\x00%s\x00%s\x00%s\x00%g", edge.From, edge.To, edge.Type, edge.Weight)
		if edge.Idle {
			line += "\x00idle"
		}
		lines = append(lines, line)
	}
	sort.Strings(lines)

	hash := sha256.New()
	for _, line := range lines {
		hash.Write([]byte(line))
		hash.Write([]byte{'\n'})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func sortedPairs(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	pairs := make([]string, 0, len(m))
	for k, v := range m {
		pairs = append(pairs, k+"="+v)
	}
	sort.Strings(pairs)
	return strings.Join(pairs, ",")
}
