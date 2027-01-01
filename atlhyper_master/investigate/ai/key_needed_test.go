package ai

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// 没有密钥、地址又不是官方的：不建客户端、不发请求，归为配置问题；官方地址、填了密钥、自己部署的照常
func TestCreateClient_NeedsKeyForOwnAddress(t *testing.T) {
	built := 0
	s := &aiServiceImpl{newClient: func(llm.Config) (llm.LLMClient, error) { built++; return &scriptedLLM{}, nil }}
	for name, c := range map[string]struct {
		cfg    llm.Config
		refuse bool
	}{
		"集群身份、官方地址":    {llm.Config{Provider: "anthropic"}, false},
		"集群身份、写明官方地址":  {llm.Config{Provider: "anthropic", BaseURL: "https://api.anthropic.com"}, false},
		"集群身份、自己填的地址":  {llm.Config{Provider: "anthropic", BaseURL: "https://api.example.com"}, true},
		"集群身份、官方地址不加密": {llm.Config{Provider: "anthropic", BaseURL: "http://api.anthropic.com"}, true},
		"填了密钥、自己填的地址":  {llm.Config{Provider: "anthropic", BaseURL: "https://api.example.com", APIKey: "k"}, false},
		"自己部署的":        {llm.Config{Provider: "ollama", BaseURL: "http://ollama.example.com:11434"}, false},
	} {
		before := built
		_, err := s.createClient(c.cfg)
		if refused := errors.Is(err, ErrKeyNeeded); refused != c.refuse || (built == before) != c.refuse {
			t.Errorf("%s：%v，建了 %d 个", name, err, built-before)
		}
	}
	if got := ErrorCode(ErrKeyNeeded); got != CodeConfig {
		t.Errorf("错误码：%s", got)
	}
}

// keylessProviderRepo 唯一的模型没有密钥，地址是自己填的
type keylessProviderRepo struct{ usageProviderRepo }

func (*keylessProviderRepo) List(context.Context) ([]*database.AIProvider, error) {
	return []*database.AIProvider{{ID: 1, Name: "p", Provider: "anthropic", BaseURL: "https://api.example.com", Model: "m", Roles: []string{RoleBackground}}}, nil
}

// 以前存下的这种配置：调用以配置问题失败，一次请求都不发
func TestComplete_StoredKeylessOwnAddressSendsNothing(t *testing.T) {
	built := false
	s := &aiServiceImpl{providerRepo: &keylessProviderRepo{}, newClient: func(llm.Config) (llm.LLMClient, error) { built = true; return &scriptedLLM{}, nil }}
	if _, err := s.Complete(context.Background(), &CompleteRequest{UserPrompt: "证据"}); !errors.Is(err, ErrKeyNeeded) || built {
		t.Errorf("应在发之前停下：%v，建了客户端 %v", err, built)
	}
}
