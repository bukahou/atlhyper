package gateway

import (
	"errors"
	"fmt"

	"AtlHyper/model_v3/agentproto"
)

// ErrMasterRejectedIdentity Master 以 401 / 403 拒绝了请求：
// 令牌缺失或无效（401），或令牌所属的集群与本 Agent 不符（403）。
//
// 与网络故障区分开：这类失败重试不会自己恢复，需要检查 AGENT_MASTER_TOKEN 与 Master 上的集群登记。
var ErrMasterRejectedIdentity = errors.New("Master 拒绝了本 Agent 的身份（请检查 AGENT_MASTER_TOKEN 与 Master 上的集群登记）")

// ErrMasterRejectedProtocol Master 以 426 拒绝了本 Agent 的协议版本：重试不会自己好，要升级 Agent（或先升级 Master）。
// 错误码与双方版本用 errors.As 取 *ProtocolRejectedError
var ErrMasterRejectedProtocol = errors.New("Master 拒绝了本 Agent 的协议版本")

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
