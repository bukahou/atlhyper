package middleware

import "time"

// CallWindow 「谁在用」回看多久，与服务拓扑同一段
const CallWindow = 15 * time.Minute

// MaxCallNames 一个服务连同一处时，最多记几个库名
const MaxCallNames = 16

// Call 一个服务连一处数据库、缓存：最近 CallWindow 里调用一侧自己记下的
type Call struct {
	// Namespace、Service、Environment 调用方的身份；K8sNamespace 它实际跑在哪个 K8s 命名空间（认短主机名用），不在 K8s 里为空
	Namespace    string `json:"namespace"`
	Service      string `json:"service"`
	Environment  string `json:"environment,omitempty"`
	K8sNamespace string `json:"k8sNamespace,omitempty"`

	// System 应用写的种类（db.system.name，旧名 db.system）；Databases 用到的库名，去重，没有写的不在里面
	System    string   `json:"system"`
	Databases []string `json:"databases,omitempty"`
	// Host、Port 应用自己写的地址，照原样；没有写为空
	Host string `json:"host,omitempty"`
	Port string `json:"port,omitempty"`

	Count int64 `json:"count"`
	// Errors 标了出错的（与拓扑里数据库的错误率同一个算法）
	Errors    int64   `json:"errors,omitempty"`
	PerSecond float64 `json:"perSecond"` // 有采样时按比例估计
	AvgMs     float64 `json:"avgMs"`
	P95Ms     float64 `json:"p95Ms"`
}
