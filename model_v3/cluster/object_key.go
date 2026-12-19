package cluster

// ObjectKey 一个 K8s 对象的完整身份「K8s 命名空间/类型/名字」；三项缺一为空串。同一份快照里比对象用它；
// 跨时间比（删掉重建的同名对象）还要比 UID（各工作负载摘要的 UID）
func ObjectKey(k8sNamespace, kind, name string) string {
	if k8sNamespace == "" || kind == "" || name == "" {
		return ""
	}
	return k8sNamespace + "/" + kind + "/" + name
}
