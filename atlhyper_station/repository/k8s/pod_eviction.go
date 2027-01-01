package k8s

import "strings"

// kubelet 因为节点缺资源赶走 Pod 时写的原因（kubelet 的 eviction 包里固定的格式）：
//
//	The node was low on resource: ephemeral-storage. Threshold quantity: …
//
// K8s 没有把缺的是哪样另放一个字段，Pod 身上只有这一句。只认开头与后面这几个名字，对不上就不给 —— 只用来写原因，不拿它决定任何事
const nodeLowPrefix = "The node was low on resource: "

// starvedResources kubelet 会为之赶走 Pod 的几样资源
var starvedResources = map[string]bool{"memory": true, "ephemeral-storage": true, "inodes": true, "pids": true}

// starvedResource 节点缺的是哪样；不是因为节点缺（Pod 超过了自己的上限）、或认不出时为空串
func starvedResource(message string) string {
	rest, ok := strings.CutPrefix(message, nodeLowPrefix)
	if !ok {
		return ""
	}
	name, _, ok := strings.Cut(rest, ". ")
	if !ok || !starvedResources[name] {
		return ""
	}
	return name
}
