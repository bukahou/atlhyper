package ai

import (
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/llmtest"
)

func TestMain(m *testing.M) { llmtest.RunOnlyLocal(m) }

func TestOnlyLocal(t *testing.T) {
	for _, vendor := range []string{"anthropic", "openai", "gemini", "ollama", "bedrock", "openai-compatible"} {
		client, err := llm.NewLLMClient(llm.Config{Provider: vendor, APIKey: "test-key-placeholder", Model: "m", Region: "us-east-1", BaseURL: llmtest.OutsideAddress})
		if err != nil {
			t.Fatal(err)
		}
		t.Run(vendor, func(t *testing.T) { llmtest.CheckOnlyLocal(t, client) })
	}
}
