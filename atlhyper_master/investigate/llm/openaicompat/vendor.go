// Package openaicompat 兼容 OpenAI 接口的服务：自己部署的 vLLM、LM Studio，各种网关。适配层与 OpenAI 是同一个
package openaicompat

import (
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/openai"
)

func init() {
	llm.Register(llm.Vendor{
		ID:              "openai-compatible",
		Name:            "OpenAI-compatible",
		Order:           6,
		KeyRequirement:  llm.KeySelfHosted,
		AddressRequired: true,
		ModelsTyped:     true,
		Creatable:       true,
		New:             func(cfg llm.Config) (llm.LLMClient, error) { return openai.NewCompatibleClient(cfg) },
	})
}
