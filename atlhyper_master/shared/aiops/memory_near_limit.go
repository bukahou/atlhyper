package aiops

import "time"

// MemoryNearLimit 一个工作负载里的一个容器，内存一直贴着上限（detect/aiops/memoryfill 判）：还没出事，再多用一点就会被系统终止。
// 几个 Pod 都这样的合成一条，写离上限最近的那一个
type MemoryNearLimit struct {
	// Type 工作负载的类型（deployment、statefulset、daemonset；没有上级的 Pod 是 pod）
	Type      string `json:"type"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Pod       string `json:"pod"`
	Container string `json:"container"`
	// Pods 这个工作负载里有几个 Pod 的这个容器这样
	Pods       int   `json:"pods"`
	LimitBytes int64 `json:"limitBytes"`
	// NowBytes 最近十分钟里最高用到多少；LeftBytes 离上限还差多少
	NowBytes  int64   `json:"nowBytes"`
	LeftBytes int64   `json:"leftBytes"`
	UsedPct   float64 `json:"usedPct"`
	// Since 从什么时候起一直这样；AtLeast 为真时那是开始看它的时刻，之前就可能已经这样
	Since   time.Time `json:"since"`
	AtLeast bool      `json:"atLeast"`
	// Rising 还在往上涨（最近一天里涨了上限的 1% 以上）；否则是平的
	Rising bool `json:"rising"`
}
