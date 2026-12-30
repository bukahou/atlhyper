package observe

import (
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/machine"
)

// MachineHistory GET /api/v2/machines/{id}/history：一台不在 K8s 里的机器的指标历史，与节点的同一个样子。
// 快照里不带它们的时序，都经 Station 查
func (h *NodeMetricsHandler) MachineHistory(w http.ResponseWriter, r *http.Request) {
	detail, err := h.machines.GetMachine(r.Context(), r.PathValue("id"))
	switch {
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "读取机器失败")
		return
	case detail == nil:
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "没有这台机器")
		return
	}
	minutes, end := windowHoursParamMinutes(r, "hours", 24), time.Now()
	res := model.NodeMetricsHistoryResponse{NodeName: machine.HostID(detail.Machine.Name), Start: end.Add(-time.Duration(minutes) * time.Minute), End: end, NICDrops: []model.NICDropMark{}}
	if node := detail.Node; node != nil {
		if d := node.GetPrimaryDisk(); d != nil && d.DeviceMapperVolume() {
			res.DiskIOUnavailable = model.DiskIOUnavailableLVM
		}
	}
	h.getHistoryFromCH(w, r, detail.ClusterID, res, minutes)
}
