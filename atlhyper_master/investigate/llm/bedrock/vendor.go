package bedrock

import "AtlHyper/atlhyper_master/investigate/llm"

func init() {
	llm.Register(llm.Vendor{
		ID:             "bedrock",
		Name:           "AWS Bedrock",
		Order:          5,
		GenAIName:      "aws.bedrock",
		KeyRequirement: llm.KeyRequired,
		Creatable:      true,
		CleanKey:       cleanAPIKey,
		NeedsRegion:    true,
		New:            func(cfg llm.Config) (llm.LLMClient, error) { return NewBedrockClient(cfg) },
	})
}
