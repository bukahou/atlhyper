package toolkit

import (
	"strings"

	"AtlHyper/atlhyper_master_v2/ai/llm"
)

// Ref 一次工具调用查过的对象：从工具的结构化参数取（⛔ 不解析结果文字）
type Ref struct {
	Kind      string // RefService / RefPod / RefDeployment / RefNode / RefIncident / RefIngress
	Namespace string // 集群级对象与事件为空串
	Name      string // 事件为事件编号
}

// 引用对象的种类
const (
	RefService    = "service"
	RefPod        = "pod"
	RefDeployment = "deployment"
	RefNode       = "node"
	RefIncident   = "incident"
	// RefIngress 入口：Name 为工具参数里给的域名或后端服务键（namespace/service），解析时对成域名
	RefIngress = "ingress"
)

// RefOfKind 按 K8s 的类型名（大小写不限）认对象；不在上面几种里或没有名字时 ok = false
func RefOfKind(kind, namespace, name string) (Ref, bool) {
	if name == "" {
		return Ref{}, false
	}
	switch k := strings.ToLower(kind); k {
	case RefService, RefPod, RefDeployment:
		return Ref{Kind: k, Namespace: namespace, Name: name}, true
	case RefNode:
		return Ref{Kind: k, Name: name}, true
	}
	return Ref{}, false
}

// RefsOf 这次调用查过的对象；工具没声明、参数不合格时为空
func (r *Registry) RefsOf(call *llm.ToolCall) []Ref {
	r.mu.RLock()
	t, ok := r.tools[call.Name]
	r.mu.RUnlock()
	if !ok || t.refs == nil {
		return nil
	}
	return t.refs([]byte(call.Params))
}
