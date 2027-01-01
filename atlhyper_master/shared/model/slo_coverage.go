package model

// 一档窗口里入口的读数纳入了哪几个后端

// 后端没算进读数的原因（SLOMissingBackend.Reason）
const (
	SLOBackendZeroTraffic = "zero_traffic" // 这段时间有它的样本，请求数没有增加（看到了零流量）
	SLOBackendNoSamples   = "no_samples"   // 这段时间一个样本都没有（没采到）
)

// 读数的口径（SLOBackendCoverage.Basis）
const (
	SLOBasisAllBackends      = "all_backends"      // 应有的后端都看到了（没算进的只是没有请求）：读数就是整个入口的
	SLOBasisObservedBackends = "observed_backends" // 有后端一个样本都没有：读数只是已观测的后端的，⛔ 不能当成整个入口安全
)

// SLOBackendCoverage 一档窗口里入口的读数纳入了几个后端（计算规则不变：按出现的后端合起来算，这里只说明算进了谁）
type SLOBackendCoverage struct {
	Window string `json:"window"` // 1h / 6h / 24h / 3d / 7d
	// Included 这段时间有请求、算进读数的后端个数
	Included int `json:"included"`
	// Expected 入口背后应有的后端个数（路由映射里这个域名的后端，与入口读数合并的是同一组）
	Expected int `json:"expected"`
	// Missing 没算进读数的后端与原因（没有时为空）
	Missing []SLOMissingBackend `json:"missing"`
	// Basis 读数的口径（SLOBasis*）
	Basis string `json:"basis"`
	// Unattributed 这段时间有请求、但不在任何入口路由里的后端个数（归不到域名，不算进任何入口）
	Unattributed int `json:"unattributed"`
}

// SLOMissingBackend 一个没算进读数的后端
type SLOMissingBackend struct {
	ServiceKey string `json:"serviceKey"`
	// Namespace / ServiceName 它是哪个服务（页面写名字用）；路由里只有编号、认不出服务时为空串
	Namespace   string `json:"namespace"`
	ServiceName string `json:"serviceName"`
	Reason      string `json:"reason"` // SLOBackend*
}
