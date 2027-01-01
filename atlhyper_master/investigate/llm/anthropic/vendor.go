package anthropic

import "AtlHyper/atlhyper_master/investigate/llm"

func init() {
	llm.Register(llm.Vendor{
		ID:             "anthropic",
		Name:           "Anthropic Claude",
		Order:          3,
		GenAIName:      "anthropic",
		KeyRequirement: llm.KeyClusterIdentity,
		OfficialURL:    "https://api.anthropic.com",
		Creatable:      true,
		Preselected:    true,
		DefaultModel:   defaultModel,
		New:            func(cfg llm.Config) (llm.LLMClient, error) { return NewAnthropicClient(cfg) },
	})
}
