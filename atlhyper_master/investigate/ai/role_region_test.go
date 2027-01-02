package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/bedrock"
	"AtlHyper/atlhyper_master/investigate/llm/llmtest"
	"AtlHyper/atlhyper_master/store/database"
)

// region 来自 Master 配置（不来自数据库），只透传给要区域的厂商（bedrock）
func TestProviderToRoleConfig_RegionOnlyForBedrock(t *testing.T) {
	s := &aiServiceImpl{region: "ap-northeast-1"}

	got := s.providerToRoleConfig(context.Background(), &database.AIProvider{Provider: "bedrock", APIKey: "k", Model: "m"})
	if got.Config.Region != "ap-northeast-1" {
		t.Errorf("bedrock region = %q", got.Config.Region)
	}
	other := s.providerToRoleConfig(context.Background(), &database.AIProvider{Provider: "openai", APIKey: "k", Model: "m"})
	if other.Config.Region != "" {
		t.Errorf("非 bedrock 不应带 region，得到 %q", other.Config.Region)
	}
}

// 库里存着的一个 Bedrock 模型 → 补上区域 → 造出真的客户端 → 请求发到它的地址、带着它的密钥
func TestStoredBedrock_ReachesItsAddress(t *testing.T) {
	path, auth := "", ""
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer up.Close()
	s := &aiServiceImpl{region: "ap-northeast-1", newClient: func(cfg llm.Config) (llm.LLMClient, error) {
		return bedrock.NewBedrockClient(cfg, func(o *bedrockruntime.Options) { o.HTTPClient, o.RetryMaxAttempts = llmtest.LocalClient(up), 1 })
	}}
	cfg := s.providerToRoleConfig(t.Context(), &database.AIProvider{Provider: "bedrock", APIKey: "ABSKplaceholder0001", Model: "m", BaseURL: up.URL})
	client, err := s.createClient(cfg.Config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ChatStream(t.Context(), &llm.Request{Messages: []llm.Message{{Role: "user", Content: "hi"}}}); err == nil {
		t.Error("假的服务端回的是 403，应报错")
	}
	if path != "/model/m/converse-stream" || auth != "Bearer ABSKplaceholder0001" {
		t.Errorf("发到 %q，带着 %q", path, auth)
	}
}
