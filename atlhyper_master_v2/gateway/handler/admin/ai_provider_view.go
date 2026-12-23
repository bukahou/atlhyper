// ai_provider_view.go AI 服务商接口的请求与响应结构，与从库里的记录组装响应（密钥只给遮住的样子）。

package admin

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/database"
)

// ==================== Response Types ====================

// ProviderResponse プロバイダー情報レスポンス
type ProviderResponse struct {
	ID                    int64    `json:"id"`
	Name                  string   `json:"name"`
	Provider              string   `json:"provider"`
	Model                 string   `json:"model"`
	BaseURL               string   `json:"baseUrl,omitempty"`
	Description           string   `json:"description"`
	APIKeyMasked          string   `json:"apiKeyMasked"`
	APIKeySet             bool     `json:"apiKeySet"`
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

// ProviderListResponse 模型列表：已接入的模型、AI 设置、可选的厂商与各家的预设模型
type ProviderListResponse struct {
	Providers       []ProviderResponse  `json:"providers"`
	Settings        AISettingsResponse  `json:"settings"`
	Models          []ProviderModelInfo `json:"models"`
	DefaultProvider string              `json:"defaultProvider"` // 新建时默认选中的厂商（models 里的一家）
}

// ProviderModelInfo 一家厂商：显示名、预设模型、新建时对密钥的要求、新建时可不可选
type ProviderModelInfo struct {
	Provider       string   `json:"provider"`
	Name           string   `json:"name"`
	Models         []string `json:"models"`
	KeyRequirement string   `json:"keyRequirement"`
	Creatable      bool     `json:"creatable"`
}

// ProviderCreateRequest プロバイダー作成リクエスト
type ProviderCreateRequest struct {
	Name        string `json:"name"`
	Provider    string `json:"provider"`
	APIKey      string `json:"apiKey"`
	Model       string `json:"model"`
	BaseURL     string `json:"baseUrl"`
	Description string `json:"description"`
}

// ProviderUpdateRequest プロバイダー更新リクエスト
type ProviderUpdateRequest struct {
	Name        *string `json:"name,omitempty"`
	Provider    *string `json:"provider,omitempty"`
	APIKey      *string `json:"apiKey,omitempty"`
	Model       *string `json:"model,omitempty"`
	BaseURL     *string `json:"baseUrl,omitempty"`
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
		Provider:              p.Provider,
		Model:                 p.Model,
		BaseURL:               p.BaseURL,
		Description:           p.Description,
		APIKeyMasked:          maskAPIKey(p.APIKey),
		APIKeySet:             p.APIKey != "",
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
func (h *AIProviderHandler) loadModelsGrouped(ctx context.Context) []ProviderModelInfo {
	models, err := h.svc.ListAIModels(ctx)
	if err != nil {
		log.Warn("读取模型目录失败，可选模型先给空", "err", err)
		return []ProviderModelInfo{}
	}

	grouped := make(map[string][]string)
	for _, m := range models {
		grouped[m.Provider] = append(grouped[m.Provider], m.Model)
	}

	result := []ProviderModelInfo{}
	for _, v := range providerVendors {
		if ms, ok := grouped[v.id]; ok {
			result = append(result, ProviderModelInfo{
				Provider:       v.id,
				Name:           v.name,
				Models:         ms,
				KeyRequirement: v.keyRequirement,
				Creatable:      v.creatable,
			})
		}
	}

	return result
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
