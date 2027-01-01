// ops_workload.go 重启 Pod 与工作负载，调副本数，改镜像。

package handler

import (
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"net/http"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

// PodRestartRequest Pod 重启请求
type PodRestartRequest struct {
	ClusterID string `json:"clusterId"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// DeploymentScaleRequest 扩缩容请求
type DeploymentScaleRequest struct {
	ClusterID string `json:"clusterId"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Replicas  *int32 `json:"replicas"` // 必填：缺了不能当成 0
}

// DeploymentRestartRequest 滚动重启请求
type DeploymentRestartRequest struct {
	ClusterID string `json:"clusterId"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// DeploymentImageRequest 更新镜像请求
type DeploymentImageRequest struct {
	ClusterID string `json:"clusterId"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Container string `json:"container"`
	Image     string `json:"image"`
}

// PodRestart 重启 Pod（通过删除触发重建）
// POST /api/v2/ops/pods/restart
func (h *OpsHandler) PodRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req PodRestartRequest
	if !decodeOpsRequest(w, r, &req) {
		return
	}

	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "clusterId、namespace、name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)

	resp, err := h.svc.CreateCommand(r.Context(), &model.CreateCommandRequest{
		ClusterID:       req.ClusterID,
		Action:          command.ActionDelete,
		TargetKind:      command.DeletableKind,
		TargetNamespace: req.Namespace,
		TargetName:      req.Name,
		Source:          command.SourceWeb,
		UserID:          operatorID(r),
	})
	if err != nil {
		WriteCommandError(w, err)
		return
	}

	middleware.RecordCommandID(r.Context(), resp.CommandID)
	writeJSON(w, http.StatusOK, commandAccepted{Message: "Pod 重启指令已下发", CommandID: resp.CommandID, Status: string(resp.Status)})
}

// DeploymentScale 扩缩容
// POST /api/v2/ops/deployments/scale
func (h *OpsHandler) DeploymentScale(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req DeploymentScaleRequest
	if !decodeOpsRequest(w, r, &req) {
		return
	}

	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "clusterId、namespace、name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)

	params := command.ScaleParams{Replicas: req.Replicas}
	if err := params.Validate(); err != nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
		return
	}

	resp, err := h.svc.CreateCommand(r.Context(), &model.CreateCommandRequest{
		ClusterID:       req.ClusterID,
		Action:          command.ActionScale,
		TargetKind:      "Deployment",
		TargetNamespace: req.Namespace,
		TargetName:      req.Name,
		Params:          params.ToParams(),
		Source:          command.SourceWeb,
		UserID:          operatorID(r),
	})
	if err != nil {
		WriteCommandError(w, err)
		return
	}

	middleware.RecordCommandID(r.Context(), resp.CommandID)
	writeJSON(w, http.StatusOK, commandAccepted{Message: "扩缩容指令已下发", CommandID: resp.CommandID, Status: string(resp.Status)})
}

// DeploymentRestart 滚动重启 Deployment
// POST /api/v2/ops/deployments/restart
func (h *OpsHandler) DeploymentRestart(w http.ResponseWriter, r *http.Request) {
	h.restartWorkload(w, r, "Deployment")
}

// StatefulSetRestart 滚动重启 StatefulSet（与 Deployment 同一个重启指令）
// POST /api/v2/ops/statefulsets/restart
func (h *OpsHandler) StatefulSetRestart(w http.ResponseWriter, r *http.Request) {
	h.restartWorkload(w, r, "StatefulSet")
}

// DaemonSetRestart 滚动重启 DaemonSet（与 Deployment 同一个重启指令）
// POST /api/v2/ops/daemonsets/restart
func (h *OpsHandler) DaemonSetRestart(w http.ResponseWriter, r *http.Request) {
	h.restartWorkload(w, r, "DaemonSet")
}

// restartWorkload 滚动重启一个工作负载：下发重启指令，Agent 按类型改 Pod 模板上的重启时刻注解
func (h *OpsHandler) restartWorkload(w http.ResponseWriter, r *http.Request, kind string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req DeploymentRestartRequest
	if !decodeOpsRequest(w, r, &req) {
		return
	}

	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "clusterId、namespace、name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)

	resp, err := h.svc.CreateCommand(r.Context(), &model.CreateCommandRequest{
		ClusterID:       req.ClusterID,
		Action:          command.ActionRestart,
		TargetKind:      kind,
		TargetNamespace: req.Namespace,
		TargetName:      req.Name,
		Source:          command.SourceWeb,
		UserID:          operatorID(r),
	})
	if err != nil {
		WriteCommandError(w, err)
		return
	}

	middleware.RecordCommandID(r.Context(), resp.CommandID)
	writeJSON(w, http.StatusOK, commandAccepted{Message: "重启指令已下发", CommandID: resp.CommandID, Status: string(resp.Status)})
}

// DeploymentImage 更新 Deployment 镜像
// POST /api/v2/ops/deployments/image
func (h *OpsHandler) DeploymentImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req DeploymentImageRequest
	if !decodeOpsRequest(w, r, &req) {
		return
	}

	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "clusterId、namespace、name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)

	params := command.UpdateImageParams{Container: req.Container, Image: req.Image}
	if err := params.Validate(); err != nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
		return
	}

	resp, err := h.svc.CreateCommand(r.Context(), &model.CreateCommandRequest{
		ClusterID:       req.ClusterID,
		Action:          command.ActionUpdateImage,
		TargetKind:      "Deployment",
		TargetNamespace: req.Namespace,
		TargetName:      req.Name,
		Params:          params.ToParams(),
		Source:          command.SourceWeb,
		UserID:          operatorID(r),
	})
	if err != nil {
		WriteCommandError(w, err)
		return
	}

	middleware.RecordCommandID(r.Context(), resp.CommandID)
	writeJSON(w, http.StatusOK, commandAccepted{Message: "镜像更新指令已下发", CommandID: resp.CommandID, Status: string(resp.Status)})
}
