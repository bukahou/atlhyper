package observe

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// NodePrograms GET /api/v2/node-metrics/{name}/programs：一个节点上谁在用
func (h *NodeMetricsHandler) NodePrograms(w http.ResponseWriter, r *http.Request) {
	clusterID := r.URL.Query().Get("cluster_id")
	if clusterID == "" {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}
	h.programs(w, r, clusterID, r.PathValue("name"), false)
}

// MachinePrograms GET /api/v2/machines/{id}/programs：一台不在 K8s 里的机器上谁在用
func (h *NodeMetricsHandler) MachinePrograms(w http.ResponseWriter, r *http.Request) {
	detail, ok := h.machine(w, r)
	if !ok {
		return
	}
	h.programs(w, r, detail.ClusterID, machine.HostID(detail.Machine.Name), detail.Node != nil && detail.Node.Platform == machine.SystemMac)
}

// programs 看最近 hours 小时（不写是 1），或写明的 start 到 end
func (h *NodeMetricsHandler) programs(w http.ResponseWriter, r *http.Request, clusterID, host string, mac bool) {
	minutes := windowHoursParamMinutes(r, "hours", 1)
	params := command.QueryMetricsParams{SubAction: command.MetricsProgramUsage, NodeName: host,
		StartTime: r.URL.Query().Get("start"), EndTime: r.URL.Query().Get("end")}
	if params.StartTime == "" && params.EndTime == "" {
		params.Since = (time.Duration(minutes) * time.Minute).String()
	}
	start, end := params.Range(time.Now(), time.Hour)
	if end.Sub(start) > command.MaxCapacitySince {
		writeInvalidQuery(w, "最多看 8 天")
		return
	}
	if mac {
		handler.WriteJSON(w, http.StatusOK, model.MachineProgramsOf(nil, model.ProgramsNotOnMac, start, end))
		return
	}
	raw, err := h.queries.run(r.Context(), clusterID, command.ActionQueryMetrics, params, cacheTTLForMinutes(int(end.Sub(start).Minutes())))
	var refused *agentQueryError
	if errors.As(err, &refused) && refused.code == command.CodeInvalidParams { // 参数在这边核对过：是它还不认得这种查询
		handler.WriteJSON(w, http.StatusOK, model.MachineProgramsOf(nil, model.ProgramsStationOld, start, end))
		return
	}
	if err != nil {
		writeQueryError(w, err)
		return
	}
	var usage metrics.ProgramUsage
	if err := json.Unmarshal(raw, &usage); err != nil {
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "Station 返回的用量无法解析")
		return
	}
	state := model.ProgramsOK
	switch {
	case !usage.Alive:
		state = model.ProgramsNoData
	case !usage.Reported:
		state = model.ProgramsAgentOld
	}
	handler.WriteJSON(w, http.StatusOK, model.MachineProgramsOf(&usage, state, start, end))
}
