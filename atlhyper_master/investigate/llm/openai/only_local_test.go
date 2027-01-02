package openai_test

import (
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/llmtest"
)

func TestMain(m *testing.M) { llmtest.RunOnlyLocal(m) }

func TestOnlyLocal(t *testing.T) {
	client, err := llm.NewLLMClient(llm.Config{Provider: "openai", APIKey: "test-key-placeholder", Model: "m", BaseURL: llmtest.OutsideAddress})
	if err != nil {
		t.Fatal(err)
	}
	llmtest.CheckOnlyLocal(t, client)
}
