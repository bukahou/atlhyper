package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
)

// catalogSvc 模型目录按给定的厂商返回，新建时照常保存
type catalogSvc struct {
	stubProviderSvc
	vendors []string
}

func (s *catalogSvc) ListAIModels(context.Context) ([]*database.AIProviderModel, error) {
	out := make([]*database.AIProviderModel, 0, len(s.vendors))
	for _, v := range s.vendors {
		out = append(out, &database.AIProviderModel{Provider: v, Model: v + "-model"})
	}
	return out, nil
}

func (s *catalogSvc) ListAIProviders(context.Context) ([]*database.AIProvider, error) {
	return nil, nil
}

type catalogResponse struct {
	DefaultProvider string `json:"defaultProvider"`
	Models          []struct {
		Provider       string `json:"provider"`
		KeyRequirement string `json:"keyRequirement"`
	} `json:"models"`
}

func listCatalog(t *testing.T, vendors []string) catalogResponse {
	t.Helper()
	h := NewAIProviderHandler(&catalogSvc{vendors: vendors})
	rec := postJSON(t, h.ProvidersHandler, http.MethodGet, "/api/v2/ai/providers", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("列表：%d %s", rec.Code, rec.Body)
	}
	var resp catalogResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

// 新建时默认选中的厂商由列表接口给出：Claude 在可选清单里时选 Claude
func TestListProviders_DefaultVendorIsClaude(t *testing.T) {
	resp := listCatalog(t, supportedProviders)
	if resp.DefaultProvider != "anthropic" {
		t.Errorf("默认厂商 = %q，应为 anthropic", resp.DefaultProvider)
	}
}

// Claude 不在可选清单里（模型目录里没有它的模型）时，默认选清单里的第一家，不选一个下拉里没有的厂商
func TestListProviders_DefaultVendorFallsBackToFirstListed(t *testing.T) {
	resp := listCatalog(t, []string{"openai", "ollama"})
	if resp.DefaultProvider != "openai" {
		t.Errorf("默认厂商 = %q，应为清单里的第一家 openai", resp.DefaultProvider)
	}
}

// 列表里每家厂商「要不要密钥」与新建时的校验是同一份判定
func TestListProviders_KeyRequirementMatchesCreateValidation(t *testing.T) {
	resp := listCatalog(t, supportedProviders)
	if len(resp.Models) != len(supportedProviders) {
		t.Fatalf("清单里 %d 家，应为 %d 家", len(resp.Models), len(supportedProviders))
	}
	for _, m := range resp.Models {
		if m.KeyRequirement == "" {
			t.Errorf("%s 没有给出要不要密钥", m.Provider)
			continue
		}
		h := NewAIProviderHandler(&stubProviderSvc{})
		rec := postJSON(t, h.ProvidersHandler, http.MethodPost, "/api/v2/ai/providers",
			`{"name":"n","provider":"`+m.Provider+`","model":"x","baseUrl":"http://llm.example.com"}`)
		wantCreated := m.KeyRequirement != "required"
		if gotCreated := rec.Code == http.StatusCreated; gotCreated != wantCreated {
			t.Errorf("%s：清单写 %s，不填密钥新建得到 %d", m.Provider, m.KeyRequirement, rec.Code)
		}
	}
}
