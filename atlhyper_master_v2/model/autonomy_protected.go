package model

import (
	"slices"
	"strings"

	"AtlHyper/common/selfresource"
)

// systemNamespacePrefix K8s 留给系统用的命名空间前缀（官方文档：不要用 kube- 开头建自己的命名空间）：
// kube-system、kube-public、kube-node-lease 都在里面
const systemNamespacePrefix = "kube-"

// ProtectedNamespaces 一律不自动动手的命名空间：系统的、AtlHyper 自己的。白名单里写了也不行，人批准不受影响。
// 条目以 * 结尾的按前缀认，其余逐字比（只在这里定；执行前核对、设置页的提示都用它）
type ProtectedNamespaces []string

// ProtectedNamespacesWith own 是已知的 AtlHyper 自己所在的命名空间（主控的、这个集群的 Agent 的；空串不算）。
// 按约定的名字（atlhyper、atlhyper-<环境>）一直都算：旧版 Agent 不报自己在哪，同一个集群里也可能装着几套
func ProtectedNamespacesWith(own ...string) ProtectedNamespaces {
	out := ProtectedNamespaces{systemNamespacePrefix + "*", selfresource.ProductNamespace, selfresource.ProductNamespace + "-*"}
	for _, ns := range own {
		if ns != "" && !out.Contains(ns) {
			out = append(out, ns)
		}
	}
	return out
}

// Contains 这个命名空间在不在里面
func (p ProtectedNamespaces) Contains(namespace string) bool {
	return slices.ContainsFunc(p, func(entry string) bool {
		if prefix, ok := strings.CutSuffix(entry, "*"); ok {
			return strings.HasPrefix(namespace, prefix)
		}
		return namespace == entry
	})
}
