package openai_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/openai"
)

// 自己填的地址写到主机为止、写到 /v1 为止，末尾带不带斜杠，发出去的都是同一个地址；前面另有路径的照留
func TestBaseURL_VersionWrittenOrNot(t *testing.T) {
	asked := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RequestURI()
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()
	for written, want := range map[string]string{
		"":                  "/v1/chat/completions",
		"/":                 "/v1/chat/completions",
		"/v1":               "/v1/chat/completions",
		"/v1/":              "/v1/chat/completions",
		"/openai":           "/openai/v1/chat/completions",
		"/openai/v1":        "/openai/v1/chat/completions",
		"/openai?version=2": "/openai/v1/chat/completions?version=2",
	} {
		c, err := openai.NewOpenAIClient("test-key-placeholder", "gpt-test", srv.URL+written)
		if err != nil {
			t.Fatal(err)
		}
		asked = ""
		if _, err := c.ChatStream(t.Context(), &llm.Request{Messages: []llm.Message{{Role: "user", Content: "hi"}}}); err == nil {
			t.Fatal("假的服务端回的是 418，应报错")
		}
		if asked != want {
			t.Errorf("填 …%s 时发到 %s，应为 %s", written, asked, want)
		}
	}
}
