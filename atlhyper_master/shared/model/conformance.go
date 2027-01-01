package model

// conformance.go 接入体检的接口响应（判定在 atlhyper_master/onboard/conformance，这里只有形状）。
// 每一项只给代码与参数，说法由页面按代码取。

// 体检的状态（ConformanceView.status / ConformanceListView.status）
const (
	ConformanceStatusOK                  = "ok"                   // 有结果
	ConformanceStatusUnsupported         = "unsupported"          // 这个集群的 Agent 还不支持体检（旧版 Agent）
	ConformanceStatusPending             = "pending"              // Agent 支持，结果还没到（第一次自查没查完，或主控刚重启）
	ConformanceStatusNoOTel              = "no_otel"              // 这个集群没有链路数据（Agent 没接 ClickHouse）
	ConformanceStatusNotSeen             = "not_seen"             // 最近一次自查的时间窗里没有这个服务的链路
	ConformanceStatusEnvironmentRequired = "environment_required" // 这个服务有几个环境，先选一个
)

// 一项的等级（汇总与排序按它）
const (
	ConformanceGradeOK            = "ok"
	ConformanceGradeLegacy        = "legacy"
	ConformanceGradeMissing       = "missing"
	ConformanceGradeNotApplicable = "not_applicable"
)

// 说明的依据：标准里的规定，还是 AtlHyper 自己的约定（不是标准）
const (
	ConformanceBasisSemconv  = "semconv"
	ConformanceBasisAtlHyper = "atlhyper"
)

// ConformanceView 一个服务的接入体检
type ConformanceView struct {
	Status string `json:"status"`
	// CheckedAt 结果是哪次自查的（RFC 3339，UTC）；没有结果时为空串
	CheckedAt  string            `json:"checkedAt"`
	Window     ConformanceWindow `json:"window"`
	Convention string            `json:"convention"`
	// Service 体检的是哪个服务（status 为 ok 时有）
	Service *ConformanceServiceRef `json:"service,omitempty"`
	// Environments 这个服务在时间窗里的几个环境（status 为 environment_required 时有）
	Environments []string                `json:"environments"`
	Items        []ConformanceItem       `json:"items"`
	Unrecognized ConformanceUnrecognized `json:"unrecognized"`
	Summary      ConformanceSummary      `json:"summary"`
	// Truncated Agent 带的名字有一组到了上限（ConformanceKeysLimit），没带全
	Truncated bool `json:"truncated"`
	// Limits 页面说法里的几个数
	Limits ConformanceLimits `json:"limits"`
}

// ConformanceLimits 体检用到的几个后端参数（页面说法里的数按它填）
type ConformanceLimits struct {
	IntervalMinutes   int `json:"intervalMinutes"`   // Agent 多久自查一次（分钟）
	KeysLimit         int `json:"keysLimit"`         // 每组名字最多带几个（truncated 时说「每组只看了前几个」）
	UnrecognizedLimit int `json:"unrecognizedLimit"` // 「收到了但不认识的名字」最多列几个
}

// ConformanceWindow 自查看最近几分钟
type ConformanceWindow struct {
	Minutes int `json:"minutes"`
}

// ConformanceServiceRef 服务（命名空间，服务名，环境）
type ConformanceServiceRef struct {
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	Environment string `json:"environment"`
}

// ConformanceItem 一个检查项
type ConformanceItem struct {
	// Key 检查项：约定名（如 deployment.environment.name）或一组属性的代码（http、rpc、db、peer、messaging、exception、logs、runtime）
	Key   string `json:"key"`
	Group string `json:"group"` // resource / spans / errors / logs / metrics
	// State 细的状态：present / legacy / missing / not_applicable；异常为 span_event / log_record / status_only；运行时另有 type_mismatch
	State string `json:"state"`
	Grade string `json:"grade"` // ConformanceGrade*
	// Seen 收到了的约定名（现行名与旧名）
	Seen []string `json:"seen"`
	// Wanted 现行约定里该有、没收到的名字（缺的，或只收到旧名的）
	Wanted []string `json:"wanted"`
	// Source 版本从哪来：app（应用自报）/ collector（与镜像标签相同：采集器从镜像补的）
	Source string `json:"source,omitempty"`
	// Affects 缺了（或只有旧名）会失效的功能（代码列表）
	Affects []string          `json:"affects"`
	Notes   []ConformanceNote `json:"notes"`
}

// ConformanceNote 一条说明：代码、依据（标准 / AtlHyper 自己的约定）与参数
type ConformanceNote struct {
	Code   string            `json:"code"`
	Basis  string            `json:"basis"`
	Params map[string]string `json:"params,omitempty"`
}

// ConformanceUnrecognized 收到了但 AtlHyper 不认识的名字（旧到对照表里没有的、不在约定里的、类型不对的指标）。
// 名字只给有 traces.read 的人（与链路属性同级）；没有时 hidden 为真、names 为空，count 照给
type ConformanceUnrecognized struct {
	Hidden    bool              `json:"hidden"`
	Count     int               `json:"count"`
	Names     []ConformanceName `json:"names"`
	Truncated bool              `json:"truncated"`
}

// ConformanceName 一个不认识的名字与原因（deprecated 旧名 / custom 不在约定里 / type_mismatch 指标类型不对）
type ConformanceName struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ConformanceSummary 各等级的项数
type ConformanceSummary struct {
	Present       int `json:"present"`
	Legacy        int `json:"legacy"`
	Missing       int `json:"missing"`
	NotApplicable int `json:"notApplicable"`
}

// ConformanceListView 全部服务的接入体检一览
type ConformanceListView struct {
	Status     string            `json:"status"`
	CheckedAt  string            `json:"checkedAt"`
	Window     ConformanceWindow `json:"window"`
	Convention string            `json:"convention"`
	// Rows 有缺的、或有只报了旧名的服务，一个一行：缺的项多的在前，再按旧名多少、命名空间、服务名、环境
	Rows []ConformanceRow `json:"rows"`
	// Complete 该报的都报了的服务（没有缺，也没有旧名）
	Complete []ConformanceRow `json:"complete"`
	// Keys 各检查项缺了或只有旧名的服务数（「哪些服务还没报环境 / 版本」）；没有缺也没有旧名的项不列
	Keys []ConformanceKeyCount `json:"keys"`
	// Limits 页面说法里的几个数
	Limits ConformanceLimits `json:"limits"`
}

// ConformanceRow 一览的一行
type ConformanceRow struct {
	Namespace   string             `json:"namespace"`
	Name        string             `json:"name"`
	Environment string             `json:"environment"`
	Summary     ConformanceSummary `json:"summary"`
	// Missing / Legacy 缺的、只有旧名的检查项（Key）
	Missing      []string `json:"missing"`
	Legacy       []string `json:"legacy"`
	Unrecognized int      `json:"unrecognized"`
}

// ConformanceKeyCount 一个检查项缺了与只有旧名的服务数
type ConformanceKeyCount struct {
	Key     string `json:"key"`
	Missing int    `json:"missing"`
	Legacy  int    `json:"legacy"`
}
