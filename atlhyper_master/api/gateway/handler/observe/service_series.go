package observe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// APMServiceSeries GET /api/v2/observe/traces/services/{name}/series
// 一个服务按时间桶的曲线（经 Agent 查 ClickHouse，桶长随范围变粗；每点是那一桶里的请求）。起点早于 8 天的由主控存着的回答，不下发。
// namespace、env 限定范围（env 省略 = 全部环境，给空串 = 只要没报环境的）；缓存按完整的参数分开。
// 快照里没见过的服务名 404 not_found（不下发）；早于 8 天的只要存着就给
func (h *ObserveHandler) APMServiceSeries(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := requireClusterID(r)
	if !ok {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}
	span, stored, ok := serviceSpan(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	scope := apm.ServiceScope{Namespace: q.Get("namespace")} // 可选：同名服务在别的命名空间不混进来
	if q.Has("env") {                                        // 带了（含空值 = 未标环境）才按环境筛；长度由指令的 Validate 核对
		env := q.Get("env")
		scope.Env = &env
	}
	if stored {
		h.storedServiceSeries(w, r, clusterID, r.PathValue("name"), scope, span)
		return
	}
	h.liveServiceSeries(w, r, clusterID, r.PathValue("name"), scope, span)
}

// serviceSpan 要的一段：写明的 start 到 end，或最近 minutes 分钟（不给 = 60）。stored 见 historySpan
func serviceSpan(w http.ResponseWriter, r *http.Request) (span chartSpan, stored, ok bool) {
	if q := r.URL.Query(); q.Get("start") != "" || q.Get("end") != "" {
		return historySpan(w, r, 1)
	}
	now := time.Now()
	span = chartSpan{start: now.Add(-time.Duration(windowMinutesParam(r, "minutes", 60)) * time.Minute), end: now}
	return span, span.beyondLive(now), true
}

// liveServiceSeries 经 Agent 现查
func (h *ObserveHandler) liveServiceSeries(w http.ResponseWriter, r *http.Request, clusterID, service string, scope apm.ServiceScope, span chartSpan) {
	window := command.TimeWindow{Since: fmt.Sprintf("%dm", span.minutes())}
	if span.fixed {
		window = span.window()
	}
	params := command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: service, Namespace: scope.Namespace, Env: scope.Env, TimeWindow: window}
	// 快照里没见过的服务名不下发：每个新名字都是一条新指令（缓存按完整参数分开）
	otel, ok := h.snapshotSeeing(w, r, clusterID, service)
	if !ok {
		return
	}
	raw, err := h.queries.run(r.Context(), clusterID, command.ActionQueryTraces, params, cacheTTLForMinutes(span.minutes()))
	if err != nil {
		writeQueryError(w, err)
		return
	}
	var fromAgent struct {
		Points []apm.TimePoint `json:"points"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &fromAgent); err != nil {
			handler.WriteInternalError(w, "Station 返回的服务时序无法解析", err)
			return
		}
	}
	if fromAgent.Points == nil {
		fromAgent.Points = []apm.TimePoint{}
	}
	handler.WriteJSON(w, http.StatusOK, serviceSeriesResponse{Message: "获取成功",
		Data: serviceSeries{Service: service, Namespace: namespaceOr(scope, otel, service), Points: fromAgent.Points, HistorySpan: model.HistorySpan{Source: model.HistoryLive}}})
}

// storedServiceSeries 由主控存着的回答；存着的里从来没有、快照里有的是还没有历史，给空的
func (h *ObserveHandler) storedServiceSeries(w http.ResponseWriter, r *http.Request, clusterID, service string, scope apm.ServiceScope, span chartSpan) {
	out, err := h.querySvc.ServiceHistory(r.Context(), clusterID, service, scope, span.start, span.end)
	if err != nil {
		handler.WriteInternalError(w, "读更长的历史失败", err)
		return
	}
	if out == nil {
		otel, ok := h.snapshotSeeing(w, r, clusterID, service)
		if !ok {
			return
		}
		out = &model.ServiceHistory{Service: service, Namespace: namespaceOr(scope, otel, service), Start: span.start, End: span.end,
			HistorySpan: model.HistorySpan{Source: model.HistoryStored}, Points: []model.ServiceHistoryPoint{}}
	}
	handler.WriteJSON(w, http.StatusOK, serviceHistoryResponse{Message: "获取成功", Data: out})
}

// snapshotSeeing 这个集群的快照，里面要见过这个服务名；没见过的（或读不出来的）已经答了
func (h *ObserveHandler) snapshotSeeing(w http.ResponseWriter, r *http.Request, clusterID, service string) (*cluster.OTelSnapshot, bool) {
	otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID)
	if err != nil {
		handler.WriteInternalError(w, "读观测快照失败", err)
		return nil, false
	}
	if !handler.ServiceSeen(otel, service) {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个集群的链路里没有这个服务")
		return nil, false
	}
	return otel, true
}

// namespaceOr 请求里的命名空间；没指定时按快照补
func namespaceOr(scope apm.ServiceScope, otel *cluster.OTelSnapshot, service string) string {
	if scope.Namespace != "" {
		return scope.Namespace
	}
	return namespaceOfService(otel, service)
}

// serviceSeries 一个服务的时序（成功率 0–1）
type serviceSeries struct {
	Service   string          `json:"service"`
	Namespace string          `json:"namespace"`
	Points    []apm.TimePoint `json:"points"`
	model.HistorySpan
}

type serviceSeriesResponse struct {
	Message string        `json:"message"`
	Data    serviceSeries `json:"data"`
}

type serviceHistoryResponse struct {
	Message string                `json:"message"`
	Data    *model.ServiceHistory `json:"data"`
}

// namespaceOfService 快照里这个服务名所在的命名空间；没有快照、对不上或同名服务不止一个命名空间时为空串
func namespaceOfService(otel *cluster.OTelSnapshot, service string) string {
	if otel == nil {
		return ""
	}
	ns, found := "", false
	for _, s := range otel.APMServices {
		if s.Name != service {
			continue
		}
		if found && s.Namespace != ns {
			return ""
		}
		ns, found = s.Namespace, true
	}
	return ns
}
