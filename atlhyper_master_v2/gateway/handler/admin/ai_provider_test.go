package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/service"
)

// stubProviderSvc 模拟 repo 的行为：保存时把 key 原地加密
type stubProviderSvc struct {
	service.Service
	saved *database.AIProvider
}

func (s *stubProviderSvc) CreateAIProvider(_ context.Context, p *database.AIProvider) error {
	p.ID = 1
	p.APIKey = "ENC:" + strings.Repeat("x", 40) // repo 原地加密
	s.saved = p
	return nil
}

func (s *stubProviderSvc) GetAIProviderByID(_ context.Context, _ int64) (*database.AIProvider, error) {
	cp := *s.saved
	return &cp, nil
}

func (s *stubProviderSvc) UpdateAIProvider(_ context.Context, p *database.AIProvider) error {
	p.APIKey = "ENC:" + strings.Repeat("y", 40)
	s.saved = p
	return nil
}

// postJSON 经过与线上相同的路由模式调用（路径参数照常解析）
func postJSON(t *testing.T, h http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	for _, pattern := range []string{"/api/v2/ai/providers", "/api/v2/ai/providers/{id}", "/api/v2/ai/providers/{id}/roles",
		"/api/v2/ai/budgets", "/api/v2/ai/budgets/{role}", "/api/v2/ai/settings"} {
		mux.HandleFunc(pattern, h)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

// 不可新建的厂商（已停用的 Bedrock、Gemini）：新建一律拒绝；已接入的照常能改（厂商不变），把别家换成它同样拒绝
func TestProvider_NotCreatableVendor(t *testing.T) {
	h := NewAIProviderHandler(&stubProviderSvc{})
	rec := postJSON(t, h.ProvidersHandler, http.MethodPost, "/api/v2/ai/providers",
		`{"name":"tokyo","provider":"bedrock","apiKey":"ABSKexamplekey1234","model":"qwen.qwen3-235b-a22b-2507-v1:0"}`)
	assertNotCreatable(t, rec)

	svc := &stubProviderSvc{saved: &database.AIProvider{ID: 1, Provider: "bedrock", APIKey: "ENC:k", Model: "qwen.qwen3-235b-a22b-2507-v1:0"}}
	h = NewAIProviderHandler(svc)
	rec = postJSON(t, h.ProviderHandler, http.MethodPut, "/api/v2/ai/providers/1", `{"name":"tokyo","provider":"bedrock","model":"m2"}`)
	if rec.Code != http.StatusOK || svc.saved.Model != "m2" {
		t.Errorf("已接入的 bedrock 厂商不变时照常能改，得到 %d %s", rec.Code, rec.Body)
	}

	svc = &stubProviderSvc{saved: &database.AIProvider{ID: 1, Provider: "openai", APIKey: "ENC:k", Model: "gpt-4o"}}
	h = NewAIProviderHandler(svc)
	rec = postJSON(t, h.ProviderHandler, http.MethodPut, "/api/v2/ai/providers/1", `{"provider":"gemini"}`)
	assertNotCreatable(t, rec)
	if svc.saved.Provider != "openai" {
		t.Errorf("被拒时不改：%q", svc.saved.Provider)
	}
}

// 响应里的掩码必须基于明文 key，而不是 repo 加密后的密文
func TestCreateAndUpdateProvider_MaskUsesPlaintext(t *testing.T) {
	svc := &stubProviderSvc{}
	h := NewAIProviderHandler(svc)

	rec := postJSON(t, h.ProvidersHandler, http.MethodPost, "/api/v2/ai/providers",
		`{"name":"p","provider":"openai","apiKey":"sk-abcd1234efgh5678","model":"gpt-4o"}`)
	var created ProviderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.APIKeyMasked != "sk-a****5678" {
		t.Errorf("create 掩码 = %q，want sk-a****5678", created.APIKeyMasked)
	}

	rec = postJSON(t, h.ProviderHandler, http.MethodPut, "/api/v2/ai/providers/1",
		`{"apiKey":"sk-zzzz0000yyyy9999"}`)
	var updated ProviderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.APIKeyMasked != "sk-z****9999" {
		t.Errorf("update 掩码 = %q，want sk-z****9999", updated.APIKeyMasked)
	}
}

func TestUpdateProvider_RejectsUnsupportedType(t *testing.T) {
	svc := &stubProviderSvc{saved: &database.AIProvider{ID: 1, Provider: "openai", APIKey: "ENC:k", Model: "gpt-4o"}}
	h := NewAIProviderHandler(svc)
	rec := postJSON(t, h.ProviderHandler, http.MethodPut, "/api/v2/ai/providers/1", `{"provider":"nope"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("不支持的 provider 类型应 400，得到 %d", rec.Code)
	}
}

// 保存前清理粘贴带入的杂质：首尾空白（所有 provider）、bedrock 的 Bearer 前缀；
// bedrock 的 key 含引号直接拒绝（引号可能来自 `terraform output` 未加 -raw，替用户删风险更大）
func TestNormalizeAPIKey(t *testing.T) {
	cases := []struct {
		name, provider, raw, want string
		wantErr                   bool
	}{
		{"首尾空白与换行", "openai", "  sk-abc123\n", "sk-abc123", false},
		{"bedrock 去 Bearer 前缀", "bedrock", "Bearer ABSKexample123", "ABSKexample123", false},
		{"bedrock 去 bearer 前缀（大小写不敏感）+ 空白", "bedrock", " bearer  ABSKexample123 ", "ABSKexample123", false},
		{"bedrock 含引号 → 拒绝", "bedrock", `"ABSKexample123"`, "", true},
		{"非 bedrock 不动 Bearer 字样", "openai", "Bearer-like-key", "Bearer-like-key", false},
		{"空值保持空（由必填校验处理）", "bedrock", "   ", "", false},
		// 终端折行时复制进中间的换行 / 空格（实测第一次保存后仍报 Base64 decoding failed）
		{"bedrock 去掉中间夹带的换行与空格", "bedrock", "ABSKexam\nple 123", "ABSKexample123", false},
		{"bedrock 含非 key 字符 → 拒绝", "bedrock", "ABSK…example", "", true},
		{"bedrock 允许 base64 / base64url / 短期 key 前缀字符", "bedrock", "bedrock-api-key-YWJj+/_=", "bedrock-api-key-YWJj+/_=", false},
		{"非 bedrock 不动中间内容", "openai", "sk a", "sk a", false},
	}
	for _, c := range cases {
		got, err := normalizeAPIKey(c.provider, c.raw)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("%s: got %q err=%v, want %q wantErr=%v", c.name, got, err, c.want, c.wantErr)
		}
	}
}

// 换密钥时同样先清理（已接入的 bedrock）
func TestUpdateProvider_NormalizesKeyBeforeSave(t *testing.T) {
	svc := &stubProviderSvc{saved: &database.AIProvider{ID: 1, Provider: "bedrock", APIKey: "ENC:k", Model: "m"}}
	h := NewAIProviderHandler(svc)
	rec := postJSON(t, h.ProviderHandler, http.MethodPut, "/api/v2/ai/providers/1", `{"apiKey":"  Bearer ABSKexamplekey1234\n"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body.String())
	}
	var resp ProviderResponse
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.APIKeyMasked != "ABSK****1234" {
		t.Errorf("应保存清理后的 key，掩码 = %q", resp.APIKeyMasked)
	}

	rec = postJSON(t, h.ProviderHandler, http.MethodPut, "/api/v2/ai/providers/1", `{"apiKey":"\"ABSKexamplekey1234\""}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "引号") {
		t.Errorf("含引号应 400 并提示，得到 %d %s", rec.Code, rec.Body.String())
	}
}

// BaseURL：传空字符串 = 清空（恢复默认地址）；不传 = 不改；非空须通过与创建相同的格式校验
func TestUpdateProvider_BaseURL(t *testing.T) {
	svc := &stubProviderSvc{saved: &database.AIProvider{ID: 1, Provider: "openai", APIKey: "ENC:k", Model: "gpt-4o", BaseURL: "https://old.example.com/v1"}}
	h := NewAIProviderHandler(svc)

	rec := postJSON(t, h.ProviderHandler, http.MethodPut, "/api/v2/ai/providers/1", `{"model":"gpt-4o-mini"}`)
	if rec.Code != http.StatusOK || svc.saved.BaseURL != "https://old.example.com/v1" {
		t.Errorf("不传 baseUrl 应保持原值，得到 %d %q", rec.Code, svc.saved.BaseURL)
	}

	rec = postJSON(t, h.ProviderHandler, http.MethodPut, "/api/v2/ai/providers/1", `{"baseUrl":"not a url"}`)
	if rec.Code != http.StatusBadRequest || svc.saved.BaseURL != "https://old.example.com/v1" {
		t.Errorf("非法 baseUrl 应 400 且不改，得到 %d %q", rec.Code, svc.saved.BaseURL)
	}

	rec = postJSON(t, h.ProviderHandler, http.MethodPut, "/api/v2/ai/providers/1", `{"baseUrl":""}`)
	if rec.Code != http.StatusOK || svc.saved.BaseURL != "" {
		t.Errorf("空 baseUrl 应清空，得到 %d %q", rec.Code, svc.saved.BaseURL)
	}
}

// anthropic 不填 key = 用 SDK 凭证链（集群里是 WIF 免密钥）；其他需要 key 的提供商仍然必填
func TestCreateProvider_AnthropicKeyOptional(t *testing.T) {
	h := NewAIProviderHandler(&stubProviderSvc{})

	rec := postJSON(t, h.ProvidersHandler, http.MethodPost, "/api/v2/ai/providers",
		`{"name":"claude","provider":"anthropic","model":"claude-haiku-5-5"}`)
	if rec.Code != http.StatusCreated {
		t.Errorf("anthropic 不填 key 应可创建，得到 %d %s", rec.Code, rec.Body.String())
	}

	rec = postJSON(t, h.ProvidersHandler, http.MethodPost, "/api/v2/ai/providers",
		`{"name":"gpt","provider":"openai","model":"gpt-4o"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("openai 缺 key 仍应 400，得到 %d", rec.Code)
	}
}
