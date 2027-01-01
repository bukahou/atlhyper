package openai

import "AtlHyper/atlhyper_master/investigate/llm"

// defaultModel 没写型号时用的
const defaultModel = "gpt-4o"

func init() {
	llm.Register(llm.Vendor{
		ID:             "openai",
		Name:           "OpenAI",
		Order:          2,
		GenAIName:      "openai",
		KeyRequirement: llm.KeyRequired,
		Creatable:      true,
		DefaultModel:   defaultModel,
		New: func(cfg llm.Config) (llm.LLMClient, error) {
			return NewOpenAIClient(cfg.APIKey, cfg.Model, cfg.BaseURL)
		},
	})
}
