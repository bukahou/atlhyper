package observe

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/services/genai"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

// 「AI 应用」页（数来自链路里按大模型约定记的段；组装在 genai 模块）

// genaiDefaultWindow 不给 from / to 时看最近 24 小时
const genaiDefaultWindow = 24 * time.Hour

// maxIDParam 链路与段编号的长度上限（与指令参数一致）
const maxIDParam = 128

// GenAIUses GET /api/v2/genai/uses?cluster_id&from&to&namespace&service&env&model&tz：tz 是看的人的时区（IANA 名；缺省 UTC），只用来把「最近 7 天每天」按看的人的日历切
func (h *ObserveHandler) GenAIUses(w http.ResponseWriter, r *http.Request) {
	clusterID, from, to, ok := genaiWindowParams(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	loc := time.UTC
	if tz := q.Get("tz"); tz != "" {
		l, err := handler.ParseTimeZone(tz)
		if err != nil {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "tz 要用 IANA 时区名，如 Asia/Tokyo")
			return
		}
		loc = l
	}
	env, ok := envQueryParam(w, q)
	if !ok {
		return
	}
	out, err := h.genai.Uses(r.Context(), clusterID, from, to, model.GenAIUsesFilter{Namespace: q.Get("namespace"), Service: q.Get("service"), Model: q.Get("model"), Env: env}, loc)
	if err != nil {
		writeViewQueryError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// GenAICalls GET /api/v2/genai/calls?cluster_id&from&to&namespace&service&env&model&use&limit
func (h *ObserveHandler) GenAICalls(w http.ResponseWriter, r *http.Request) {
	clusterID, from, to, ok := genaiWindowParams(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit := 0
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "limit 要是正整数")
			return
		}
		limit = n
	}
	env, ok := envQueryParam(w, q)
	if !ok {
		return
	}
	filter := model.GenAICallsFilter{Namespace: q.Get("namespace"), Service: q.Get("service"), Model: q.Get("model"), Use: q.Get("use"), Env: env}
	out, err := h.genai.Calls(r.Context(), clusterID, from, to, filter, limit)
	if err != nil {
		writeViewQueryError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// GenAICall GET /api/v2/genai/calls/{traceId}/{spanId}?cluster_id&service
func (h *ObserveHandler) GenAICall(w http.ResponseWriter, r *http.Request) {
	clusterID, traceID, spanID, service, ok := genaiCallParams(w, r)
	if !ok {
		return
	}
	out, err := h.genai.Call(r.Context(), clusterID, traceID, spanID, service)
	if err != nil {
		writeViewQueryError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// GenAIContent GET /api/v2/genai/calls/{traceId}/{spanId}/content?cluster_id&service（genai.content.read，记审计）
func (h *ObserveHandler) GenAIContent(w http.ResponseWriter, r *http.Request) {
	clusterID, traceID, _, service, ok := genaiCallParams(w, r)
	if !ok {
		return
	}
	out, err := h.genai.Content(r.Context(), clusterID, traceID, service)
	if err != nil {
		writeViewQueryError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

func genaiWindowParams(w http.ResponseWriter, r *http.Request) (clusterID string, from, to time.Time, ok bool) {
	clusterID, ok = requireClusterID(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 cluster_id")
		return "", time.Time{}, time.Time{}, false
	}
	from, to, err := handler.ParseTimeWindow(r, genaiDefaultWindow, time.Now())
	if err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return "", time.Time{}, time.Time{}, false
	}
	return clusterID, from, to, true
}

func genaiCallParams(w http.ResponseWriter, r *http.Request) (clusterID, traceID, spanID, service string, ok bool) {
	clusterID, ok = requireClusterID(r)
	traceID, spanID, service = r.PathValue("traceId"), r.PathValue("spanId"), r.URL.Query().Get("service")
	switch {
	case !ok:
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 cluster_id")
	case traceID == "" || spanID == "" || len(traceID) > maxIDParam || len(spanID) > maxIDParam:
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "traceId / spanId 必填且不超过 128 个字符")
	case service == "":
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 service")
	default:
		return clusterID, traceID, spanID, service, true
	}
	return "", "", "", "", false
}

// writeViewQueryError 经 Agent 查询的错误 → 新接口的出错响应（原因代码给界面，原始错误只在日志里）
func writeViewQueryError(w http.ResponseWriter, err error) {
	var invalid *invalidQueryError
	var agentErr *agentQueryError
	switch {
	case errors.Is(err, genai.ErrCallNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case errors.As(err, &invalid):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, invalid.reason)
	case errors.Is(err, model.ErrClusterOffline):
		handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeClusterOffline, "集群不在线：没有可接收指令的 Station")
	case errors.Is(err, context.DeadlineExceeded):
		handler.WriteViewError(w, http.StatusGatewayTimeout, handler.CodeUpstreamTimeout, "等待 Station 结果超时")
	case errors.As(err, &agentErr):
		status, message := agentFailureResponse(agentErr.code)
		code := handler.CodeUpstreamUnavailable
		switch agentErr.code {
		case command.CodeTimeout:
			code = handler.CodeUpstreamTimeout
		case command.CodeInvalidParams:
			code = handler.CodeInvalidParams
		}
		handler.WriteViewError(w, status, code, message)
	default:
		log.Warn("大模型调用查询失败", "err", err)
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "查询失败")
	}
}
