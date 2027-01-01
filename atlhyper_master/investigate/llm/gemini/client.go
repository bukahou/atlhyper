// atlhyper_master_v2/ai/llm/gemini/client.go
// Gemini LLM 客户端实现
package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/generative-ai-go/genai"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/iterator"
	"google.golang.org/api/option"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/common/logger"
)

var log = logger.Module("Gemini")

func init() {
	llm.Register("gemini", func(cfg llm.Config) (llm.LLMClient, error) {
		return NewGeminiClient(cfg.APIKey, cfg.Model)
	})
}

// Client Gemini 客户端
type Client struct {
	client *genai.Client
	model  string
	apiKey string // 只用于从错误文字里抹掉密钥（见 redactAPIKey）
}

// NewGeminiClient 创建 Gemini 客户端
//
// extra 供测试替换端点（option.WithEndpoint 指向假上游）；生产注册的工厂不传。
func NewGeminiClient(apiKey, model string, extra ...option.ClientOption) (*Client, error) {
	ctx := context.Background()
	client, err := genai.NewClient(ctx, append([]option.ClientOption{option.WithAPIKey(apiKey)}, extra...)...)
	if err != nil {
		return nil, fmt.Errorf("failed to create gemini client: %w", redactAPIKey(err, apiKey))
	}
	return &Client{client: client, model: model, apiKey: apiKey}, nil
}

// ChatStream 发送流式对话请求
func (c *Client) ChatStream(ctx context.Context, req *llm.Request) (<-chan *llm.Chunk, error) {
	model := c.client.GenerativeModel(c.model)

	// 设置系统提示词
	if req.SystemPrompt != "" {
		model.SystemInstruction = genai.NewUserContent(genai.Text(req.SystemPrompt))
	}

	// 设置 Tools 与这一轮的工具要求
	if len(req.Tools) > 0 {
		model.Tools = convertTools(req.Tools)
		model.ToolConfig = toolConfigFor(req.ToolChoice)
	}

	// 构建 Chat Session
	cs := model.StartChat()

	// 设置历史消息（除最后一条外）
	history, lastParts := splitMessages(req.Messages)
	cs.History = history

	// 发送最后一条消息
	iter := cs.SendMessageStream(ctx, lastParts...)

	// 启动流式读取
	ch := make(chan *llm.Chunk, 32)
	go func() {
		defer close(ch)
		c.readStream(ctx, iter, ch)
	}()

	return ch, nil
}

// readStream 读取流式响应并转换为 Chunk
//
// 有候选给出停止原因（finishReason）才算说完：没说完时这个字段为空，
// 而 SDK 读 JSON 数组流时，响应体在 ']' 之前结束也可能当作读完（返回 iterator.Done）。
func (c *Client) readStream(ctx context.Context, iter *genai.GenerateContentResponseIterator, ch chan<- *llm.Chunk) {
	var lastUsage *llm.Usage
	finished := false
	var finish genai.FinishReason
	calledTools := false
	for {
		resp, err := iter.Next()
		if err == iterator.Done {
			if !finished {
				llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Usage: lastUsage, Error: llm.ErrStreamIncomplete})
				return
			}
			llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkDone, Usage: lastUsage, FinishReason: finishReasonOf(finish, calledTools)})
			return
		}
		if err != nil {
			err = redactAPIKey(err, c.apiKey) // 写日志、往上交之前先抹掉网址里的密钥
			log.Error("流式读取错误", "err", err)
			llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Usage: lastUsage, Error: apiError(err)})
			return
		}

		// 既没有候选、也没有用量与提示反馈的一个元素不是回答分段：流里的错误对象（{"error": …}）被 SDK 按未知字段丢掉后就是这样
		if len(resp.Candidates) == 0 && resp.UsageMetadata == nil && resp.PromptFeedback == nil {
			log.Error("流里有一个不是回答分段的元素")
			llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Usage: lastUsage, Error: fmt.Errorf("%w：流里有一个不是回答分段的元素", llm.ErrStreamMalformed)})
			return
		}

		// 记录 usage（每次响应可能包含 usage，取最后一个）。提示数已含缓存的部分；这个 SDK 不单列思考
		if resp.UsageMetadata != nil {
			lastUsage = &llm.Usage{
				InputTokens:          int(resp.UsageMetadata.PromptTokenCount),
				OutputTokens:         int(resp.UsageMetadata.CandidatesTokenCount),
				CacheReadInputTokens: int(resp.UsageMetadata.CachedContentTokenCount),
			}
		}

		// 解析候选响应
		for _, cand := range resp.Candidates {
			if cand.FinishReason != genai.FinishReasonUnspecified {
				finished = true
				finish = cand.FinishReason
			}
			if cand.Content == nil {
				continue
			}
			for _, part := range cand.Content.Parts {
				chunk := convertPart(part)
				if chunk != nil && chunk.Type == llm.ChunkToolCall {
					calledTools = true
				}
				if chunk != nil && !llm.SendChunkKnowing(ctx, ch, chunk, lastUsage) {
					return
				}
			}
		}
	}
}

// finishReasonOf Gemini 的停止原因 → 通用的停止原因。调了工具时也是 STOP，按有没有工具调用分开
func finishReasonOf(r genai.FinishReason, calledTools bool) llm.FinishReason {
	switch r {
	case genai.FinishReasonStop:
		if calledTools {
			return llm.FinishToolCalls
		}
		return llm.FinishStop
	case genai.FinishReasonMaxTokens:
		return llm.FinishLength
	case genai.FinishReasonSafety, genai.FinishReasonRecitation:
		return llm.FinishContentFilter
	}
	return ""
}

// convertPart 将 genai.Part 转换为 Chunk
func convertPart(part genai.Part) *llm.Chunk {
	switch p := part.(type) {
	case genai.Text:
		if string(p) == "" {
			return nil
		}
		return &llm.Chunk{
			Type:    llm.ChunkText,
			Content: string(p),
		}
	case genai.FunctionCall:
		paramsJSON, _ := json.Marshal(p.Args)
		return &llm.Chunk{
			Type: llm.ChunkToolCall,
			ToolCall: &llm.ToolCall{
				ID:     llm.NewToolCallID(), // 这个 SDK 的调用不带 ID
				Name:   p.Name,
				Params: string(paramsJSON),
			},
		}
	default:
		return nil
	}
}

// splitMessages 分割消息为历史和最后一条
// 返回: (历史 Content 列表, 最后一条消息的 Parts)
//
// 关键处理: 合并连续的 function role Content。
// Gemini 要求一轮 N 个 FunctionCall 对应的 FunctionResponse 必须在同一个 Content 中。
func splitMessages(msgs []llm.Message) ([]*genai.Content, []genai.Part) {
	if len(msgs) == 0 {
		return nil, []genai.Part{genai.Text("")}
	}

	// 将所有消息转为 Content
	var rawContents []*genai.Content
	for _, msg := range msgs {
		content := convertMessage(msg)
		if content != nil {
			rawContents = append(rawContents, content)
		}
	}

	if len(rawContents) == 0 {
		return nil, []genai.Part{genai.Text("")}
	}

	// 合并连续的 function role Content
	contents := mergeFunctionContents(rawContents)

	// 分割: 历史 + 最后一条的 Parts
	history := contents[:len(contents)-1]
	lastParts := contents[len(contents)-1].Parts

	return history, lastParts
}

// mergeFunctionContents 合并连续的 role=function Content
// 例: [model, function, function] → [model, function(合并)]
func mergeFunctionContents(contents []*genai.Content) []*genai.Content {
	var merged []*genai.Content
	for _, c := range contents {
		if c.Role == "function" && len(merged) > 0 && merged[len(merged)-1].Role == "function" {
			// 追加 Parts 到前一个 function Content
			merged[len(merged)-1].Parts = append(merged[len(merged)-1].Parts, c.Parts...)
		} else {
			merged = append(merged, c)
		}
	}
	return merged
}

// convertMessage 将 llm.Message 转换为 genai.Content
func convertMessage(msg llm.Message) *genai.Content {
	switch msg.Role {
	case "user":
		return genai.NewUserContent(genai.Text(msg.Content))
	case "assistant":
		parts := []genai.Part{}
		if msg.Content != "" {
			parts = append(parts, genai.Text(msg.Content))
		}
		for _, tc := range msg.ToolCalls {
			var args map[string]any
			if err := json.Unmarshal([]byte(tc.Params), &args); err != nil {
				log.Warn("Tool Call 参数解析失败，使用空参数", "tool", tc.Name, "err", err)
				args = map[string]any{}
			}
			parts = append(parts, genai.FunctionCall{
				Name: tc.Name,
				Args: args,
			})
		}
		if len(parts) == 0 {
			return nil
		}
		return &genai.Content{
			Role:  "model",
			Parts: parts,
		}
	case "tool":
		if msg.ToolResult == nil {
			return nil
		}
		var result map[string]any
		if err := json.Unmarshal([]byte(msg.ToolResult.Content), &result); err != nil {
			// 非 JSON 结果包装为 output 字段
			result = map[string]any{"output": msg.ToolResult.Content}
		}
		return &genai.Content{
			Role: "function",
			Parts: []genai.Part{
				genai.FunctionResponse{
					Name:     msg.ToolResult.Name,
					Response: result,
				},
			},
		}
	default:
		return nil
	}
}

// toolConfigFor 通用层的工具要求 → Gemini 的函数调用配置（只能调某个 = ANY + 只允许这一个；零值不设）
func toolConfigFor(c llm.ToolChoice) *genai.ToolConfig {
	switch c.Mode {
	case llm.ToolChoiceNone:
		return &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{Mode: genai.FunctionCallingNone}}
	case llm.ToolChoiceRequired:
		return &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{Mode: genai.FunctionCallingAny, AllowedFunctionNames: []string{c.Name}}}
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

// Close 关闭客户端
func (c *Client) Close() error {
	if c.client != nil {
		return c.client.Close()
	}
	return nil
}

// apiError 把 SDK 的错误换成可分类的错误：REST 错误带 HTTP 状态码，gRPC 错误带状态码
func apiError(err error) error {
	var restErr *googleapi.Error
	if errors.As(err, &restErr) {
		return &llm.HTTPError{Provider: "gemini", StatusCode: restErr.Code, Err: err}
	}
	if st, ok := status.FromError(err); ok {
		if kind := kindOfGRPCCode(st.Code()); kind != "" {
			return &llm.KindError{Kind: kind, Err: err}
		}
	}
	return err
}

func kindOfGRPCCode(c codes.Code) llm.ErrorKind {
	switch c {
	case codes.Unauthenticated:
		return llm.ErrKindAuth
	case codes.PermissionDenied:
		return llm.ErrKindForbidden
	case codes.ResourceExhausted:
		return llm.ErrKindRateLimited
	case codes.InvalidArgument, codes.NotFound, codes.FailedPrecondition, codes.OutOfRange:
		return llm.ErrKindBadRequest
	case codes.DeadlineExceeded:
		return llm.ErrKindTimeout
	case codes.Unavailable, codes.Internal:
		return llm.ErrKindProviderError
	case codes.Canceled:
		return llm.ErrKindCanceled
	}
	return ""
}
