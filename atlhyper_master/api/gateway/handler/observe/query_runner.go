package observe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/command"
)

var log = logger.Module("Observe")

// agentQueryError Agent 执行了查询但失败。只带失败类别：原始错误在查询时已写进日志，
// ⛔ 不随错误往外传（这些接口访客也能调，原文里可能有 SQL 片段与内部地址）
type agentQueryError struct{ code string }

func (e *agentQueryError) Error() string { return "agent query failed: " + e.code }

// commandQuery 经指令通道做只读查询：缓存与合并交给 agentquery（全 Master 同一份实现），这里只把错误换成本包的两类。
// 这些接口访客也能调，不合并就是一个请求一条指令
type commandQuery struct {
	runner *agentquery.Runner
}

func newCommandQuery(ops ObserveOps) *commandQuery {
	return &commandQuery{runner: agentquery.NewAgentQueryRunner(ops)}
}

// run 执行查询，返回 Agent 给的 JSON。ttl 为 0 时不缓存；失败结果一律不缓存
func (q *commandQuery) run(ctx context.Context, clusterID, action string, query command.QueryParams, ttl time.Duration) (json.RawMessage, error) {
	if query == nil {
		return nil, &invalidQueryError{reason: "缺少查询参数"} // 发送前先校验：不合法的查询在这里就拒绝（400），不进指令队列
	}
	data, err := q.runner.Run(ctx, clusterID, action, query, ttl)
	var agentErr *agentquery.AgentError
	switch {
	case errors.Is(err, agentquery.ErrInvalidQuery):
		return nil, &invalidQueryError{reason: err.Error()}
	case errors.As(err, &agentErr):
		return nil, &agentQueryError{code: agentErr.Code}
	}
	return data, err
}

// Run 同 run：给组装模块（如 genai）当数据源用，共用同一份缓存与合并
func (q *commandQuery) Run(ctx context.Context, clusterID, action string, query command.QueryParams, ttl time.Duration) (json.RawMessage, error) {
	return q.run(ctx, clusterID, action, query, ttl)
}

// RunInto 同 run，结果解析进 out（apmwindow 等共用模块按 Querier 调用）
func (q *commandQuery) RunInto(ctx context.Context, clusterID, action string, query command.QueryParams, ttl time.Duration, out any) error {
	raw, err := q.run(ctx, clusterID, action, query, ttl)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// writeQueryError 查询错误 → 状态码：Agent 查询失败 502，其余按指令错误类别（超时 504 等）
func writeQueryError(w http.ResponseWriter, err error) {
	var invalid *invalidQueryError
	if errors.As(err, &invalid) {
		writeInvalidQuery(w, invalid.reason)
		return
	}
	var agentErr *agentQueryError
	if errors.As(err, &agentErr) {
		status, message := agentFailureResponse(agentErr.code)
		handler.WriteJSON(w, status, map[string]string{"error": message, "code": agentErr.code})
		return
	}
	handler.WriteCommandError(w, err)
}

// writeInvalidQuery 查询参数不合法（由请求方修正）：与经 Agent 的查询失败同一种响应形状，界面按 code 出提示
func writeInvalidQuery(w http.ResponseWriter, reason string) {
	handler.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": reason, "code": command.CodeInvalidParams})
}

// agentFailureResponse Agent 查询失败的类别 → 状态码与通用说明（界面按 code 出中日文提示，这里的说明是兜底）
func agentFailureResponse(code string) (int, string) {
	return handler.AgentFailureStatus(code), queryFailureMessage[code]
}

// queryFailureMessage 观测查询失败时的说明（状态码与指令通道的读操作共用 handler.AgentFailureStatus）
var queryFailureMessage = map[string]string{
	command.CodeNotConfigured: "该集群的 Station 没有接入 ClickHouse，无法查询",
	command.CodeInvalidParams: "查询条件不合法",
	command.CodeTimeout:       "查询超时，请缩小时间范围后重试",
	command.CodeUnavailable:   "暂时连不上数据源，请稍后重试",
	command.CodeRejected:      "Station 拒绝执行这次查询",
	command.CodeForbidden:     "Station 的服务账号没有这项操作的 K8s 权限",
	command.CodeNotFound:      "要查的对象不存在",
	command.CodeFailed:        "查询失败",
}

// invalidQueryError 查询参数不合法（由请求方修正）
type invalidQueryError struct{ reason string }

func (e *invalidQueryError) Error() string { return e.reason }
