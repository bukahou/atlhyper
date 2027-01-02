package ollama

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// 接口地址必须填：说明里写明（保存时拦），库里存着没填的，建客户端时说清缺什么
func TestAddressRequired(t *testing.T) {
	if !llm.AddressMissing("ollama", "") || llm.AddressMissing("ollama", "http://ollama.example.com:11434") {
		t.Error("没填地址应算缺，填了不算")
	}
	c, err := llm.NewLLMClient(llm.Config{Provider: "ollama", Model: "m"})
	if err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Errorf("没填地址应报错并写明是哪一项：%v，%v", c, err)
	}
}
