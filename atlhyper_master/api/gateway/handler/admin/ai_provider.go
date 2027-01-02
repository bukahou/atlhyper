// AI Provider 管理 API Handler
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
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
		handler.WriteInternalErrorNoCause(w, "failed to list providers", err)
		return
	}

	keys, err := h.svc.ListAIKeys(ctx)
	if err != nil {
		handler.WriteInternalErrorNoCause(w, "failed to list keys", err)
		return
	}

	models, err := h.loadModelsGrouped(ctx)
	if err != nil {
		handler.WriteInternalErrorNoCause(w, "读取型号目录失败", err)
		return
	}
	resp := ProviderListResponse{
		Providers:       make([]ProviderResponse, 0, len(providers)),
		Keys:            make([]AIKeyResponse, 0, len(keys)),
		Settings:        aiSettingsOf(providers),
		Models:          models,
		DefaultProvider: defaultVendorAmong(models),
	}

	for _, p := range providers {
		resp.Providers = append(resp.Providers, toProviderResponse(p))
	}
	for _, k := range keys {
		resp.Keys = append(resp.Keys, toAIKeyResponse(k, providers))
	}

	handler.WriteJSON(w, http.StatusOK, resp)
}

// createProvider 接入一个模型：用已有的哪一把密钥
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
	if req.Model == "" {
		handler.WriteError(w, http.StatusBadRequest, "model is required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	key, ok := h.keyForModel(ctx, w, req.KeyID, "")
	if !ok {
		return
	}

	now := time.Now()
	provider := &database.AIProvider{
		Name:        req.Name,
		Model:       req.Model,
		Description: req.Description,
		Status:      database.AIProviderStatusUnknown,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	useKey(provider, key)
	if err := h.svc.CreateAIProvider(ctx, provider); err != nil {
		writeModelNotSaved(w, "failed to create provider", err)
		return
	}
	recordCreatedID(r.Context(), provider.ID)

	handler.WriteJSON(w, http.StatusCreated, toProviderResponse(provider))
}

// updateProvider 改一个模型：名字、说明、模型名、换用另一把密钥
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
		handler.WriteInternalErrorNoCause(w, "failed to get provider", err)
		return
	}
	if provider == nil {
		handler.WriteError(w, http.StatusNotFound, "provider not found")
		return
	}

	if req.Name != nil {
		provider.Name = *req.Name
	}
	if req.KeyID != nil && *req.KeyID != provider.KeyID {
		key, ok := h.keyForModel(ctx, w, *req.KeyID, provider.Provider)
		if !ok {
			return
		}
		useKey(provider, key)
	}
	if req.Model != nil {
		provider.Model = *req.Model
	}
	if req.Description != nil {
		provider.Description = *req.Description
	}
	provider.UpdatedAt = time.Now()

	if err := h.svc.UpdateAIProvider(ctx, provider); err != nil {
		writeModelNotSaved(w, "failed to update provider", err)
		return
	}

	handler.WriteJSON(w, http.StatusOK, toProviderResponse(provider))
}

// keyForModel 模型要用的那把密钥；没有这一把、或是新建时不可选的厂商（vendorNow 是模型现在的厂商：没换厂商的放行）时已写出 400
func (h *AIProviderHandler) keyForModel(ctx context.Context, w http.ResponseWriter, keyID int64, vendorNow string) (*database.AIKey, bool) {
	key, err := h.svc.GetAIKeyByID(ctx, keyID)
	if err != nil {
		handler.WriteInternalError(w, "读取模型密钥失败", err)
		return nil, false
	}
	if key == nil {
		writeKeyNotFound(w)
		return nil, false
	}
	if key.Provider != vendorNow && !vendorCreatable(key.Provider) {
		writeVendorNotCreatable(w)
		return nil, false
	}
	return key, true
}

// writeKeyNotFound 选的那把密钥没有
func writeKeyNotFound(w http.ResponseWriter) {
	handler.WriteFieldProblem(w, "keyId", model.ProblemNotAllowed, nil, "key not found")
}

// writeModelNotSaved 模型没有写下去：选好的密钥刚被删掉的与选了没有的一样说，别的是服务端出错
func writeModelNotSaved(w http.ResponseWriter, message string, err error) {
	if errors.Is(err, database.ErrAIKeyGone) {
		writeKeyNotFound(w)
		return
	}
	handler.WriteInternalErrorNoCause(w, message, err)
}

// useKey 模型改用这把密钥（响应里的厂商、地址、掩码跟着它）
func useKey(p *database.AIProvider, k *database.AIKey) {
	p.KeyID, p.Provider, p.BaseURL, p.APIKey, p.KeyUnreadable = k.ID, k.Provider, k.BaseURL, k.APIKey, k.Unreadable
}

// deleteProvider プロバイダー削除
func (h *AIProviderHandler) deleteProvider(w http.ResponseWriter, r *http.Request, id int64) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := h.svc.DeleteAIProvider(ctx, id); err != nil {
		handler.WriteInternalErrorNoCause(w, "failed to delete provider", err)
		return
	}

	handler.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// problemKeyJustChanged 看到的那一份之后刚被别人改过
const problemKeyJustChanged = "just_changed"

// writeVendorNotCreatable 选了新建时不可选的厂商
func writeVendorNotCreatable(w http.ResponseWriter) {
	handler.WriteFieldProblem(w, "provider", problemVendorNotCreatable, nil, "this provider can no longer be added")
}
