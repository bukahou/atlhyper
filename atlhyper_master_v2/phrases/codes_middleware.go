package phrases

// 中间件页（随清单一起给，不单独取）
const (
	CodeMiddlewareNone        = "middleware.none"         // {}：在看，一套都没有认出来
	CodeMiddlewareNotReported = "middleware.not_reported" // {}：Station 没有报这一项
	CodeMiddlewareOff         = "middleware.off"          // {}：自动采集关着
	CodeMiddlewareTrouble     = "middleware.trouble"      // {system, middlewareStatus}：最要紧的那一套怎样了
	CodeMiddlewareMore        = "middleware.more"         // {count}：另有几套也有事
	CodeMiddlewareFine        = "middleware.fine"         // {count}：有数的几套都正常
	CodeMiddlewareNoneRead    = "middleware.none_read"    // {count}：认出来几套，都没有它自己的数
	CodeMiddlewareUnread      = "middleware.unread"       // {count}：另有几套没有它自己的数
	CodeMiddlewareOnlyTraces  = "middleware.only_traces"  // {count}：一套都没有认出来，几处只从链路里看得到
	CodeMiddlewareMoreTraces  = "middleware.more_traces"  // {count}：另有几处只从链路里看得到
)
