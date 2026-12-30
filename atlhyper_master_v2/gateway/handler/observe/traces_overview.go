package observe

import (
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/apmwindow"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// maxEnvLen env 参数的长度上限（与 Agent 指令的上限一致）
const maxEnvLen = 128

// envQueryParam 查询参数 env：不带 = nil（全部环境）；带了（含空值 env=，未标环境）= 指向它。超长时写 400、ok 为假
func envQueryParam(w http.ResponseWriter, q url.Values) (*string, bool) {
	if !q.Has("env") {
		return nil, true
	}
	v := q.Get("env")
	if len(v) > maxEnvLen {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "env 太长")
		return nil, false
	}
	return &v, true
}

// TracesOverview GET /api/v2/observe/traces/overview：链路页顶上的四个数（某个服务的请求数、出错占比、P95、最慢的一段）。
// 默认的 15 分钟读快照；其余时间窗经指令通道让 Agent 查（服务统计与拓扑各一次，带缓存）。
// 指定的服务不在这个时间窗里时 404 not_found；没指定服务且一个服务都没有时 200、service 为空串
func (h *ObserveHandler) TracesOverview(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := requireClusterID(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 cluster_id")
		return
	}
	q := r.URL.Query()
	service := q.Get("service")
	env, ok := envQueryParam(w, q)
	if !ok {
		return
	}
	group, ok := handler.EnvGroupParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, handler.EnvGroupInvalid)
		return
	}
	window, ttl, msg := traceWindow(q.Get("time_range"), q.Get("start_time"), q.Get("end_time"))
	if msg != "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, msg)
		return
	}

	var services []apm.APMService
	var topo *apm.Topology
	// 快照：默认窗口的服务与拓扑都从它取；选了时间段时只用它认调用方记的对端（K8s Service）
	snap, err := h.querySvc.GetSnapshot(r.Context(), clusterID)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取快照失败")
		return
	}
	if window == nil {
		if snap != nil && snap.OTel != nil {
			services, topo = snap.OTel.APMServices, snap.OTel.APMTopology
		}
	} else {
		// 服务统计与拓扑一起查；拓扑取不到时四个数照给，只是没有「最慢的一段」，取不到要留痕
		var topoErr error
		var wg sync.WaitGroup
		wg.Go(func() {
			topoErr = h.queries.RunInto(r.Context(), clusterID, command.ActionQueryTraces, command.QueryTracesParams{SubAction: command.TraceTopology, TimeWindow: *window}, ttl, &topo)
		})
		raw, err := h.queries.run(r.Context(), clusterID, command.ActionQueryTraces, command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: *window}, ttl)
		wg.Wait()
		if err != nil {
			writeQueryError(w, err)
			return
		}
		if err := json.Unmarshal(raw, &services); err != nil {
			handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "Station 返回的服务统计解析不了")
			return
		}
		if topoErr != nil {
			topo = nil
			log.Warn("链路汇总取不到拓扑，最慢的一段留空", "cluster", clusterID, "err", topoErr)
		}
	}
	out := convert.TraceOverview(snap, services, topo, service, apm.ServiceScope{Env: env, EnvGroup: group})
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个时间窗里没有这个服务的链路")
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// traceWindow 时间参数 → 指令的时间窗；默认（不给或 15m）返回 nil，表示读快照（规则在 apmwindow，AI 的 query_service 同一处）
func traceWindow(timeRange, start, end string) (*command.TimeWindow, time.Duration, string) {
	return apmwindow.Window(timeRange, start, end)
}
