package admin

import (
	"net/http"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

const openAIKey = "sk-placeholder-openai-0001"

// 密钥会发往别处的改动（厂商、接口地址的协议 / 主机 / 端口）要重新填密钥：不填就拒绝、什么都不存；填了就换
func TestAIKey_NewDestinationNeedsKeyAgain(t *testing.T) {
	m := newAIModels(t)
	for change, again := range map[string]bool{
		`"baseUrl":"https://api.example.net/v1"`:      true,
		`"baseUrl":"http://api.example.com/v1"`:       true,
		`"baseUrl":"https://api.example.com:8443/v1"`: true,
		`"baseUrl":""`:                                true, // 换回这家的默认地址
		`"provider":"anthropic"`:                      true,
		`"baseUrl":"https://api.example.com/v2"`:      false, // 只改路径
		`"baseUrl":"https://API.example.com:443/v1/"`: false, // 同一处的别的写法
		`"name":"工作用"`:                                false,
		`"provider":"openai","name":"n"`:              false,
		`"apiKey":"","name":"n"`:                      false,
	} {
		id := m.storedKey("openai", openAIKey, "https://api.example.com/v1")
		path := "/api/v2/ai/keys/" + itoa(id)
		if again {
			m.refused(http.StatusBadRequest, http.MethodPut, path, "{"+change+"}", "apiKey", "secret_again")
			if k := m.stored(id); k.BaseURL != "https://api.example.com/v1" || k.Provider != "openai" || k.APIKey != openAIKey {
				t.Errorf("%s：被拒绝时什么都不该存：%+v", change, k)
			}
			var got AIKeyResponse
			m.must(http.StatusOK, http.MethodPut, path, `{"apiKey":"sk-placeholder-new-0002",`+change+"}", &got)
			if k := m.stored(id); k.APIKey != "sk-placeholder-new-0002" || got.Masked != "sk-p****0002" {
				t.Errorf("%s：重新填了应存下新的：%+v %+v", change, got, k)
			}
			continue
		}
		var got AIKeyResponse
		m.must(http.StatusOK, http.MethodPut, path, "{"+change+"}", &got)
		if k := m.stored(id); k.APIKey != openAIKey || got.State != aiKeySet {
			t.Errorf("%s：不用重新填，密钥不变：%+v", change, got)
		}
	}
}

// 没有密钥的（集群身份、自己部署的服务）换地址不用填；换成必须有密钥的厂商时要填
func TestAIKey_KeylessMovesFreely(t *testing.T) {
	m := newAIModels(t)
	k := m.key(`{"provider":"ollama","baseUrl":"http://ollama.example.com:11434","name":" 机房那台 "}`)
	if k.State != aiKeyNone || k.Masked != "" || k.Name != "机房那台" {
		t.Errorf("没有密钥的：%+v", k)
	}
	path := "/api/v2/ai/keys/" + itoa(k.ID)
	m.must(http.StatusOK, http.MethodPut, path, `{"baseUrl":"http://ollama2.example.com:11434"}`, &k)
	if k.BaseURL != "http://ollama2.example.com:11434" || k.Name != "机房那台" {
		t.Errorf("只改地址：%+v", k)
	}
	m.refused(http.StatusBadRequest, http.MethodPut, path, `{"provider":"openai"}`, "apiKey", "required")
	m.refused(http.StatusBadRequest, http.MethodPost, "/api/v2/ai/keys", `{"provider":"openai"}`, "apiKey", "required")
	if keyless := m.key(`{"provider":"anthropic"}`); keyless.State != aiKeyNone {
		t.Errorf("anthropic 可以不填（集群身份）：%+v", keyless)
	}
}

// 用集群身份的厂商没填密钥时只能用官方地址：自己填了地址的不存；填了密钥就可以。
// 以前存下的列得出来，写明要补密钥；去掉地址或补上密钥就好了
func TestAIKey_ClusterIdentityStaysOfficial(t *testing.T) {
	m := newAIModels(t)
	m.refused(http.StatusBadRequest, http.MethodPost, "/api/v2/ai/keys", `{"provider":"anthropic","baseUrl":"https://api.example.com"}`, "apiKey", "key_for_address")
	official := m.key(`{"provider":"anthropic","baseUrl":"https://api.anthropic.com/"}`)
	if official.State != aiKeyNone {
		t.Errorf("写明官方地址的照存：%+v", official)
	}
	path := "/api/v2/ai/keys/" + itoa(official.ID)
	m.refused(http.StatusBadRequest, http.MethodPut, path, `{"baseUrl":"https://api.example.com"}`, "apiKey", "key_for_address")
	if k := m.stored(official.ID); k.BaseURL != "https://api.anthropic.com/" {
		t.Errorf("被拒绝时什么都不该存：%+v", k)
	}
	var got AIKeyResponse
	m.must(http.StatusOK, http.MethodPut, path, `{"baseUrl":"https://api.example.com","apiKey":"sk-placeholder-0009"}`, &got)
	if got.State != aiKeySet || got.BaseURL != "https://api.example.com" {
		t.Errorf("填了密钥就可以：%+v", got)
	}

	old := m.storedKey("anthropic", "", "https://api.example.com")
	oldModel := m.storedModel("old", old)
	for _, p := range m.list().Providers {
		if p.ID == oldModel && p.KeyState != aiKeyNeeded {
			t.Errorf("以前存下的写明要补密钥：%+v", p)
		}
	}
	m.must(http.StatusOK, http.MethodPut, "/api/v2/ai/keys/"+itoa(old), `{"baseUrl":""}`, &got)
	if got.State != aiKeyNone {
		t.Errorf("去掉地址就好了：%+v", got)
	}
}

// 厂商清单里「可以不填、用集群身份」的，与「没有密钥时只能用官方地址」管的是同几家
func TestVendorCatalog_ClusterIdentityIsLimited(t *testing.T) {
	for _, v := range providerVendors {
		if (v.keyRequirement == keyClusterIdentity) != model.UsesClusterIdentity(v.id) {
			t.Errorf("%s：清单写 %s", v.id, v.keyRequirement)
		}
	}
}

// 换一次密钥，用着它的模型都用新的；还有模型在用时删不掉，写明是哪几个
func TestAIKey_ChangeOnceAndDelete(t *testing.T) {
	m := newAIModels(t)
	id := m.storedKey("openai", openAIKey, "")
	first, second := m.storedModel("first", id), m.storedModel("second", id)
	var got AIKeyResponse
	path := "/api/v2/ai/keys/" + itoa(id)
	m.must(http.StatusOK, http.MethodPut, path, `{"apiKey":" sk-placeholder-rotated-0003\n"}`, &got)
	if len(got.UsedBy) != 2 || got.UsedBy[0].ID != first || got.UsedBy[1].ID != second {
		t.Errorf("改好之后写明谁在用：%+v", got)
	}
	for _, p := range m.list().Providers {
		if p.APIKeyMasked != "sk-p****0003" {
			t.Errorf("%s 应用新的：%s", p.Name, p.APIKeyMasked)
		}
	}
	rec := m.call(http.MethodDelete, path, "")
	if !strings.Contains(rec.Body.String(), `"models":["first","second"]`) {
		t.Errorf("应写明还在用它的模型：%s", rec.Body)
	}
	m.refused(http.StatusConflict, http.MethodDelete, path, "", "id", "key_in_use")
	var done struct{ Status string }
	for _, model := range []int64{first, second} {
		m.must(http.StatusOK, http.MethodDelete, "/api/v2/ai/providers/"+itoa(model), "", &done)
	}
	m.must(http.StatusOK, http.MethodDelete, path, "", &done)
	for _, method := range []string{http.MethodDelete, http.MethodPut} {
		if rec := m.call(method, path, "{}"); rec.Code != http.StatusNotFound {
			t.Errorf("%s 已经删掉的：%d", method, rec.Code)
		}
	}
}

// 写法不对的：标在是哪一项、什么问题；密钥本身不出现在响应里
func TestAIKey_InputProblems(t *testing.T) {
	m := newAIModels(t)
	id := m.storedKey("bedrock", "ABSKexamplekey1234", "")
	m.refused(http.StatusBadRequest, http.MethodPut, "/api/v2/ai/keys/"+itoa(id), `{"apiKey":"\"ABSKquoted1234\""}`, "apiKey", "format")
	var got AIKeyResponse
	m.must(http.StatusOK, http.MethodPut, "/api/v2/ai/keys/"+itoa(id), `{"apiKey":"  Bearer ABSKcleaned5678\n"}`, &got)
	if got.Masked != "ABSK****5678" {
		t.Errorf("保存前清理粘贴带入的杂质：%+v", got)
	}
	for body, want := range map[string][2]string{
		`{"provider":"nope","apiKey":"k"}`:                                                     {"provider", "not_allowed"},
		`{"provider":"openai","apiKey":"k","baseUrl":"not a url"}`:                             {"baseUrl", "format"},
		`{"provider":"openai","apiKey":"k","baseUrl":"ftp://api.example.com"}`:                 {"baseUrl", "format"},
		`{"provider":"openai","apiKey":"k","baseUrl":"https://u:placeholder@api.example.com"}`: {"baseUrl", "has_credentials"},
		`{"provider":"openai","apiKey":"k","name":"` + strings.Repeat("长", 81) + `"}`:          {"name", "too_long"},
	} {
		m.refused(http.StatusBadRequest, http.MethodPost, "/api/v2/ai/keys", body, want[0], want[1])
	}
}
