// ops_key_values.go 读 ConfigMap 与 Secret 的内容。

package handler

import (
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

// KeyValuesRequest 读 ConfigMap / Secret 键值的请求
type KeyValuesRequest struct {
	ClusterID string `json:"clusterId"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// ConfigMapData 获取 ConfigMap 数据（同步等待）
// POST /api/v2/ops/configmaps/data
func (h *OpsHandler) ConfigMapData(w http.ResponseWriter, r *http.Request) {
	h.readKeyValues(w, r, command.ActionGetConfigMap, "ConfigMap")
}

// SecretData 获取 Secret 数据（同步等待）
// POST /api/v2/ops/secrets/data
func (h *OpsHandler) SecretData(w http.ResponseWriter, r *http.Request) {
	h.readKeyValues(w, r, command.ActionGetSecret, "Secret")
}

// readKeyValues 经指令通道读 ConfigMap / Secret 的键值（30 秒超时），解开后原样交给页面
func (h *OpsHandler) readKeyValues(w http.ResponseWriter, r *http.Request, action, kind string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req KeyValuesRequest
	if !decodeOpsRequest(w, r, &req) {
		return
	}
	if req.ClusterID == "" || req.Namespace == "" || req.Name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "clusterId、namespace、name 不能为空")
		return
	}
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Name)

	result, err := h.svc.ExecuteCommandSync(r.Context(), &model.CreateCommandRequest{
		ClusterID:       req.ClusterID,
		Action:          action,
		TargetKind:      kind,
		TargetNamespace: req.Namespace,
		TargetName:      req.Name,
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

	values, err := decodeKeyValues(result.Output)
	if err != nil {
		WriteInternalError(w, "Station 返回的内容无法解析", err)
		return
	}
	writeJSON(w, http.StatusOK, opsReadResponse[map[string]string]{Message: "获取成功", Data: values})
}

// decodeKeyValues Agent 把键值编成 JSON 放在 Output 里；空或 null 为没有键
func decodeKeyValues(output string) (map[string]string, error) {
	var values map[string]string
	if output != "" {
		if err := json.Unmarshal([]byte(output), &values); err != nil {
			return nil, fmt.Errorf("decode key values: %w", err)
		}
	}
	if values == nil {
		values = map[string]string{}
	}
	return values, nil
}
