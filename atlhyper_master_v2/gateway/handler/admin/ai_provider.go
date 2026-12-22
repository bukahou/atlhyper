// atlhyper_master_v2/gateway/handler/ai_provider.go
// AI Provider 管理 API Handler
package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/service"
)

// AIProviderHandler AI Provider Handler
type AIProviderHandler struct {
	svc service.Service
}

// NewAIProviderHandler 创建 AIProviderHandler
func NewAIProviderHandler(svc service.Service) *AIProviderHandler {
	return &AIProviderHandler{svc: svc}
}

// ==================== Handlers ====================

// ProvidersHandler プロバイダー一覧・作成
// GET  /api/v2/ai/providers -> 一覧取得
// POST /api/v2/ai/providers -> 新規作成
func (h *AIProviderHandler) ProvidersHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.listProviders(w, r)
	case http.MethodPost:
		h.createProvider(w, r)
	default:
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ProviderHandler 单个模型：PUT 更新（只改给了的字段）、DELETE 删除（读走整份清单）
// /api/v2/ai/providers/{id}
func (h *AIProviderHandler) ProviderHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := providerIDOf(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodPut:
		h.updateProvider(w, r, id)
	case http.MethodDelete:
		h.deleteProvider(w, r, id)
	default:
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// providerIDOf 路径里的模型编号；不是正整数时已写出 400
func providerIDOf(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		handler.WriteError(w, http.StatusBadRequest, "invalid provider id")
		return 0, false
	}
	return id, true
}

// ==================== Implementation ====================

// listProviders プロバイダー一覧取得
func (h *AIProviderHandler) listProviders(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	providers, err := h.svc.ListAIProviders(ctx)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "failed to list providers")
		return
	}

	models := h.loadModelsGrouped(ctx)
	resp := ProviderListResponse{
		Providers:       make([]ProviderResponse, 0, len(providers)),
		Settings:        aiSettingsOf(providers),
		Models:          models,
		DefaultProvider: defaultVendorAmong(models),
	}

	for _, p := range providers {
		resp.Providers = append(resp.Providers, toProviderResponse(p))
	}

	handler.WriteJSON(w, http.StatusOK, resp)
}

// createProvider プロバイダー作成
func (h *AIProviderHandler) createProvider(w http.ResponseWriter, r *http.Request) {
	var req ProviderCreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Name == "" {
		handler.WriteError(w, http.StatusBadRequest, "name is required")
		return
	}
	if req.Provider == "" {
		handler.WriteError(w, http.StatusBadRequest, "provider is required")
		return
	}
	if !slices.Contains(supportedProviders, req.Provider) {
		handler.WriteError(w, http.StatusBadRequest, "unsupported provider type")
		return
	}
	if !vendorCreatable(req.Provider) {
		writeVendorNotCreatable(w)
		return
	}
	key, err := normalizeAPIKey(req.Provider, req.APIKey)
	if err != nil {
		handler.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.APIKey = key
	if req.APIKey == "" && apiKeyRequired(req.Provider) {
		handler.WriteError(w, http.StatusBadRequest, "apiKey is required")
		return
	}
	if req.Model == "" {
		handler.WriteError(w, http.StatusBadRequest, "model is required")
		return
	}
	if req.BaseURL != "" {
		if !isValidBaseURL(req.BaseURL) {
			handler.WriteError(w, http.StatusBadRequest, "invalid baseUrl format")
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	now := time.Now()
	provider := &database.AIProvider{
		Name:        req.Name,
		Provider:    req.Provider,
		APIKey:      req.APIKey,
		Model:       req.Model,
		BaseURL:     req.BaseURL,
		Description: req.Description,
		Status:      database.AIProviderStatusUnknown,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	plainKey := provider.APIKey // repo 保存时原地加密；响应掩码要基于明文
	if err := h.svc.CreateAIProvider(ctx, provider); err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "failed to create provider")
		return
	}
	provider.APIKey = plainKey
	recordCreatedID(r.Context(), provider.ID)

	handler.WriteJSON(w, http.StatusCreated, toProviderResponse(provider))
}

// updateProvider プロバイダー更新
func (h *AIProviderHandler) updateProvider(w http.ResponseWriter, r *http.Request, id int64) {
	var req ProviderUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	provider, err := h.svc.GetAIProviderByID(ctx, id)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "failed to get provider")
		return
	}
	if provider == nil {
		handler.WriteError(w, http.StatusNotFound, "provider not found")
		return
	}

	if req.Name != nil {
		provider.Name = *req.Name
	}
	if req.Provider != nil && *req.Provider != provider.Provider {
		if !slices.Contains(supportedProviders, *req.Provider) {
			handler.WriteError(w, http.StatusBadRequest, "unsupported provider type")
			return
		}
		// 换厂商与新建同一个规则；厂商不变的修改（已接入的不可新建厂商）放行
		if !vendorCreatable(*req.Provider) {
			writeVendorNotCreatable(w)
			return
		}
		provider.Provider = *req.Provider
	}
	if req.APIKey != nil {
		key, err := normalizeAPIKey(provider.Provider, *req.APIKey)
		if err != nil {
			handler.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		*req.APIKey = key
	}
	if req.APIKey != nil && *req.APIKey != "" {
		provider.APIKey = *req.APIKey
	}
	if req.Model != nil {
		provider.Model = *req.Model
	}
	if req.BaseURL != nil {
		// 空字符串 = 清空（恢复该 provider 的默认地址）；非空与创建同样校验
		if *req.BaseURL != "" && !isValidBaseURL(*req.BaseURL) {
			handler.WriteError(w, http.StatusBadRequest, "invalid baseUrl format")
			return
		}
		provider.BaseURL = *req.BaseURL
	}
	if req.Description != nil {
		provider.Description = *req.Description
	}
	provider.UpdatedAt = time.Now()

	plainKey := provider.APIKey // repo 保存时原地加密；响应掩码要基于明文
	if err := h.svc.UpdateAIProvider(ctx, provider); err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "failed to update provider")
		return
	}
	provider.APIKey = plainKey

	handler.WriteJSON(w, http.StatusOK, toProviderResponse(provider))
}

// deleteProvider プロバイダー削除
func (h *AIProviderHandler) deleteProvider(w http.ResponseWriter, r *http.Request, id int64) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := h.svc.DeleteAIProvider(ctx, id); err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "failed to delete provider")
		return
	}

	handler.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// writeVendorNotCreatable 选了新建时不可选的厂商
func writeVendorNotCreatable(w http.ResponseWriter) {
	handler.WriteFieldProblem(w, "provider", problemVendorNotCreatable, nil, "this provider can no longer be added")
}
