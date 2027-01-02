// convert.go 通用的请求 → Gemini 的格式
package gemini

import (
	"encoding/json"

	"google.golang.org/genai"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// contentsFor 历史消息换成 Gemini 的对话内容。一轮 N 个工具调用的结果要放在同一个内容里，所以接连的工具结果并成一个
func contentsFor(msgs []llm.Message) []*genai.Content {
	var contents []*genai.Content
	afterTool := false
	for _, msg := range msgs {
		parts := partsOf(msg)
		if len(parts) == 0 {
			continue
		}
		isTool := msg.Role == "tool"
		if isTool && afterTool {
			last := contents[len(contents)-1]
			last.Parts = append(last.Parts, parts...)
			continue
		}
		role := genai.RoleUser // 工具结果也写 user：接口只认 user 与 model
		if msg.Role == "assistant" {
			role = genai.RoleModel
		}
		contents = append(contents, &genai.Content{Role: role, Parts: parts})
		afterTool = isTool
	}
	return contents
}

// partsOf 一条消息里的各段；没有内容的为空
func partsOf(msg llm.Message) []*genai.Part {
	switch msg.Role {
	case "user":
		return []*genai.Part{{Text: msg.Content}}
	case "assistant":
		var parts []*genai.Part
		if msg.Content != "" {
			parts = append(parts, &genai.Part{Text: msg.Content})
		}
		for _, tc := range msg.ToolCalls {
			var args map[string]any
			if err := json.Unmarshal([]byte(tc.Params), &args); err != nil {
				log.Warn("Tool Call 参数解析失败，使用空参数", "tool", tc.Name, "err", err)
			}
			parts = append(parts, &genai.Part{FunctionCall: &genai.FunctionCall{Name: tc.Name, Args: args}})
		}
		return parts
	case "tool":
		if msg.ToolResult == nil {
			return nil
		}
		var result map[string]any
		if err := json.Unmarshal([]byte(msg.ToolResult.Content), &result); err != nil {
			// 非 JSON 结果包装为 output 字段
			result = map[string]any{"output": msg.ToolResult.Content}
		}
		return []*genai.Part{{FunctionResponse: &genai.FunctionResponse{Name: msg.ToolResult.Name, Response: result}}}
	}
	return nil
}

// toolConfigFor 通用层的工具要求 → Gemini 的函数调用配置（只能调某个 = ANY + 只允许这一个；零值不设）
func toolConfigFor(c llm.ToolChoice) *genai.ToolConfig {
	switch c.Mode {
	case llm.ToolChoiceNone:
		return &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{Mode: genai.FunctionCallingConfigModeNone}}
	case llm.ToolChoiceRequired:
		return &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{Mode: genai.FunctionCallingConfigModeAny, AllowedFunctionNames: []string{c.Name}}}
	}
	return nil
}

// convertTools 将 ToolDefinition 列表转换为 genai.Tool
func convertTools(tools []llm.ToolDefinition) []*genai.Tool {
	var declarations []*genai.FunctionDeclaration
	for _, t := range tools {
		fd := &genai.FunctionDeclaration{
			Name:        t.Name,
			Description: t.Description,
		}
		// 解析 JSON Schema 为 genai.Schema
		if len(t.Parameters) > 0 {
			schema := parseSchema(t.Parameters)
			if schema != nil {
				fd.Parameters = schema
			}
		}
		declarations = append(declarations, fd)
	}
	return []*genai.Tool{
		{FunctionDeclarations: declarations},
	}
}

// parseSchema 将 JSON Schema 转换为 genai.Schema
func parseSchema(raw json.RawMessage) *genai.Schema {
	var schemaMap map[string]any
	if err := json.Unmarshal(raw, &schemaMap); err != nil {
		return nil
	}
	return buildSchema(schemaMap)
}

// buildSchema 递归构建 genai.Schema
func buildSchema(m map[string]any) *genai.Schema {
	schema := &genai.Schema{}

	if t, ok := m["type"].(string); ok {
		switch t {
		case "object":
			schema.Type = genai.TypeObject
		case "string":
			schema.Type = genai.TypeString
		case "number":
			schema.Type = genai.TypeNumber
		case "integer":
			schema.Type = genai.TypeInteger
		case "boolean":
			schema.Type = genai.TypeBoolean
		case "array":
			schema.Type = genai.TypeArray
		}
	}

	if desc, ok := m["description"].(string); ok {
		schema.Description = desc
	}

	// 处理 properties
	if props, ok := m["properties"].(map[string]any); ok {
		schema.Properties = make(map[string]*genai.Schema)
		for key, val := range props {
			if propMap, ok := val.(map[string]any); ok {
				schema.Properties[key] = buildSchema(propMap)
			}
		}
	}

	// 处理 required
	if req, ok := m["required"].([]any); ok {
		for _, r := range req {
			if s, ok := r.(string); ok {
				schema.Required = append(schema.Required, s)
			}
		}
	}

	// 处理 items (array)
	if items, ok := m["items"].(map[string]any); ok {
		schema.Items = buildSchema(items)
	}

	// 处理 enum
	if enum, ok := m["enum"].([]any); ok {
		for _, e := range enum {
			if s, ok := e.(string); ok {
				schema.Enum = append(schema.Enum, s)
			}
		}
	}

	return schema
}
