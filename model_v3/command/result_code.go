package command

import "slices"

// 指令失败的类别（Result.Code）。Master 按它决定状态码与界面提示，⛔ 不比较 Error 文字；
// Error 是执行方的原始错误，只进日志。
const (
	CodeNotConfigured = "not_configured" // 执行方缺少所需的数据源（如没有接入 ClickHouse）
	CodeInvalidParams = "invalid_params" // 参数格式或取值不合法
	CodeTimeout       = "timeout"        // 执行超时
	CodeUnavailable   = "unavailable"    // 数据源连不上（拒绝连接、域名解析失败）
	CodeRejected      = "rejected"       // 执行方守门拒绝（来源、集群或目标不被允许），未执行
	CodeForbidden     = "forbidden"      // K8s 拒绝：执行方的服务账号没有这项操作的权限
	CodeNotFound      = "not_found"      // 要读的对象不存在（K8s 的 NotFound）
	CodeWithheld      = "withheld"       // 内容是 AtlHyper 自己的凭据，谁都不给看（cluster.IsOwnSecret），没有交出去
	// CodeOwnWorkload 要换镜像、改副本数的是 AtlHyper 自己的工作负载（cluster.IsOwnWorkload）：去部署清单里改，未执行
	CodeOwnWorkload = "own_workload"
	// CodeTargetReplaced 写之前核对：对象已被删掉、又建了同名的（UID 不是指令期望的），未执行
	CodeTargetReplaced = "target_replaced"
	// CodeTargetChanged 写之前核对：对象的设定在下发之后被改过（generation 不是指令期望的），未执行
	CodeTargetChanged = "target_changed"
	// CodeWriteUnverified 写没写上分不清（写请求没等到答复、回读确认不了，或对象上记着更晚的指令）：没有再写。
	// ⛔ 不能当成「没执行」：主控按结果未知处理
	CodeWriteUnverified = "write_unverified"
	CodeFailed          = "failed" // 其他失败
)

// ResultCodes 全部失败类别（规格里的 ObserveFailureCode 枚举与它核对）
var ResultCodes = []string{CodeNotConfigured, CodeInvalidParams, CodeTimeout, CodeUnavailable, CodeRejected, CodeForbidden, CodeNotFound, CodeWithheld, CodeOwnWorkload,
	CodeTargetReplaced, CodeTargetChanged, CodeWriteUnverified, CodeFailed}

// IsKnownResultCode 是否为已定义的失败类别。旧版 Agent 不带类别，不认识的类别都按 CodeFailed 处理
func IsKnownResultCode(code string) bool {
	return slices.Contains(ResultCodes, code)
}
