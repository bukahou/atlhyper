package gemini_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	_ "AtlHyper/atlhyper_master/investigate/llm/gemini"
)

// 按登记的说明建的客户端发到自己填的地址；写到主机为止、写到 /v1beta 为止都是同一处，前面另有路径的照留
func TestBaseURL_Used(t *testing.T) {
	asked := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	const call = "/v1beta/models/gemini-test:streamGenerateContent"
	for written, want := range map[string]string{"": call, "/": call, "/v1beta": call, "/v1beta/": call, "/gemini/": "/gemini" + call} {
		c, err := llm.NewLLMClient(llm.Config{Provider: "gemini", APIKey: "test-key-placeholder", Model: "gemini-test", BaseURL: srv.URL + written})
		if err != nil {
			t.Fatal(err)
		}
		asked = ""
		if stream, err := c.ChatStream(t.Context(), &llm.Request{Messages: []llm.Message{{Role: "user", Content: "hi"}}}); err == nil {
			for range stream {
			}
		}
		if asked != want {
			t.Errorf("填 …%s 时发到 %q，应为 %s", written, asked, want)
		}
		_ = c.Close()
	}
}
