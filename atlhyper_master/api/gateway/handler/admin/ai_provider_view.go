// ai_provider_view.go AI 服务商接口的请求与响应结构，与从库里的记录组装响应（密钥只给遮住的样子）。

package admin

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// ==================== Response Types ====================

// ProviderResponse プロバイダー情報レスポンス
type ProviderResponse struct {
	ID                    int64    `json:"id"`
	Name                  string   `json:"name"`
	KeyID                 int64    `json:"keyId"`    // 用哪一把密钥（列表的 keys 里）
	Provider              string   `json:"provider"` // 厂商、地址、掩码、状态取自那把密钥
	Model                 string   `json:"model"`
	BaseURL               string   `json:"baseUrl,omitempty"`
	Description           string   `json:"description"`
	APIKeyMasked          string   `json:"apiKeyMasked"`
	KeyState              string   `json:"keyState"`
	Roles                 []string `json:"roles"`
	ContextWindowOverride int      `json:"contextWindowOverride"`
	Status                string   `json:"status"`
	TotalRequests         int64    `json:"totalRequests"`
	TotalTokens           int64    `json:"totalTokens"`
	TotalCost             float64  `json:"totalCost"`
	LastUsedAt            *string  `json:"lastUsedAt,omitempty"`
	LastError             string   `json:"lastError,omitempty"`
	LastErrorAt           *string  `json:"lastErrorAt,omitempty"` // 上一次出错的时间（RFC 3339，UTC）；调用成功后清空
	CreatedAt             string   `json:"createdAt"`
	UpdatedAt             string   `json:"updatedAt"`
}

// AISettingsResponse AI 设置：是否已有模型负责对话（工具超时等限制见 /api/v2/ai/autonomy 的 limits）
type AISettingsResponse struct {
	ChatReady bool `json:"chatReady"`
}

// 一把密钥的状态
const (
	aiKeySet        = "set"        // 存着
	aiKeyNone       = "none"       // 没有密钥：集群身份，或自己部署的服务
	aiKeyUnreadable = "unreadable" // 存着，但现有的加密密钥解不开，要重新填
	aiKeyNeeded     = "needed"     // 没有密钥，却自己填了接口地址：不发请求，要补上密钥，或去掉地址
)

func keyState(vendor, baseURL, apiKey string, unreadable bool) string {
	switch {
	case apiKey != "":
		return aiKeySet
	case unreadable:
		return aiKeyUnreadable
	case !llm.KeylessAddressAllowed(vendor, baseURL):
		return aiKeyNeeded
	}
	return aiKeyNone
}

// AIKeyResponse 一把模型密钥：只给掩码
type AIKeyResponse struct {
	ID        int64       `json:"id"`
	Name      string      `json:"name"` // 备注名，可空
	Provider  string      `json:"provider"`
	BaseURL   string      `json:"baseUrl"` // 空 = 这家的默认地址
	State     string      `json:"state"`
	Masked    string      `json:"masked"` // state 不是 set 时为空
	UsedBy    []AIKeyUser `json:"usedBy"` // 用着它的模型；没有为空数组
	UpdatedAt string      `json:"updatedAt"`
}

// AIKeyUser 用着一把密钥的模型
type AIKeyUser struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`
}

// toAIKeyResponse providers 是现在全部的模型（从里面挑出用着它的）
func toAIKeyResponse(k *database.AIKey, providers []*database.AIProvider) AIKeyResponse {
	out := AIKeyResponse{ID: k.ID, Name: k.Name, Provider: k.Provider, BaseURL: k.BaseURL, State: keyState(k.Provider, k.BaseURL, k.APIKey, k.Unreadable), Masked: maskAPIKey(k.APIKey),
		UsedBy: []AIKeyUser{}, UpdatedAt: k.UpdatedAt.UTC().Format(time.RFC3339)}
	for _, p := range providers {
		if p.KeyID == k.ID {
			out.UsedBy = append(out.UsedBy, AIKeyUser{ID: p.ID, Name: p.Name, Model: p.Model})
		}
	}
	return out
}

// ProviderListResponse 模型列表：已接入的模型、模型密钥、AI 设置、可选的厂商与各家的预设模型
type ProviderListResponse struct {
	Providers       []ProviderResponse  `json:"providers"`
	Keys            []AIKeyResponse     `json:"keys"`
	Settings        AISettingsResponse  `json:"settings"`
	Models          []ProviderModelInfo `json:"models"`
	DefaultProvider string              `json:"defaultProvider"` // 新建时默认选中的厂商（models 里的一家）
}

// ProviderModelInfo 一家厂商：显示名、预设模型、新建时对密钥与接口地址的要求、新建时可不可选
type ProviderModelInfo struct {
	Provider        string   `json:"provider"`
	Name            string   `json:"name"`
	Models          []string `json:"models"` // 空数组 = 没有预设，型号由人填
	KeyRequirement  string   `json:"keyRequirement"`
	BaseURLRequired bool     `json:"baseUrlRequired"`
	Creatable       bool     `json:"creatable"`
}

// ProviderCreateRequest 接入一个模型：用哪把密钥、哪个模型
type ProviderCreateRequest struct {
	Name        string `json:"name"`
	KeyID       int64  `json:"keyId"`
	Model       string `json:"model"`
	Description string `json:"description"`
}

// ProviderUpdateRequest 改一个模型；不给的不改
type ProviderUpdateRequest struct {
	Name        *string `json:"name,omitempty"`
	KeyID       *int64  `json:"keyId,omitempty"`
	Model       *string `json:"model,omitempty"`
	Description *string `json:"description,omitempty"`
}

// aiSettingsOf 是否已有模型负责对话（有模型持有 chat 用途才能开对话）
func aiSettingsOf(providers []*database.AIProvider) AISettingsResponse {
	var resp AISettingsResponse
	for _, p := range providers {
		if slices.Contains(p.Roles, ai.RoleChat) {
			resp.ChatReady = true
			break
		}
	}
	return resp
}

// ==================== Helpers ====================

// toProviderResponse DB モデルをレスポンスに変換
func toProviderResponse(p *database.AIProvider) ProviderResponse {
	roles := p.Roles
	if roles == nil {
		roles = []string{}
	}
	resp := ProviderResponse{
		ID:                    p.ID,
		Name:                  p.Name,
		KeyID:                 p.KeyID,
		Provider:              p.Provider,
		Model:                 p.Model,
		BaseURL:               p.BaseURL,
		Description:           p.Description,
		APIKeyMasked:          maskAPIKey(p.APIKey),
		KeyState:              keyState(p.Provider, p.BaseURL, p.APIKey, p.KeyUnreadable),
		Roles:                 roles,
		ContextWindowOverride: p.ContextWindowOverride,
		Status:                p.Status,
		TotalRequests:         p.TotalRequests,
		TotalTokens:           p.TotalTokens,
		TotalCost:             p.TotalCost,
		LastError:             p.LastError,
		CreatedAt:             p.CreatedAt.Format(time.RFC3339),
		UpdatedAt:             p.UpdatedAt.Format(time.RFC3339),
	}
	if p.LastUsedAt != nil {
		s := p.LastUsedAt.Format(time.RFC3339)
		resp.LastUsedAt = &s
	}
	if p.LastErrorAt != nil {
		s := p.LastErrorAt.UTC().Format(time.RFC3339)
		resp.LastErrorAt = &s
	}
	return resp
}

// ==================== AI Reports (調用歴史) ====================

// ==================== Helpers ====================

// loadModelsGrouped プロバイダー別モデル一覧取得
func (h *AIProviderHandler) loadModelsGrouped(ctx context.Context) ([]ProviderModelInfo, error) {
	models, err := h.svc.ListAIModels(ctx)
	if err != nil {
		return nil, err
	}

	grouped := make(map[string][]string)
	for _, m := range models {
		grouped[m.Provider] = append(grouped[m.Provider], m.Model)
	}

	result := []ProviderModelInfo{}
	for _, v := range llm.Vendors() {
		ms, ok := grouped[v.ID]
		if !ok && !v.ModelsTyped {
			continue
		}
		result = append(result, ProviderModelInfo{
			Provider:        v.ID,
			Name:            v.Name,
			Models:          append([]string{}, ms...),
			KeyRequirement:  string(v.KeyRequirement),
			BaseURLRequired: v.AddressRequired,
			Creatable:       v.Creatable,
		})
	}

	return result, nil
}

// maskAPIKey 展示用掩码：前 4 位 + **** + 后 4 位（≤ 8 位全部遮住）
func maskAPIKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 8 {
		return "****"
	}
	return key[:4] + "****" + key[len(key)-4:]
}
