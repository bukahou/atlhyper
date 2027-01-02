//go:build !liveapi

package report

import (
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	claude "AtlHyper/atlhyper_master/investigate/llm/anthropic"
	"AtlHyper/atlhyper_master/investigate/llm/llmtest"
)

// 真的调模型的那条测试（liveapi）不受这个管，所以这份不编进去
func TestMain(m *testing.M) { llmtest.RunOnlyLocal(m) }

func TestOnlyLocal(t *testing.T) {
	client, err := claude.NewAnthropicClient(llm.Config{APIKey: "test-key-placeholder", Model: "m", BaseURL: llmtest.OutsideAddress})
	if err != nil {
		t.Fatal(err)
	}
	llmtest.CheckOnlyLocal(t, client)
}
