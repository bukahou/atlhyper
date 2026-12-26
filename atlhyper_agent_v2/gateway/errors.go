package gateway

import (
	"errors"
	"fmt"
	"net/http"

	"AtlHyper/model_v3/agentproto"
)

// ErrMasterRejectedIdentity Master 以 401 / 403 拒绝了请求：
// 令牌缺失或无效（401），或令牌所属的集群与本 Agent 不符（403）。
//
// 与网络故障区分开：这类失败重试不会自己恢复，需要检查 AGENT_MASTER_TOKEN 与 Master 上的集群登记。
var ErrMasterRejectedIdentity = errors.New("Master 拒绝了本 Station 的身份（请检查 AGENT_MASTER_TOKEN 与 Master 上的集群登记）")

// StatusError Master 回了非预期的状态码（426 另见 ProtocolRejectedError）
type StatusError struct {
	Code   int
	Detail string // 响应体开头一小段
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("unexpected status code: %d, body: %s", e.Code, e.Detail)
}

// ResultRefusedForGood 回报的结果 Master 明说不会收下，再报也一样：指令的历史已清理（410）、不属于本集群（403）、内容不合格（400、413）等 4xx。
// 连不上、Master 出错或没存下（5xx）、令牌无效（401，补签之后就好）、限流与超时、协议版本被拒都不算
func ResultRefusedForGood(err error) bool {
	var status *StatusError
	if !errors.As(err, &status) {
		return false
	}
	switch status.Code {
	case http.StatusUnauthorized, http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return false
	}
	return status.Code >= 400 && status.Code < 500
}

// ErrMasterRejectedProtocol Master 以 426 拒绝了本 Agent 的协议版本：重试不会自己好，要升级 Agent（或先升级 Master）。
// 错误码与双方版本用 errors.As 取 *ProtocolRejectedError
var ErrMasterRejectedProtocol = errors.New("Master 拒绝了本 Station 的协议版本")

// ProtocolRejectedError Master 因协议版本拒绝时回的内容。
// 旧版 Master 回的是一句文字、没有错误码：Rejection.Code 为空，原文在 Detail
type ProtocolRejectedError struct {
	Rejection agentproto.Rejection
	Detail    string
}

func (e *ProtocolRejectedError) Error() string {
	if e.Rejection.Code == "" {
		return fmt.Sprintf("%v: HTTP 426, body: %s", ErrMasterRejectedProtocol, e.Detail)
	}
	return fmt.Sprintf("%v: %s (agent %d, master accepts %d..%d)", ErrMasterRejectedProtocol,
		e.Rejection.Code, e.Rejection.AgentVersion, e.Rejection.MinVersion, e.Rejection.MasterVersion)
}

func (e *ProtocolRejectedError) Unwrap() error { return ErrMasterRejectedProtocol }

// ErrReadsUnsupported Master 是旧版，不认识只取只读指令的那种长轮询：只读指令照旧和别的一起一条一条取
var ErrReadsUnsupported = errors.New("Master 不支持把只读指令分开取")
