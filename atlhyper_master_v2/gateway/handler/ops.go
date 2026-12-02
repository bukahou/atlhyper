// atlhyper_master_v2/gateway/handler/ops.go
// Operations API Handler
// 便捷操作接口，封装 CommandService
package handler

import (
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// OpsHandler 操作 Handler
type OpsHandler struct {
	svc  service.Ops
	pods PodReader // 可选：日志弹窗的容器清单与默认容器；nil 时交给 Agent 现场决定
}

// commandAccepted 写操作已下发（指令入队，由 Agent 稍后执行）；界面按 commandId 等指令到终态，再说成功或失败的原因
type commandAccepted struct {
	Message   string `json:"message"`
	CommandID string `json:"commandId"`
	Status    string `json:"status"`
}

// NewOpsHandler 创建 OpsHandler
func NewOpsHandler(svc service.Ops, pods PodReader) *OpsHandler {
	return &OpsHandler{svc: svc, pods: pods}
}

// ==================== 请求结构 ====================

// PodLogsRequest Pod 日志请求
type PodLogsRequest struct {
	ClusterID string `json:"clusterId"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Container string `json:"container,omitempty"` // 空 = 主容器（与 Agent 同一条规则）
	TailLines int    `json:"tailLines,omitempty"` // 1–podLogsMaxLines，不给时 podLogsDefaultLines
	Previous  bool   `json:"previous,omitempty"`  // 读上一次运行（被终止前）的日志
}

const (
	podLogsDefaultLines = 200
	podLogsMaxLines     = 1000
)

// PodLogContainer 日志弹窗里可选的容器（主容器在前）；restarts 为 0 时没有「上一次运行」
type PodLogContainer struct {
	Name     string `json:"name"`
	Restarts int32  `json:"restarts"`
}

// PodReader 读快照里的 Pod（日志弹窗要容器清单、默认容器）
type PodReader interface {
	GetPods(ctx context.Context, clusterID string, opts model.PodQueryOpts) ([]cluster.Pod, error)
}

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

// NodeCordonRequest Node 封锁/解封请求
type NodeCordonRequest struct {
	ClusterID string `json:"clusterId"`
	Name      string `json:"name"`
}

// ConfigMapDataRequest 获取 ConfigMap 数据请求
type ConfigMapDataRequest struct {
	ClusterID string `json:"clusterId"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// SecretDataRequest 获取 Secret 数据请求
type SecretDataRequest struct {
	ClusterID string `json:"clusterId"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// ==================== Handler 方法 ====================

// PodLogs 获取 Pod 日志（同步等待）
// POST /api/v2/ops/pods/logs
func (h *OpsHandler) PodLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req PodLogsRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "请求参数无效")
		return
	}
	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "clusterId、namespace、name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)
	if req.TailLines == 0 {
		req.TailLines = podLogsDefaultLines
	}
	if req.TailLines < 1 || req.TailLines > podLogsMaxLines {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, fmt.Sprintf("tailLines 要在 1 到 %d 之间", podLogsMaxLines))
		return
	}
	containers, err := h.podLogContainers(r.Context(), req.ClusterID, req.Namespace, req.Name)
	if err != nil {
		WriteInternalError(w, "读 Pod 失败", err)
		return
	}
	if req.Container == "" && len(containers) > 0 {
		req.Container = containers[0].Name
	}
	if req.Container != "" && len(containers) > 0 && !slices.ContainsFunc(containers, func(c PodLogContainer) bool { return c.Name == req.Container }) {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "这个 Pod 里没有这个容器")
		return
	}

	params := command.GetLogsParams{
		Container: req.Container,
		TailLines: int64(req.TailLines),
		Previous:  req.Previous,
	}.ToParams()

	// 同步执行指令（创建 + 等待结果，30秒超时）
	result, err := h.svc.ExecuteCommandSync(r.Context(), &model.CreateCommandRequest{
		ClusterID:       req.ClusterID,
		Action:          command.ActionGetLogs,
		TargetKind:      "Pod",
		TargetNamespace: req.Namespace,
		TargetName:      req.Name,
		Params:          params,
		Source:          command.SourceWeb,
		UserID:          operatorID(r),
	}, 30*time.Second)
	if err != nil {
		WriteCommandError(w, err)
		return
	}

	if !result.Success {
		WriteAgentFailure(w, result)
		return
	}
	if containers == nil {
		containers = []PodLogContainer{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "获取成功",
		"data": map[string]any{
			"logs":       result.Output,
			"container":  req.Container,
			"previous":   req.Previous,
			"tailLines":  req.TailLines,
			"containers": containers,
		},
	})
}

// podLogContainers 快照里这个 Pod 的容器（主容器在前，辅助容器在后）；快照里没有这个 Pod 时为 nil（由 Agent 现场决定）
func (h *OpsHandler) podLogContainers(ctx context.Context, clusterID, namespace, name string) ([]PodLogContainer, error) {
	if h.pods == nil {
		return nil, nil
	}
	pods, err := h.pods.GetPods(ctx, clusterID, model.PodQueryOpts{Namespace: namespace})
	if err != nil {
		return nil, err
	}
	for _, p := range pods {
		if p.Summary.Name != name {
			continue
		}
		var main, side []PodLogContainer
		for _, c := range p.Containers {
			item := PodLogContainer{Name: c.Name, Restarts: c.RestartCount}
			if model_v3.IsSidecarContainer(c.Name) {
				side = append(side, item)
			} else {
				main = append(main, item)
			}
		}
		return append(main, side...), nil
	}
	return nil, nil
}

// PodRestart 重启 Pod（通过删除触发重建）
// POST /api/v2/ops/pods/restart
func (h *OpsHandler) PodRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req PodRestartRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "cluster_id, namespace, name 不能为空")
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "cluster_id, namespace, name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)

	params := command.ScaleParams{Replicas: req.Replicas}
	if err := params.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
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
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req DeploymentRestartRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "cluster_id, namespace, name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)

	resp, err := h.svc.CreateCommand(r.Context(), &model.CreateCommandRequest{
		ClusterID:       req.ClusterID,
		Action:          command.ActionRestart,
		TargetKind:      "Deployment",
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "cluster_id, namespace, name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)

	params := command.UpdateImageParams{Container: req.Container, Image: req.Image}
	if err := params.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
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

// NodeCordon 封锁 Node
// POST /api/v2/ops/nodes/cordon
func (h *OpsHandler) NodeCordon(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req NodeCordonRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.ClusterID == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "cluster_id, name 不能为空")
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.ClusterID == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "cluster_id, name 不能为空")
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

// ConfigMapData 获取 ConfigMap 数据（同步等待）
// POST /api/v2/ops/configmaps/data
func (h *OpsHandler) ConfigMapData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req ConfigMapDataRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "cluster_id, namespace, name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)

	// 同步执行指令（创建 + 等待结果，30秒超时）
	result, err := h.svc.ExecuteCommandSync(r.Context(), &model.CreateCommandRequest{
		ClusterID:       req.ClusterID,
		Action:          command.ActionGetConfigMap,
		TargetKind:      "ConfigMap",
		TargetNamespace: req.Namespace,
		TargetName:      req.Name,
		Source:          command.SourceWeb,
		UserID:          operatorID(r),
	}, 30*time.Second)
	if err != nil {
		WriteCommandError(w, err)
		return
	}

	// 3. 检查执行结果
	if !result.Success {
		WriteAgentFailure(w, result)
		return
	}

	// 4. 返回数据
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    result.Output,
	})
}

// SecretData 获取 Secret 数据（同步等待）
// POST /api/v2/ops/secrets/data
func (h *OpsHandler) SecretData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req SecretDataRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "cluster_id, namespace, name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)

	// 同步执行指令（创建 + 等待结果，30秒超时）
	result, err := h.svc.ExecuteCommandSync(r.Context(), &model.CreateCommandRequest{
		ClusterID:       req.ClusterID,
		Action:          command.ActionGetSecret,
		TargetKind:      "Secret",
		TargetNamespace: req.Namespace,
		TargetName:      req.Name,
		Source:          command.SourceWeb,
		UserID:          operatorID(r),
	}, 30*time.Second)
	if err != nil {
		WriteCommandError(w, err)
		return
	}

	// 3. 检查执行结果
	if !result.Success {
		WriteAgentFailure(w, result)
		return
	}

	// 4. 返回数据
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    result.Output,
	})
}

// operatorID 当前操作者（已认证用户）的 ID；访客为 0（这些接口要 2 级权限，正常走不到）
func operatorID(r *http.Request) int64 {
	id, _ := middleware.GetUserID(r.Context())
	return id
}
