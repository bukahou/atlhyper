package apm

// attrs.go 链路与日志查询用到的 OpenTelemetry 属性名与事件名（语义约定的写法）。
//
// 查询里只引用这里的常量，⛔ 不在 SQL 或代码里另写字面量：属性名由应用侧 SDK 与采集器决定，
// 约定改名时只改这一处（与 enum.go 的枚举同一个理由）。

// 事件名
const (
	EventNameException = "exception" // span 上记录异常的事件
)

// 异常事件（以及日志属性）里的键
const (
	AttrExceptionType       = "exception.type"
	AttrExceptionMessage    = "exception.message"
	AttrExceptionStacktrace = "exception.stacktrace"
)

// 资源属性的名字见 resource_semconv.go（新旧名都认的对照表）
