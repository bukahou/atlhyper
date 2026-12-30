package machine

import (
	"strings"
	"time"
	"unicode/utf8"
)

// 外面的机器上的应用（送来链路的服务）归在 K8s 里不可能有的命名空间下面：K8s 的命名空间只能有小写字母、数字与 -，
// 所以它们与集群里同名的服务永远是两个。同一个服务跑在几台机器上仍是一个：命名空间里 ⛔ 不带是哪台机器。
const (
	// OutsideNamespace 没有自己写 service.namespace 的
	OutsideNamespace = "_outside"
	outsideSep       = "."
	maxNamespace     = 63
)

// 是哪台机器写在资源的这两个属性上（OTel 约定的名字）。⛔ 只有外面的服务的才作数：集群里的应用也会写，写的是节点或 Pod
const (
	AttrHostName = "host.name"
	AttrHostID   = "host.id"
)

// OutsideNamespaceOf 应用自己写的命名空间 → 库里的。/ 是实体键的分隔，换成 _
func OutsideNamespaceOf(declared string) string {
	declared = strings.ReplaceAll(strings.TrimSpace(strings.ToValidUTF8(declared, "_")), "/", "_")
	if declared == "" {
		return OutsideNamespace
	}
	if len(declared) > maxNamespace {
		at := maxNamespace
		for !utf8.RuneStart(declared[at]) {
			at--
		}
		declared = declared[:at]
	}
	return OutsideNamespace + outsideSep + declared
}

// IsOutside 这个命名空间里的服务跑在外面的机器上
func IsOutside(namespace string) bool {
	return namespace == OutsideNamespace || strings.HasPrefix(namespace, OutsideNamespace+outsideSep)
}

// DeclaredNamespace 应用自己写的命名空间，没写的为空；不是外面的原样给回
func DeclaredNamespace(namespace string) string {
	if namespace == OutsideNamespace {
		return ""
	}
	return strings.TrimPrefix(namespace, OutsideNamespace+outsideSep)
}

// 每台机器每分钟最多收多少应用的数据（压缩前），按数据自己的时刻算：断开之后补传的，不会因为一下子到了一堆就丢掉。
// 一段链路约 500 字节，5 MB 约一万段
const (
	MaxAppTraceBytesPerMinute  = 5 << 20
	MaxAppMetricBytesPerMinute = 1 << 20
	MaxAppLogBytesPerMinute    = 1 << 20
)

// 应用的数据分三种（AppDrop.Kind）
const (
	AppTraces  = "traces"
	AppMetrics = "metrics"
	AppLogs    = "logs"
)

// AppDrop 一台机器最近一小时里超过上限、没有收的一种应用数据
type AppDrop struct {
	Machine string    `json:"machine"`
	Kind    string    `json:"kind"`
	Items   int64     `json:"items"` // 几段链路、几个指标、几条日志
	Bytes   int64     `json:"bytes"`
	LastAt  time.Time `json:"lastAt"` // 最近一个没收的是什么时候的
}
