package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// catalogSvc 模型目录按给定的厂商返回，新建时照常保存
type catalogSvc struct {
	service.Service
	vendors []string
}

func (s *catalogSvc) ListAIKeys(context.Context) ([]*database.AIKey, error) { return nil, nil }

func (s *catalogSvc) CreateAIKey(context.Context, *database.AIKey) error { return nil }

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

// stoppedVendor 新建时不可选的一家，只在这个包的测试里登记：现有的各家都可选，「不可选」这条规则靠它核对
const stoppedVendor = "stopped-vendor"

func init() {
	llm.Register(llm.Vendor{ID: stoppedVendor, Name: "Stopped", Order: 99, KeyRequirement: llm.KeyRequired,
		New: func(llm.Config) (llm.LLMClient, error) { return nil, errors.New("测试里不建客户端") }})
}

// vendorIDs 程序登记的各家，照下拉里的先后
func vendorIDs() (ids []string) {
	for _, v := range llm.Vendors() {
		if v.ID != stoppedVendor {
			ids = append(ids, v.ID)
		}
	}
	return ids
}

type catalogResponse struct {
	DefaultProvider string `json:"defaultProvider"`
	Models          []struct {
		Provider       string `json:"provider"`
		KeyRequirement string `json:"keyRequirement"`
		Creatable      bool   `json:"creatable"`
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
	resp := listCatalog(t, vendorIDs())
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

// 列表里每家厂商「要不要密钥」与新建时的校验是同一份判定（只对新建时可选的厂商）
func TestListProviders_KeyRequirementMatchesCreateValidation(t *testing.T) {
	resp := listCatalog(t, vendorIDs())
	if len(resp.Models) != len(vendorIDs()) {
		t.Fatalf("清单里 %d 家，应为 %d 家", len(resp.Models), len(vendorIDs()))
	}
	for _, m := range resp.Models {
		if m.KeyRequirement == "" {
			t.Errorf("%s 没有给出要不要密钥", m.Provider)
			continue
		}
		if !m.Creatable {
			continue
		}
		h := NewAIProviderHandler(&catalogSvc{})
		rec := postJSON(t, h.AIKeysHandler, http.MethodPost, "/api/v2/ai/keys", `{"provider":"`+m.Provider+`","baseUrl":"http://llm.example.com"}`)
		wantCreated := m.KeyRequirement != "required"
		if gotCreated := rec.Code == http.StatusCreated; gotCreated != wantCreated {
			t.Errorf("%s：清单写 %s，不填密钥新建得到 %d", m.Provider, m.KeyRequirement, rec.Code)
		}
	}
}

// 列表里每家都给出「新建时可选」，与新建接口的判定是同一份：可选的不因厂商被拒，不可选的一律 400 + not_creatable。
// 不可选的仍在清单里（已接入的照常显示、编辑），只是不可新建
func TestListProviders_CreatableMatchesCreateValidation(t *testing.T) {
	resp := listCatalog(t, append(vendorIDs(), stoppedVendor))
	creatable := map[string]bool{}
	for _, m := range resp.Models {
		creatable[m.Provider] = m.Creatable
		h := NewAIProviderHandler(&catalogSvc{})
		rec := postJSON(t, h.AIKeysHandler, http.MethodPost, "/api/v2/ai/keys", `{"provider":"`+m.Provider+`","apiKey":"sk-placeholder-0000","baseUrl":"http://llm.example.com"}`)
		if gotCreated := rec.Code == http.StatusCreated; gotCreated != m.Creatable {
			t.Errorf("%s：清单写 creatable=%v，带密钥新建得到 %d %s", m.Provider, m.Creatable, rec.Code, rec.Body)
		}
		if !m.Creatable {
			assertNotCreatable(t, rec)
		}
	}
	want := map[string]bool{"gemini": true, "openai": true, "anthropic": true, "ollama": true, "bedrock": true, "openai-compatible": true, stoppedVendor: false}
	for id, ok := range want {
		if got, listed := creatable[id]; !listed || got != ok {
			t.Errorf("%s：creatable=%v（列出=%v），应为 %v", id, got, listed, ok)
		}
	}
}

// 默认厂商必须是新建时可选的：清单里排在前面的是不可新建的厂商时，也跳过它们
func TestListProviders_DefaultVendorIsCreatable(t *testing.T) {
	if !vendorCreatable(preselectedVendor()) {
		t.Fatalf("默认厂商 %s 不可新建", preselectedVendor())
	}
	if resp := listCatalog(t, []string{stoppedVendor, "ollama"}); resp.DefaultProvider != "ollama" {
		t.Errorf("默认厂商 = %q，应为可新建的 ollama", resp.DefaultProvider)
	}
	if resp := listCatalog(t, []string{stoppedVendor}); resp.DefaultProvider == stoppedVendor {
		t.Errorf("默认厂商 = %q，不该是不可新建的那家", resp.DefaultProvider)
	}
}

// assertNotCreatable 不可新建的厂商：400、稳定的原因代码，提示标在厂商一栏
func assertNotCreatable(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	var body struct {
		Code    string `json:"code"`
		Field   string `json:"field"`
		Problem string `json:"problem"`
	}
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &body) != nil ||
		body.Code != "invalid_params" || body.Field != "provider" || body.Problem != "not_creatable" {
		t.Errorf("应 400 + invalid_params / provider / not_creatable，得到 %d %s", rec.Code, rec.Body)
	}
}

// noCatalog 型号目录读不出来，别的照常
type noCatalog struct{ catalogSvc }

func (noCatalog) ListAIModels(context.Context) ([]*database.AIProviderModel, error) {
	return nil, errors.New("database is locked")
}

// 型号目录读不出来：报错，⛔ 不给成空清单（页面会说成一个型号都没有）
func TestListProviders_CatalogUnreadable(t *testing.T) {
	rec := postJSON(t, NewAIProviderHandler(&noCatalog{}).ProvidersHandler, http.MethodGet, "/api/v2/ai/providers", "")
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"code":"internal"`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
