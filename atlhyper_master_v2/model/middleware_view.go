package model

// 中间件页直接照着画的几样：一共用了多少、仪表、出过的事。各实例的数在 MiddlewareInstance 里，这里是整套的

// MiddlewareLoad 应用一共怎么用这一套：次数相加，失败照次数算
type MiddlewareLoad struct {
	PerSecond float64 `json:"perSecond"`
	ErrorPct  float64 `json:"errorPct"`
	// SlowestP95Ms 最慢的那个服务的 P95：几个服务的 P95 合不成一个
	SlowestP95Ms float64 `json:"slowestP95Ms"`
}

// MiddlewareGaugeNote 仪表下面要写明的一件事
type MiddlewareGaugeNote string

const (
	MiddlewareGaugePlain  MiddlewareGaugeNote = ""
	MiddlewareGaugeEvicts MiddlewareGaugeNote = "evicts" // 内存满了会自己淘汰旧的
	// MiddlewareGaugeEvictsFull 会自己淘汰、现在也占得很满：不算事
	MiddlewareGaugeEvictsFull MiddlewareGaugeNote = "evicts_full"
	MiddlewareGaugeRefuses    MiddlewareGaugeNote = "refuses" // 内存满了再写就报错
	MiddlewareGaugeCache      MiddlewareGaugeNote = "cache"   // 放的是缓存，用满是正常的
)

// MiddlewareGauge 一套的一个仪表。Key 与曲线同一个叫法（model_v3/middleware 的 Curve*）
type MiddlewareGauge struct {
	Key string `json:"key"`
	// Pod 是哪个实例的：几个里占得最满的、命中率最低的那一个；说的是整套的为空串
	Pod   string   `json:"pod"`
	Value float64  `json:"value"` // memory、storage 是字节，connections 是个数，hitPct 是百分比
	Limit *float64 `json:"limit"` // 没有上限、说不出上限为 null
	// Fill 画到几成（0–100）；没有上限为 null
	Fill *float64 `json:"fill"`
	// Tone 与各样不对同一次判断：占得满不等于有事
	Tone Tone                `json:"tone"`
	Note MiddlewareGaugeNote `json:"note"`
}

// MiddlewareIncident 这一套出过的一起事件
type MiddlewareIncident struct {
	ID string `json:"id"`
	// Problem 最要紧的那一样，与 MiddlewareFinding 的 code 同一套；不记得为空串
	Problem    string  `json:"problem"`
	StartedAt  string  `json:"startedAt"`
	ResolvedAt *string `json:"resolvedAt"` // 还没好为 null
}
