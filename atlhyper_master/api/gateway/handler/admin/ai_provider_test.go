package admin

import (
	"encoding/json"
	"net/http"
	"testing"

	"AtlHyper/api/contract"
)

// 接入模型：选一把密钥就行，几个模型用同一把；换用另一把时厂商、地址跟着那一把
func TestProvider_UsesKey(t *testing.T) {
	m := newAIModels(t)
	first := m.key(`{"provider":"anthropic","apiKey":"sk-abcd1234efgh5678"}`)
	other := m.key(`{"provider":"openai","apiKey":"sk-zzzz0000yyyy9999","baseUrl":"https://api.example.com/v1"}`)

	var a, b ProviderResponse
	m.must(http.StatusCreated, http.MethodPost, "/api/v2/ai/providers", `{"name":"a","keyId":`+itoa(first.ID)+`,"model":"claude-haiku-5-5"}`, &a)
	m.must(http.StatusCreated, http.MethodPost, "/api/v2/ai/providers", `{"name":"b","keyId":`+itoa(first.ID)+`,"model":"claude-opus-5-5"}`, &b)
	if a.KeyID != first.ID || b.KeyID != first.ID || a.Provider != "anthropic" || a.APIKeyMasked != "sk-a****5678" || a.KeyState != aiKeySet {
		t.Errorf("两个模型用同一把：%+v %+v", a, b)
	}
	if list := m.list(); len(list.Keys) != 2 || len(list.Keys[0].UsedBy) != 2 || list.Keys[0].UsedBy[1].Name != "b" || len(list.Keys[1].UsedBy) != 0 {
		t.Errorf("列表写明谁在用：%+v", list.Keys)
	}

	m.must(http.StatusOK, http.MethodPut, "/api/v2/ai/providers/"+itoa(b.ID), `{"keyId":`+itoa(other.ID)+`,"model":"gpt-4o"}`, &b)
	if b.KeyID != other.ID || b.Provider != "openai" || b.BaseURL != "https://api.example.com/v1" || b.APIKeyMasked != "sk-z****9999" || b.Model != "gpt-4o" {
		t.Errorf("换用另一把：%+v", b)
	}
	m.must(http.StatusOK, http.MethodPut, "/api/v2/ai/providers/"+itoa(b.ID), `{"name":"renamed","description":"d"}`, &b)
	if b.Name != "renamed" || b.KeyID != other.ID || b.Model != "gpt-4o" {
		t.Errorf("只改名字，别的不变：%+v", b)
	}
	m.refused(http.StatusBadRequest, http.MethodPost, "/api/v2/ai/providers", `{"name":"c","keyId":999,"model":"x"}`, "keyId", "not_allowed")
	m.refused(http.StatusBadRequest, http.MethodPut, "/api/v2/ai/providers/"+itoa(a.ID), `{"keyId":999}`, "keyId", "not_allowed")
	for _, body := range []string{`{"keyId":1,"model":"x"}`, `{"name":"c","keyId":1}`, `not json`} {
		if rec := m.call(http.MethodPost, "/api/v2/ai/providers", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s：%d", body, rec.Code)
		} else {
			contract.AssertValid(t, http.MethodPost, "/api/v2/ai/providers", rec.Code, rec.Body.Bytes())
		}
	}
}

// Gemini、Bedrock 选得到、建得出：从表单到库里存的那一份，粘贴带进来的前缀与换行已经去掉，地址照填的留着
func TestProvider_GeminiAndBedrock(t *testing.T) {
	m := newAIModels(t)
	for vendor, want := range map[string]struct{ typed, stored, baseURL string }{
		"gemini":  {` placeholder-gemini-0001\n`, "placeholder-gemini-0001", "https://gemini.example.com"},
		"bedrock": {`Bearer ABSKplaceholder\n0001`, "ABSKplaceholder0001", "https://bedrock.example.com"},
	} {
		key := m.key(`{"provider":"` + vendor + `","apiKey":"` + want.typed + `","baseUrl":"` + want.baseURL + `"}`)
		if k := m.stored(key.ID); k.APIKey != want.stored || k.BaseURL != want.baseURL || k.Provider != vendor {
			t.Errorf("%s 存下的：%+v", vendor, k)
		}
		var model ProviderResponse
		m.must(http.StatusCreated, http.MethodPost, "/api/v2/ai/providers", `{"name":"`+vendor+`","keyId":`+itoa(key.ID)+`,"model":"m"}`, &model)
		if model.Provider != vendor || model.BaseURL != want.baseURL || model.KeyState != aiKeySet {
			t.Errorf("%s 接入的模型：%+v", vendor, model)
		}
	}
}

// 兼容 OpenAI 的服务：没有预设型号、型号自己填；密钥可以不填，接口地址必须填，改的时候也不能去掉
func TestProvider_OpenAICompatible(t *testing.T) {
	m := newAIModels(t)
	const keys = "/api/v2/ai/keys"
	listed := ProviderModelInfo{}
	for _, v := range m.list().Models {
		if v.Provider == "openai-compatible" {
			listed = v
		}
	}
	if !listed.Creatable || !listed.BaseURLRequired || listed.Models == nil || len(listed.Models) != 0 {
		t.Errorf("清单里的这一家：%+v", listed)
	}
	for _, body := range []string{`{"provider":"openai-compatible"}`, `{"provider":"openai-compatible","apiKey":"placeholder-0001","baseUrl":"  "}`} {
		m.refused(http.StatusBadRequest, http.MethodPost, keys, body, "baseUrl", "address_required")
	}
	key := m.key(`{"provider":"openai-compatible","baseUrl":"http://vllm.example.com:8000/v1"}`)
	var got ProviderResponse
	m.must(http.StatusCreated, http.MethodPost, "/api/v2/ai/providers", `{"name":"vllm","keyId":`+itoa(key.ID)+`,"model":"my-model"}`, &got)
	if got.KeyState != aiKeyNone || got.Model != "my-model" || got.BaseURL != "http://vllm.example.com:8000/v1" {
		t.Errorf("接入的模型：%+v", got)
	}
	path := keys + "/" + itoa(key.ID)
	m.refused(http.StatusBadRequest, http.MethodPut, path, `{"baseUrl":""}`, "baseUrl", "address_required")
	m.refused(http.StatusBadRequest, http.MethodPut, path, `{"baseUrl":"","apiKey":"placeholder-0002"}`, "baseUrl", "address_required")
	openAI := m.storedKey("openai", "", "")
	m.refused(http.StatusBadRequest, http.MethodPut, keys+"/"+itoa(openAI), `{"provider":"openai-compatible"}`, "baseUrl", "address_required")
}

// Ollama 没有默认的地址：新建、修改时接口地址必须填。以前存下的没填的照常列出来，下次改的时候补上
func TestProvider_OllamaNeedsAddress(t *testing.T) {
	m := newAIModels(t)
	const keys = "/api/v2/ai/keys"
	m.refused(http.StatusBadRequest, http.MethodPost, keys, `{"provider":"ollama"}`, "baseUrl", "address_required")
	old := m.storedKey("ollama", "", "")
	m.storedModel("机房那台", old)
	if listed := m.list().Providers; len(listed) != 1 || listed[0].Name != "机房那台" || listed[0].Provider != "ollama" || listed[0].BaseURL != "" {
		t.Errorf("以前存下的应照常列出来：%+v", listed)
	}
	path := keys + "/" + itoa(old)
	m.refused(http.StatusBadRequest, http.MethodPut, path, `{"name":"换个名字"}`, "baseUrl", "address_required")
	m.must(http.StatusOK, http.MethodPut, path, `{"name":"换个名字","baseUrl":"http://ollama.example.com:11434"}`, &AIKeyResponse{})
}

// 不可新建的厂商：不能加密钥、不能在它们的密钥下再加模型，也不能把别家的模型换过去；已接入的照常能改
func TestProvider_NotCreatableVendor(t *testing.T) {
	m := newAIModels(t)
	stopped := m.storedKey(stoppedVendor, "placeholder-key-1234", "")
	existing := m.storedModel("tokyo", stopped)
	claude := m.storedModel("claude", m.storedKey("anthropic", "sk-abcd1234efgh5678", ""))

	assertNotCreatable(t, m.call(http.MethodPost, "/api/v2/ai/keys", `{"provider":"`+stoppedVendor+`","apiKey":"placeholder-key-1234"}`))
	assertNotCreatable(t, m.call(http.MethodPost, "/api/v2/ai/providers", `{"name":"more","keyId":`+itoa(stopped)+`,"model":"m2"}`))
	assertNotCreatable(t, m.call(http.MethodPut, "/api/v2/ai/providers/"+itoa(claude), `{"keyId":`+itoa(stopped)+`}`))
	// 规格的枚举里没有这一家，所以不经 must
	rec := m.call(http.MethodPut, "/api/v2/ai/providers/"+itoa(existing), `{"keyId":`+itoa(stopped)+`,"model":"m2"}`)
	var got ProviderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || got.Model != "m2" || got.Provider != stoppedVendor {
		t.Errorf("已接入的照常能改：%d %s", rec.Code, rec.Body)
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
