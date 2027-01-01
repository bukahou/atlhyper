// ops_pod_logs.go 读 Pod 日志。

package k8s

import (
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
	"AtlHyper/model/kube"
)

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

// PodLogsView 日志与这次实际读的是哪个容器
type PodLogsView struct {
	Logs       string            `json:"logs"`
	Container  string            `json:"container"`
	Previous   bool              `json:"previous"`
	TailLines  int               `json:"tailLines"`
	Containers []PodLogContainer `json:"containers"`
}

// PodReader 读快照里的 Pod（日志弹窗要容器清单、默认容器）
type PodReader interface {
	GetPods(ctx context.Context, clusterID string, opts model.PodQueryOpts) ([]cluster.Pod, error)
}

// ==================== Handler 方法 ====================

// PodLogs 获取 Pod 日志（同步等待）
// POST /api/v2/ops/pods/logs
func (h *OpsHandler) PodLogs(w http.ResponseWriter, r *http.Request) {
	var req PodLogsRequest
	if !decodeOpsRequest(w, r, &req) {
		return
	}
	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "clusterId、namespace、name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)
	if req.TailLines == 0 {
		req.TailLines = podLogsDefaultLines
	}
	if req.TailLines < 1 || req.TailLines > podLogsMaxLines {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, fmt.Sprintf("tailLines 要在 1 到 %d 之间", podLogsMaxLines))
		return
	}
	containers, err := h.podLogContainers(r.Context(), req.ClusterID, req.Namespace, req.Name)
	if err != nil {
		handler.WriteInternalError(w, "读 Pod 失败", err)
		return
	}
	if req.Container == "" && len(containers) > 0 {
		req.Container = containers[0].Name
	}
	if req.Container != "" && len(containers) > 0 && !slices.ContainsFunc(containers, func(c PodLogContainer) bool { return c.Name == req.Container }) {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "这个 Pod 里没有这个容器")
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
		handler.WriteCommandError(w, err)
		return
	}

	if !result.Success {
		handler.WriteAgentFailure(w, result)
		return
	}
	if containers == nil {
		containers = []PodLogContainer{}
	}
	handler.WriteJSON(w, http.StatusOK, opsReadResponse[PodLogsView]{Message: "获取成功", Data: PodLogsView{
		Logs:       result.Output,
		Container:  req.Container,
		Previous:   req.Previous,
		TailLines:  req.TailLines,
		Containers: containers,
	}})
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
			if kube.IsSidecarContainer(c.Name) {
				side = append(side, item)
			} else {
				main = append(main, item)
			}
		}
		return append(main, side...), nil
	}
	return nil, nil
}
