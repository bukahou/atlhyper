package anthropic

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// 自己填的地址写到主机为止、写到 /v1 为止都是同一处，前面另有路径的照留
func TestBaseURL_VersionWrittenOrNot(t *testing.T) {
	asked := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RequestURI()
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()
	for written, want := range map[string]string{
		"": "/v1/messages", "/": "/v1/messages", "/v1": "/v1/messages", "/v1/": "/v1/messages",
		"/claude": "/claude/v1/messages", "/claude/v1": "/claude/v1/messages",
	} {
		c, err := NewAnthropicClient(llm.Config{APIKey: "test-key-placeholder", Model: "m", BaseURL: srv.URL + written})
		if err != nil {
			t.Fatal(err)
		}
		asked = ""
		stream, err := c.ChatStream(t.Context(), &llm.Request{Messages: []llm.Message{{Role: "user", Content: "hi"}}})
		if err != nil {
			t.Fatal(err)
		}
		for range stream {
		}
		if asked != want {
			t.Errorf("填 …%s 时发到 %s，应为 %s", written, asked, want)
		}
	}
	// 没有密钥的按地址共用一个客户端，两种写法是同一个
	host, _ := NewAnthropicClient(llm.Config{BaseURL: "https://keyless-c.invalid"})
	version, _ := NewAnthropicClient(llm.Config{BaseURL: "https://keyless-c.invalid/v1"})
	if host.api != version.api {
		t.Error("写不写 /v1 应共用同一个客户端")
	}
}
