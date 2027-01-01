package llm

import (
	"encoding/json"

	"AtlHyper/common/logger"
)

// FunctionTool 工具定义的「函数」写法：OpenAI 定的，Ollama 收同一种
type FunctionTool struct {
	Type     string      `json:"type"`
	Function FunctionDef `json:"function"`
}

// FunctionDef 函数的名字、说明与参数（JSON Schema）
type FunctionDef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters"`
}

// FunctionTools 工具定义 → 函数写法。参数的 Schema 解析不了时记一行（log 是哪一家的），按没有参数发
func FunctionTools(log *logger.ModuleLogger, tools []ToolDefinition) []FunctionTool {
	var result []FunctionTool
	for _, t := range tools {
		var params any
		if err := json.Unmarshal(t.Parameters, &params); err != nil {
			log.Warn("Tool 参数 Schema 解析失败", "tool", t.Name, "err", err)
			params = map[string]any{"type": "object"}
		}
		result = append(result, FunctionTool{Type: "function", Function: FunctionDef{Name: t.Name, Description: t.Description, Parameters: params}})
	}
	return result
}

// ToolInput 工具调用参数（JSON 对象）；解析不了时记一行（log 是哪一家的）、用空对象：
// Claude 要求 input 是对象，历史里又可能有别家模型写坏的参数，⛔ 不因此让整段对话再也发不出去
func ToolInput(log *logger.ModuleLogger, call ToolCall) map[string]any {
	var input map[string]any
	if err := json.Unmarshal([]byte(call.Params), &input); err != nil || input == nil {
		if call.Params != "" && call.Params != "{}" {
			log.Warn("工具调用参数解析失败，按空参数发送", "tool", call.Name, "err", err)
		}
		return map[string]any{}
	}
	return input
}
