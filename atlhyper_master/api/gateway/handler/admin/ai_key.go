package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 模型密钥：一把密钥（连同厂商与接口地址）下面可以接任意多个模型。密钥只写不读，给出去的只有掩码。
// 列表随模型列表一起给（GET /api/v2/ai/providers 的 keys）

// maxAIKeyNameLength 备注名最多多少个字
const maxAIKeyNameLength = 80

// AIKeyRequest 新建、修改密钥的请求；修改时不给的不改，apiKey 不给或为空 = 不换
type AIKeyRequest struct {
	Name     *string `json:"name,omitempty"`
	Provider *string `json:"provider,omitempty"`
	APIKey   string  `json:"apiKey,omitempty"`
	BaseURL  *string `json:"baseUrl,omitempty"`
}

// AIKeysHandler 新建密钥
// POST /api/v2/ai/keys
func (h *AIProviderHandler) AIKeysHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeAIKeyRequest(w, r)
	if !ok {
		return
	}
	k := &database.AIKey{}
	if req.Provider != nil {
		k.Provider = *req.Provider
	}
	if req.Name != nil {
		k.Name = *req.Name
	}
	if req.BaseURL != nil {
		k.BaseURL = *req.BaseURL
	}
	if !vendorChoosable(w, k.Provider) {
		return
	}
	if k.APIKey, ok = readAPIKey(w, k.Provider, req.APIKey); !ok {
		return
	}
	if k.APIKey == "" && apiKeyRequired(k.Provider) {
		handler.WriteFieldProblem(w, "apiKey", model.ProblemRequired, nil, "apiKey is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	k.CreatedAt = time.Now()
	k.UpdatedAt = k.CreatedAt
	if err := h.svc.CreateAIKey(ctx, k); err != nil {
		writeAIKeyError(w, err)
		return
	}
	recordCreatedID(r.Context(), k.ID)
	handler.WriteJSON(w, http.StatusCreated, toAIKeyResponse(k, nil))
}

// AIKeyHandler 单把密钥：PUT 修改（用着它的模型都跟着变）、DELETE 删除（还有模型在用时不删）
// /api/v2/ai/keys/{id}
func (h *AIProviderHandler) AIKeyHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := providerIDOf(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if r.Method == http.MethodDelete {
		if err := h.svc.DeleteAIKey(ctx, id); err != nil {
			writeAIKeyError(w, err)
			return
		}
		handler.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
		return
	}
	h.updateAIKey(ctx, w, r, id)
}

func (h *AIProviderHandler) updateAIKey(ctx context.Context, w http.ResponseWriter, r *http.Request, id int64) {
	req, ok := decodeAIKeyRequest(w, r)
	if !ok {
		return
	}
	was, err := h.svc.GetAIKeyByID(ctx, id)
	if err != nil {
		writeAIKeyError(w, err)
		return
	}
	if was == nil {
		writeAIKeyError(w, model.ErrAIKeyNotFound)
		return
	}
	vendor := was.Provider
	if req.Provider != nil && *req.Provider != vendor {
		vendor = *req.Provider
		if !vendorChoosable(w, vendor) {
			return
		}
	}
	apiKey, ok := readAPIKey(w, vendor, req.APIKey)
	if !ok {
		return
	}
	if apiKey == "" && was.APIKey == "" && !was.Unreadable && apiKeyRequired(vendor) {
		handler.WriteFieldProblem(w, "apiKey", model.ProblemRequired, nil, "apiKey is required")
		return
	}
	k, err := h.svc.UpdateAIKey(ctx, id, model.AIKeyChange{Name: req.Name, Provider: req.Provider, BaseURL: req.BaseURL, APIKey: apiKey})
	if err != nil {
		writeAIKeyError(w, err)
		return
	}
	providers, err := h.svc.ListAIProviders(ctx)
	if err != nil {
		handler.WriteInternalError(w, "读取用着这把密钥的模型失败", err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, toAIKeyResponse(k, providers))
}

// decodeAIKeyRequest 读请求体，规整名字与地址，核对写法；不合格时已写出 400
func decodeAIKeyRequest(w http.ResponseWriter, r *http.Request) (AIKeyRequest, bool) {
	var req AIKeyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "invalid request body")
		return req, false
	}
	if req.Name != nil {
		*req.Name = strings.TrimSpace(*req.Name)
		if len([]rune(*req.Name)) > maxAIKeyNameLength {
			handler.WriteFieldProblem(w, "name", model.ProblemTooLong, map[string]any{"max": maxAIKeyNameLength}, "name is too long")
			return req, false
		}
	}
	if req.BaseURL != nil {
		*req.BaseURL = strings.TrimSpace(*req.BaseURL) // 空串 = 用这家的默认地址
		if problem := baseURLProblem(*req.BaseURL); problem != "" {
			handler.WriteFieldProblem(w, "baseUrl", problem, nil, "invalid baseUrl")
			return req, false
		}
	}
	return req, true
}

// vendorChoosable 新建、或把已有的换成它时能不能选这家；不能时已写出 400
func vendorChoosable(w http.ResponseWriter, vendor string) bool {
	if _, known := llm.VendorOf(vendor); !known {
		handler.WriteFieldProblem(w, "provider", model.ProblemNotAllowed, nil, "unsupported provider type")
		return false
	}
	if !vendorCreatable(vendor) {
		writeVendorNotCreatable(w)
		return false
	}
	return true
}

func readAPIKey(w http.ResponseWriter, vendor, raw string) (string, bool) {
	key, err := normalizeAPIKey(vendor, raw)
	if err != nil {
		handler.WriteFieldProblem(w, "apiKey", model.ProblemFormat, nil, err.Error())
		return "", false
	}
	return key, true
}

func writeAIKeyError(w http.ResponseWriter, err error) {
	var problem *model.InputProblem
	switch {
	case errors.As(err, &problem):
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrAIKeyInUse) {
			status = http.StatusConflict
		}
		handler.WriteInputProblem(w, status, problem)
	case errors.Is(err, model.ErrAIKeyNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "模型密钥不存在")
	case errors.Is(err, model.ErrAIKeyChanged):
		handler.WriteInputProblem(w, http.StatusConflict, &model.InputProblem{Kind: err, Field: "id", Problem: problemKeyJustChanged, Message: "刷新后再改"})
	default:
		handler.WriteInternalError(w, "模型密钥没有保存", err)
	}
}
