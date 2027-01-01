// ai_provider_roles.go 设置一个服务商担任哪几个角色。

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/investigate/ai"
)

// ProviderRolesHandler Provider 角色分配
// PUT /api/v2/ai/providers/{id}/roles → 设置角色
func (h *AIProviderHandler) ProviderRolesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	id, ok := providerIDOf(w, r)
	if !ok {
		return
	}

	var req struct {
		Roles []string `json:"roles"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// 校验角色有效性
	for _, role := range req.Roles {
		if !ai.IsValidRole(role) {
			handler.WriteError(w, http.StatusBadRequest, "invalid role: "+role)
			return
		}
	}

	// 校验互斥约束
	providers, err := h.svc.ListAIProviders(ctx)
	if err != nil {
		log.Warn("获取 Provider 列表失败", "err", err)
		handler.WriteError(w, http.StatusInternalServerError, "读取 AI 提供商失败")
		return
	}
	for _, role := range req.Roles {
		for _, p := range providers {
			if p.ID == id {
				continue
			}
			for _, existingRole := range p.Roles {
				if existingRole == role {
					handler.WriteError(w, http.StatusConflict,
						"角色 "+role+" 已被 ["+p.Name+"] 持有，请先移除")
					return
				}
			}
		}
	}

	// 更新角色
	if err := h.svc.UpdateAIProviderRoles(ctx, id, req.Roles); err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "failed to update roles")
		return
	}

	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "角色更新成功",
		"roles":   req.Roles,
	})
}
