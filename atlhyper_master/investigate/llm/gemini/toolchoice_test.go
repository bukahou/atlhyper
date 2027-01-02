package gemini

import (
	"testing"

	"google.golang.org/genai"

	"AtlHyper/atlhyper_master/investigate/llm"
)

func TestToolConfigFor(t *testing.T) {
	if c := toolConfigFor(llm.RequireTool("submit_report")); c == nil || c.FunctionCallingConfig.Mode != genai.FunctionCallingConfigModeAny || len(c.FunctionCallingConfig.AllowedFunctionNames) != 1 || c.FunctionCallingConfig.AllowedFunctionNames[0] != "submit_report" {
		t.Errorf("required：%+v", c)
	}
	if c := toolConfigFor(llm.ToolChoice{Mode: llm.ToolChoiceNone}); c == nil || c.FunctionCallingConfig.Mode != genai.FunctionCallingConfigModeNone {
		t.Errorf("none：%+v", c)
	}
	if c := toolConfigFor(llm.ToolChoice{}); c != nil {
		t.Errorf("零值不设：%+v", c)
	}
}
