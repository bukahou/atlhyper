// ops_node.go 节点停止与恢复调度。

package handler

import (
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"net/http"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

// NodeCordonRequest Node 封锁/解封请求
type NodeCordonRequest struct {
	ClusterID string `json:"clusterId"`
	Name      string `json:"name"`
}

// NodeCordon 封锁 Node
// POST /api/v2/ops/nodes/cordon
func (h *OpsHandler) NodeCordon(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req NodeCordonRequest
	if !decodeOpsRequest(w, r, &req) {
		return
	}

	if req.ClusterID == "" || req.Name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "clusterId、name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", req.Name)

	resp, err := h.svc.CreateCommand(r.Context(), &model.CreateCommandRequest{
		ClusterID:  req.ClusterID,
		Action:     command.ActionCordon,
		TargetKind: "Node",
		TargetName: req.Name,
		Source:     command.SourceWeb,
		UserID:     operatorID(r),
	})
	if err != nil {
		WriteCommandError(w, err)
		return
	}

	middleware.RecordCommandID(r.Context(), resp.CommandID)
	writeJSON(w, http.StatusOK, commandAccepted{Message: "Node 封锁指令已下发", CommandID: resp.CommandID, Status: string(resp.Status)})
}

// NodeUncordon 解封 Node
// POST /api/v2/ops/nodes/uncordon
func (h *OpsHandler) NodeUncordon(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req NodeCordonRequest
	if !decodeOpsRequest(w, r, &req) {
		return
	}

	if req.ClusterID == "" || req.Name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "clusterId、name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", req.Name)

	resp, err := h.svc.CreateCommand(r.Context(), &model.CreateCommandRequest{
		ClusterID:  req.ClusterID,
		Action:     command.ActionUncordon,
		TargetKind: "Node",
		TargetName: req.Name,
		Source:     command.SourceWeb,
		UserID:     operatorID(r),
	})
	if err != nil {
		WriteCommandError(w, err)
		return
	}

	middleware.RecordCommandID(r.Context(), resp.CommandID)
	writeJSON(w, http.StatusOK, commandAccepted{Message: "Node 解封指令已下发", CommandID: resp.CommandID, Status: string(resp.Status)})
}
