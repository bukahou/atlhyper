package apm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// conformance.go 接入体检：Agent 每 ConformanceInterval 一次、按最近 ConformanceWindow 自查各服务报了哪些属性与指标，
// 结果随快照带给主控；主控按约定名对照表判「有 / 旧名 / 缺 / 不适用」（判定只在主控的 conformance 包里）。
//
// 只带名字（资源属性、段属性的键，指标名与它在哪张表），⛔ 不带段属性、日志属性的值；资源属性只另带认代码来源要的
// 四样值（仓库地址、提交、版本、容器名，每样最多 ConformanceValuesLimit 个不同的）。

const (
	// ConformanceInterval 自查的间隔
	ConformanceInterval = 10 * time.Minute
	// ConformanceWindow 自查看最近多久
	ConformanceWindow = 15 * time.Minute
	// ConformanceKeysLimit 每个服务每组名字（资源属性键、每种段的段属性键、指标名）最多带几个
	ConformanceKeysLimit = 200
	// ConformanceServicesLimit 一次自查最多带几个服务
	ConformanceServicesLimit = 500
	// ConformanceResend 内容没变时，隔多久照样带一次完整结果（主控重启后靠它接上）
	ConformanceResend = 10 * time.Minute
	// ConformanceValuesLimit 每个服务每样资源属性的值（仓库地址、提交、版本、容器名）最多带几个不同的
	ConformanceValuesLimit = 3
)

// 指标在哪张表（= 指标的类型）
const (
	MetricTypeSum       = "sum"       // 求和 / 上下计数（Counter、UpDownCounter）
	MetricTypeGauge     = "gauge"     // 仪表
	MetricTypeHistogram = "histogram" // 直方图
)

// ConformanceReport 一次自查的结果。Full 为假时只有查的时刻与摘要（内容与上次带的完整结果相同），Services 为空
type ConformanceReport struct {
	// CheckedAt 这次自查查完的时刻；零值 = Agent 还没查完第一次
	CheckedAt     time.Time `json:"checkedAt"`
	WindowMinutes int       `json:"windowMinutes"`
	// Digest 内容的摘要（不含时刻）：主控据此认出「只带时刻」的那几份与它手里的完整结果是不是同一份
	Digest   string               `json:"digest,omitempty"`
	Full     bool                 `json:"full,omitempty"`
	Services []ServiceConformance `json:"services,omitempty"`
}

// ServiceConformance 一个服务（命名空间，服务名，环境）在时间窗里报了什么
type ServiceConformance struct {
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	Environment string `json:"environment"`
	// CheckedAt 这一份单独查的时刻：主控把「立刻重查」的结果并进整份时填；零 = 与整份同时查的（Agent 不填）
	CheckedAt time.Time `json:"checkedAt,omitzero"`

	// ResourceKeys 资源属性的键（并集，按名字排序，最多 ConformanceKeysLimit 个）
	ResourceKeys []string `json:"resourceKeys"`
	// SpanKinds 各种段（Server / Client / …）的段数与段属性的键
	SpanKinds []ConformanceSpanKind `json:"spanKinds"`
	// ErrorSpans 状态为 Error 的段数；ExceptionEvents 带异常事件的段数
	ErrorSpans      int64 `json:"errorSpans"`
	ExceptionEvents int64 `json:"exceptionEvents"`
	// VersionSpans 带 service.version 的段数；VersionFromImage 其中版本与镜像标签相同的（采集器补的）
	VersionSpans     int64 `json:"versionSpans"`
	VersionFromImage int64 `json:"versionFromImage"`

	// Logs 日志条数；LogsWithTrace 带 TraceId 的；LogExceptions 带 SpanId、WARN 及以上、带 exception.* 属性的
	Logs          int64 `json:"logs"`
	LogsWithTrace int64 `json:"logsWithTrace"`
	LogExceptions int64 `json:"logExceptions"`

	// 代码来源与落点：时间窗里这几个资源属性的不同取值（去掉空串、按字面排序，各最多 ConformanceValuesLimit 个）。
	// 旧版 Agent 不带（nil）：键在 ResourceKeys 里而值为 nil 时是「不知道」，⛔ 不当成没报
	VCSRepositories []string `json:"vcsRepositories,omitempty"`
	VCSRevisions    []string `json:"vcsRevisions,omitempty"`
	Versions        []string `json:"versions,omitempty"`
	Containers      []string `json:"containers,omitempty"`

	// Metrics 指标名与类型（在哪张表；按名字排序，最多 ConformanceKeysLimit 个）
	Metrics []ConformanceMetric `json:"metrics"`
	// Metered 应用自己数的请求与收到的链路；应用没有报请求指标、旧版 Station 不带
	Metered *MeteredRequests `json:"metered,omitempty"`
	// Truncated 有一组名字到了上限、没带全
	Truncated bool `json:"truncated,omitempty"`
}

// ConformanceSpanKind 一种段：段数与段属性的键（并集，按名字排序）
type ConformanceSpanKind struct {
	Kind  string   `json:"kind"`
	Spans int64    `json:"spans"`
	Keys  []string `json:"keys"`
}

// ConformanceMetric 一个指标名与它的类型（MetricType*）
type ConformanceMetric struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// SpanKeys 某种段的段属性键；没有这种段为 nil
func (s *ServiceConformance) SpanKeys(kind string) []string {
	for _, k := range s.SpanKinds {
		if k.Kind == kind {
			return k.Keys
		}
	}
	return nil
}

// ConformanceDigest 一组结果的摘要（不含时刻）：内容相同摘要就相同
func ConformanceDigest(services []ServiceConformance) string {
	b, err := json.Marshal(services)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
