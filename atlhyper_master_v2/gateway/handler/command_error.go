package handler

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/command"
)

// WriteCommandError 把创建 / 等待指令的错误映射成状态码（按错误类别，⛔ 不比对文案）
func WriteCommandError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, model.ErrInvalidCommand):
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrOwnCredentials):
		WriteJSON(w, AgentFailureStatus(command.CodeWithheld), map[string]string{"error": agentFailureMessage[command.CodeWithheld], "code": command.CodeWithheld})
	case errors.Is(err, model.ErrOwnWorkload):
		WriteViewError(w, http.StatusConflict, CodeOwnWorkload, agentFailureMessage[command.CodeOwnWorkload])
	case errors.Is(err, model.ErrOwnershipUnknown):
		WriteViewError(w, http.StatusServiceUnavailable, CodeUpstreamUnavailable, "还没收到这个集群的快照，判断不了是不是 AtlHyper 自己的，请稍后重试")
	case errors.Is(err, model.ErrClusterOffline):
		WriteViewError(w, http.StatusServiceUnavailable, CodeClusterOffline, "集群不在线：没有可接收指令的 Station")
	case errors.Is(err, mq.ErrQueryBacklogFull):
		WriteQueryBacklogFull(w)
	case errors.Is(err, model.ErrEnqueueFailed):
		WriteViewError(w, http.StatusServiceUnavailable, CodeUpstreamUnavailable, "指令未能下发，请稍后重试")
	case errors.Is(err, model.ErrHistoryNotRecorded):
		WriteViewError(w, http.StatusServiceUnavailable, CodeHistoryUnavailable, "指令历史暂时写不进，为了留痕没有下发，请稍后重试")
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		WriteViewError(w, http.StatusGatewayTimeout, CodeUpstreamTimeout, "等待 Station 结果超时，请稍后重试")
	default:
		WriteInternalError(w, "指令执行失败", err)
	}
}

// WriteQueryBacklogFull 这个集群排着的观测查询满了（这一条没有入队）：429 rate_limited，Retry-After 给秒数
func WriteQueryBacklogFull(w http.ResponseWriter) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(mq.QueryBacklogRetryAfter.Seconds()))))
	WriteViewError(w, http.StatusTooManyRequests, CodeRateLimited, "这个集群正在处理的查询太多，请稍后重试")
}

// AgentFailureStatus Agent 执行失败的类别 → 状态码（观测查询与经指令通道的读操作共用）
func AgentFailureStatus(code string) int {
	switch code {
	case command.CodeNotConfigured:
		return http.StatusConflict
	case command.CodeInvalidParams:
		return http.StatusBadRequest
	case command.CodeTimeout:
		return http.StatusGatewayTimeout
	case command.CodeUnavailable:
		return http.StatusServiceUnavailable
	case command.CodeNotFound:
		return http.StatusNotFound
	case command.CodeTargetReplaced, command.CodeTargetChanged, command.CodeWithheld, command.CodeOwnWorkload:
		return http.StatusConflict
	default:
		// rejected / forbidden / failed：不用 403（那是「当前用户没有权限」，界面会按登录 / 权限处理）
		return http.StatusBadGateway
	}
}

// WriteAgentFailure 经指令通道同步执行失败：原始错误只进日志，响应给类别（code）与一句说明
func WriteAgentFailure(w http.ResponseWriter, result *command.Result) {
	code := result.Code
	if !command.IsKnownResultCode(code) {
		code = command.CodeFailed
	}
	handlerLog.Warn("Station 执行失败", "command", result.CommandID, "code", code, logger.KeyAgentError, result.Error)
	WriteJSON(w, AgentFailureStatus(code), map[string]string{"error": agentFailureMessage[code], "code": code})
}

var agentFailureMessage = map[string]string{
	command.CodeNotConfigured:   "Station 没有接入所需的数据源",
	command.CodeInvalidParams:   "参数不合法",
	command.CodeTimeout:         "Station 执行超时",
	command.CodeUnavailable:     "暂时连不上数据源",
	command.CodeRejected:        "Station 拒绝执行",
	command.CodeForbidden:       "Station 的服务账号没有这项操作的 K8s 权限",
	command.CodeNotFound:        "要读的对象不存在",
	command.CodeWithheld:        "内容是 AtlHyper 自己的凭据，谁都不给看",
	command.CodeOwnWorkload:     "这是 AtlHyper 自己的工作负载：镜像与副本数去部署清单里改，没有执行",
	command.CodeTargetReplaced:  "对象已被删掉重建，不是下发时的那一个，没有执行",
	command.CodeTargetChanged:   "对象的设定在下发之后被改过，没有执行",
	command.CodeWriteUnverified: "没法确认写没写上，没有再写，请到集群里看一眼",
	command.CodeFailed:          "Station 执行失败",
}
