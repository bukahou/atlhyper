package gemini

import "AtlHyper/atlhyper_master/investigate/llm"

func init() {
	llm.Register(llm.Vendor{
		ID:             "gemini",
		Name:           "Google Gemini",
		Order:          1,
		GenAIName:      "gcp.gemini",
		KeyRequirement: llm.KeyRequired,
		Creatable:      true,
		New: func(cfg llm.Config) (llm.LLMClient, error) {
			return NewGeminiClient(cfg.APIKey, cfg.Model, cfg.BaseURL)
		},
	})
}
