package ollama

import (
	"fmt"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// defaultModel 没写型号时用的
const defaultModel = "qwen2.5:14b"

func init() {
	llm.Register(llm.Vendor{
		ID:              "ollama",
		Name:            "Ollama",
		Order:           4,
		KeyRequirement:  llm.KeySelfHosted,
		AddressRequired: true,
		Creatable:       true,
		DefaultModel:    defaultModel,
		New: func(cfg llm.Config) (llm.LLMClient, error) {
			if cfg.BaseURL == "" {
				return nil, fmt.Errorf("ollama requires base_url (e.g. http://ollama.atlhyper.svc:11434)")
			}
			if cfg.Model == "" {
				cfg.Model = defaultModel
			}
			return NewClient(cfg.BaseURL, cfg.Model)
		},
	})
}
