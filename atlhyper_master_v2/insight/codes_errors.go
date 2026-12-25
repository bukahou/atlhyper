package insight

// 错误页。清单（Codes）在 codes.go
const (
	CodeErrorsNone  = "errors.none"  // {}：这段时间没有出错
	CodeErrorsSome  = "errors.some"  // {kinds, occurrences}：几种、共几次
	CodeErrorsFresh = "errors.fresh" // {n}：几种是新出现的（与页面的筛选、卡片同一个数）
	// CodeErrorsFreshClient {n, client}：几种是新出现的，其中几种是调用方的问题
	CodeErrorsFreshClient = "errors.fresh_client"
	CodeErrorsBack        = "errors.back"   // {n, quietHours}：几种是停了一阵又出现的
	CodeErrorsRising      = "errors.rising" // {n, factor, days}：几种比过去几天同一时段多了几倍以上
	CodeErrorsCalm        = "errors.calm"   // {}：都是老问题，次数和平时差不多
	CodeErrorsOld         = "errors.old"    // {}：都是老问题（这段时间超过一天，不比同一时段，次数说不出）
	CodeErrorsTop         = "errors.top"    // {service, pct}：出现最多的服务占多少
	CodeErrorsClient      = "errors.client" // {kinds, occurrences}：其中几种是调用方的问题（4xx、被退回），不算服务出错
)
