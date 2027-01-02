package openaicompat

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// sent 假的服务端收到的一次请求
type sent struct {
	path, auth string
	hasAuth    bool
	body       struct {
		Tools      []llm.FunctionTool `json:"tools"`
		ToolChoice json.RawMessage    `json:"tool_choice"`
	}
}

// ask 按登记的说明建客户端、发一次；服务端回 401，只看发出去的与报错
func ask(t *testing.T, apiKey, path string, req *llm.Request) (sent, error) {
	t.Helper()
	var got sent
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.auth = r.URL.Path, r.Header.Get("Authorization")
		_, got.hasAuth = r.Header["Authorization"]
		if err := json.NewDecoder(r.Body).Decode(&got.body); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c, err := llm.NewLLMClient(llm.Config{Provider: "openai-compatible", APIKey: apiKey, Model: "my-model", BaseURL: srv.URL + path})
	if err != nil {
		t.Fatal(err)
	}
	req.Messages = []llm.Message{{Role: "user", Content: "hi"}}
	_, err = c.ChatStream(t.Context(), req)
	return got, err
}

// 没有密钥就不带 Authorization；有就照带。报错写明是这一家，不说成 OpenAI
func TestKeyOptional(t *testing.T) {
	got, err := ask(t, "", "/v1", &llm.Request{})
	if got.hasAuth || got.path != "/v1/chat/completions" {
		t.Errorf("没有密钥：%+v", got)
	}
	var failed *llm.HTTPError
	if !errors.As(err, &failed) || failed.Provider != "openai-compatible" || failed.StatusCode != http.StatusUnauthorized {
		t.Errorf("报错：%v", err)
	}
	if got, _ := ask(t, "test-key-placeholder", "", &llm.Request{}); got.auth != "Bearer test-key-placeholder" {
		t.Errorf("有密钥：%+v", got)
	}
}

// 地址与型号都没有默认的：缺了就不建，不会发到 OpenAI 那里去
func TestAddressAndModelRequired(t *testing.T) {
	for _, cfg := range []llm.Config{{Model: "m"}, {BaseURL: "http://llm.example.com"}} {
		cfg.Provider = "openai-compatible"
		if c, err := llm.NewLLMClient(cfg); err == nil {
			t.Errorf("%+v 应报错：%v", cfg, c)
		}
	}
}

// 这一轮只能调某一个工具：只带那一个，tool_choice 写成字串；别的时候工具照全部带上
func TestToolChoice(t *testing.T) {
	tools := []llm.ToolDefinition{{Name: "get_pods", Parameters: json.RawMessage(`{"type":"object"}`)}, {Name: "submit", Parameters: json.RawMessage(`{"type":"object"}`)}}
	for _, tt := range []struct {
		choice llm.ToolChoice
		tools  int
		want   string
	}{
		{llm.ToolChoice{}, 2, ""},
		{llm.ToolChoice{Mode: llm.ToolChoiceNone}, 2, `"none"`},
		{llm.RequireTool("submit"), 1, `"required"`},
	} {
		got, _ := ask(t, "", "", &llm.Request{Tools: tools, ToolChoice: tt.choice})
		if len(got.body.Tools) != tt.tools || string(got.body.ToolChoice) != tt.want || got.body.Tools[len(got.body.Tools)-1].Function.Name != "submit" {
			t.Errorf("%+v：工具 %d 个，tool_choice %s", tt.choice, len(got.body.Tools), got.body.ToolChoice)
		}
	}
}
