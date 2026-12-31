package insight

// 最近一次发布之后（与变更、服务清单同一份）：还没好的做标题，其余的补在后面
const (
	CodeServiceReleaseSlower      = "service.release_slower"       // {at, minutes, metric, beforeMs, afterMs}：metric 是 P95 / P99，beforeMs 是发布前 minutes 分钟的
	CodeServiceReleaseSlowerUsual = "service.release_slower_usual" // {at, afterMs, usualMs}：发布前没有请求可比，拿平时的上沿说（P99）
	CodeServiceReleaseErrors      = "service.release_errors"       // {at, afterPct, usualPct}
	CodeServiceReleaseGone        = "service.release_gone"         // {at, minutes, beforePerMin, afterPerMin}：请求几乎没了
	CodeServiceReleaseRecovered   = "service.release_recovered"    // {at}：那次发布后变差过，已经好了
	CodeServiceReleaseUnclear     = "service.release_unclear"      // {at}：那次发布后变差过，现在的请求太少，看不出好了没有
	CodeServiceReleaseWatching    = "service.release_watching"     // {at, minutes}：刚发布几分钟，还在看
	CodeServiceReleaseUnread      = "service.release_unread"       // {}：最近一次发布之后有没有变差，没查到
	CodeServiceReleaseAlready     = "service.release_already"      // {at}：那次发布之前就在变差，之后没有更差
	CodeServiceReleaseFixed       = "service.release_fixed"        // {at}：那次发布之前就在变差，之后好了

	// 总览「值得看一眼」
	CodeWatchReleaseSlower      = "watch.release_slower"       // {at, metric, beforeMs, afterMs}
	CodeWatchReleaseSlowerUsual = "watch.release_slower_usual" // {at, afterMs, usualMs}
	CodeWatchReleaseErrors      = "watch.release_errors"       // {at, afterPct, usualPct}
	CodeWatchReleaseGone        = "watch.release_gone"         // {at, beforePerMin, afterPerMin}

	// 总览最上面那几句：发布之后变差的点名，还说不准的写几个
	CodeBriefScopeBut      = "brief.scope_but"      // {services, hosts, nodes}：排在几处不一样的后面，说其余的都和平时一样
	CodeBriefReleaseSlower = "brief.release_slower" // {name}
	CodeBriefReleaseErrors = "brief.release_errors" // {name}
	CodeBriefReleaseGone   = "brief.release_gone"   // {name}
	CodeBriefReleaseWorse  = "brief.release_worse"  // {name, count}：几个服务发布后变差了，先点一个
	CodeBriefUnsure        = "brief.unsure"         // {count}：几个服务还说不准

	// 服务页那一句：几个正常、几个还说不准
	CodeServicesOKSome = "services.ok_some" // {ok}：几个正常（另有还说不准的，后面写）
	CodeServicesUnsure = "services.unsure"  // {count}：几个还说不准

	CodeMapReleaseWorse = "map.release_worse" // {count, first}：几个服务发布之后变差了，还没好
)
