package observe

import (
	"encoding/json"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/services/runtimeview"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

const (
	// runtimeDefaultWindow 不给 from / to 时看最近 1 小时
	runtimeDefaultWindow = time.Hour
	// runtimeAlign 起止按这个长度取整：同一段时间里反复打开页面能用上缓存（应用一般 15 秒报一次）
	runtimeAlign = 15 * time.Second
	runtimeTTL   = 15 * time.Second
)

// ServiceRuntime GET /api/v2/observe/runtime/{namespace}/{service}?cluster_id&from&to&env：
// 服务自己上报的运行时指标（各 Pod 合计）；没上报时 instrumented 为 false。带了 env（含空值 = 未标环境）只看这个环境的
func (h *ObserveHandler) ServiceRuntime(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := requireClusterID(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 cluster_id")
		return
	}
	ns, service := r.PathValue("namespace"), r.PathValue("service")
	if ns == "" || service == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少命名空间或服务名")
		return
	}
	from, to, err := handler.ParseTimeWindow(r, runtimeDefaultWindow, time.Now())
	if err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return
	}
	from, to = from.Truncate(runtimeAlign), to.Truncate(runtimeAlign)
	if !from.Before(to) {
		to = from.Add(runtimeAlign)
	}
	params := command.QueryMetricsParams{
		SubAction: command.MetricsGetRuntime, Service: service, Namespace: ns,
		StartTime: from.Format(time.RFC3339), EndTime: to.Format(time.RFC3339),
	}
	if q := r.URL.Query(); q.Has("env") { // 长度由指令的 Validate 核对
		env := q.Get("env")
		params.Env = &env
	}
	raw, err := h.queries.run(r.Context(), clusterID, command.ActionQueryMetrics, params, runtimeTTL)
	if err != nil {
		writeViewQueryError(w, err)
		return
	}
	var data apm.RuntimeData
	if err := json.Unmarshal(raw, &data); err != nil {
		log.Warn("运行时指标解析失败", "cluster", clusterID, "err", err)
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "运行时指标解析失败")
		return
	}
	// 在上报的 Pod / 这个服务的 Pod：快照读不到时总数为 0（页面只写在上报的）
	snap, _ := h.querySvc.GetSnapshot(r.Context(), clusterID)
	out := runtimeview.Build(&data, runtimeview.TotalPods(snap, ns, service), from, to)
	// 平时的范围读不到时曲线照画、不画带（带为 null），记日志
	if ranges, err := h.querySvc.ServiceUsualRanges(r.Context(), clusterID, ns, service, params.Env); err != nil {
		log.Warn("读服务基线失败，运行时曲线不画平时的范围", "cluster", clusterID, "service", ns+"/"+service, "err", err)
	} else {
		runtimeview.AttachBands(out, ranges)
	}
	handler.WriteJSON(w, http.StatusOK, out)
}
