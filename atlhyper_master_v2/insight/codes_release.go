package insight

// 最近一次发布之后（与变更、服务清单同一份）：还没好的做标题，其余的补在后面
const (
	CodeServiceReleaseSlower      = "service.release_slower"       // {at, minutes, metric, beforeMs, afterMs}：metric 是 P95 / P99，beforeMs 是发布前 minutes 分钟的
	CodeServiceReleaseSlowerUsual = "service.release_slower_usual" // {at, afterMs, usualMs}：发布前没有请求可比，拿平时的上沿说（P99）
	CodeServiceReleaseErrors      = "service.release_errors"       // {at, afterPct, usualPct}
	CodeServiceReleaseRecovered   = "service.release_recovered"    // {at}：那次发布后变差过，已经好了
	CodeServiceReleaseUnclear     = "service.release_unclear"      // {at}：那次发布后变差过，现在的请求太少，看不出好了没有
	CodeServiceReleaseWatching    = "service.release_watching"     // {at, minutes}：刚发布几分钟，还在看
	CodeServiceReleaseUnread      = "service.release_unread"       // {}：最近一次发布之后有没有变差，没查到

	CodeMapReleaseWorse = "map.release_worse" // {count, first}：几个服务发布之后变差了，还没好
)
