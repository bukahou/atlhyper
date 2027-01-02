package gemini_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	_ "AtlHyper/atlhyper_master/investigate/llm/gemini"
)

// 这个包的测试只许连本机：客户端没用上给的地址时会去连官方地址，让它走一个连不上的代理（本机的地址不走代理）
func TestMain(m *testing.M) {
	for _, name := range []string{"HTTPS_PROXY", "https_proxy"} {
		if err := os.Setenv(name, "http://127.0.0.1:1"); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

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
