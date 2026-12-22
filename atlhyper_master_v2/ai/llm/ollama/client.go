// atlhyper_master_v2/ai/llm/ollama/client.go
// Ollama LLM 客户端（原生 /api/chat 端点）
// 使用 Ollama 原生 API 而非 OpenAI 兼容层，避免兼容性问题
package ollama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/common/logger"
	"AtlHyper/common/truncate"
)

var log = logger.Module("Ollama")

func init() {
	llm.Register("ollama", func(cfg llm.Config) (llm.LLMClient, error) {
		if cfg.BaseURL == "" {
			return nil, fmt.Errorf("ollama requires base_url (e.g. http://ollama.atlhyper.svc:11434)")
		}
		if cfg.Model == "" {
			cfg.Model = "qwen2.5:14b"
		}
		return NewClient(cfg.BaseURL, cfg.Model)
	})
}

// Client Ollama 原生客户端
type Client struct {
	baseURL    string
	model      string
	httpClient *http.Client
}

// NewClient 创建 Ollama 客户端
// baseURL 只需要 host:port（如 http://192.168.0.121:11434）
// 会自动清理尾部多余路径（如 /v1）
func NewClient(baseURL, model string) (*Client, error) {
	// 清理尾部路径：用户可能填了 http://host:11434/v1 或 http://host:11434/
	cleaned := strings.TrimRight(baseURL, "/")
	cleaned = strings.TrimSuffix(cleaned, "/v1")
	cleaned = strings.TrimSuffix(cleaned, "/api")
	return &Client{
		baseURL:    cleaned,
		model:      model,
		httpClient: &http.Client{},
	}, nil
}

// ==================== Native API Types ====================

// chatRequest Ollama /api/chat 请求
type chatRequest struct {
	Model    string         `json:"model"`
	Messages []messageParam `json:"messages"`
	Stream   bool           `json:"stream"`
	Tools    []toolParam    `json:"tools,omitempty"`
}

type messageParam struct {
	Role      string     `json:"role"`
	Content   string     `json:"content"`
	ToolCalls []toolCall `json:"tool_calls,omitempty"`
}

type toolCall struct {
	Function toolCallFunction `json:"function"`
}

type toolCallFunction struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type toolParam struct {
	Type     string      `json:"type"`
	Function functionDef `json:"function"`
}

type functionDef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters"`
}

// streamChunk Ollama NDJSON 流式响应
type streamChunk struct {
	Model     string       `json:"model"`
	CreatedAt string       `json:"created_at"`
	Message   chunkMessage `json:"message"`
	Done      bool         `json:"done"`
	// DoneReason 为什么停（done=true 时：stop / length 等）
	DoneReason string `json:"done_reason,omitempty"`
	// 最终 chunk (done=true) 包含统计
	PromptEvalCount int `json:"prompt_eval_count"`
	EvalCount       int `json:"eval_count"`
	// Error 流里报的错（{"error": "..."}）
	Error string `json:"error,omitempty"`
}

type chunkMessage struct {
	Role      string     `json:"role"`
	Content   string     `json:"content"`
	ToolCalls []toolCall `json:"tool_calls,omitempty"`
}

// ==================== LLMClient Implementation ====================

// ChatStream 发送流式对话请求
func (c *Client) ChatStream(ctx context.Context, req *llm.Request) (<-chan *llm.Chunk, error) {
	apiReq := chatRequest{
		Model:  c.model,
		Stream: true,
	}

	// 消息转换
	apiReq.Messages = convertMessages(req.Messages, req.SystemPrompt)

	apiReq.Tools = toolsFor(req)

	body, err := json.Marshal(apiReq)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	endpoint := c.baseURL + "/api/chat"
	httpReq, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		errBody, _ := io.ReadAll(resp.Body)
		return nil, &llm.HTTPError{Provider: "ollama", StatusCode: resp.StatusCode, Err: errors.New(truncate.Runes(string(errBody), 500, "…"))}
	}

	ch := make(chan *llm.Chunk, 32)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		c.readStream(ctx, resp.Body, ch)
	}()

	return ch, nil
}

// readStream 读取 Ollama NDJSON 流式响应
func (c *Client) readStream(ctx context.Context, body io.Reader, ch chan<- *llm.Chunk) {
	scanner := bufio.NewScanner(body)
	// Ollama 响应可能包含较长的 tool call JSON
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)

	var toolCallCounter int
	// 流里出现过解不开的行或错误：读到 done 那一行（拿到用量）再按出错收尾，不以完成收尾
	var malformed error

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Error: ctx.Err()})
			return
		default:
		}

		line := scanner.Text()
		if line == "" {
			continue
		}

		var chunk streamChunk
		if err := json.Unmarshal([]byte(line), &chunk); err != nil {
			log.Error("JSON 解析失败", "err", err)
			if malformed == nil {
				malformed = fmt.Errorf("%w：%v", llm.ErrStreamMalformed, err)
			}
			continue
		}
		if chunk.Error != "" {
			log.Error("Ollama 在流里报错")
			if malformed == nil {
				malformed = fmt.Errorf("%w：Ollama 在流里报错", llm.ErrStreamMalformed)
			}
			continue
		}

		// 文本内容
		if chunk.Message.Content != "" {
			if !llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkText, Content: chunk.Message.Content}) {
				return
			}
		}

		// Tool Calls
		for _, tc := range chunk.Message.ToolCalls {
			toolCallCounter++
			paramsJSON, _ := json.Marshal(tc.Function.Arguments)
			if !llm.SendChunk(ctx, ch, &llm.Chunk{
				Type: llm.ChunkToolCall,
				ToolCall: &llm.ToolCall{
					ID:     fmt.Sprintf("ollama_call_%d", toolCallCounter),
					Name:   tc.Function.Name,
					Params: string(paramsJSON),
				},
			}) {
				return
			}
		}

		// 完成
		if chunk.Done {
			usage := &llm.Usage{InputTokens: chunk.PromptEvalCount, OutputTokens: chunk.EvalCount}
			if malformed != nil {
				llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Usage: usage, Error: malformed})
				return
			}
			llm.SendChunk(ctx, ch, &llm.Chunk{
				Type:         llm.ChunkDone,
				Usage:        usage,
				FinishReason: finishReasonOf(chunk.DoneReason, toolCallCounter > 0),
			})
			return
		}
	}

	if err := scanner.Err(); err != nil {
		log.Error("Scanner 读取错误", "err", err)
		llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Error: err})
		return
	}
	// 响应体结束了却没等到 done=true 的那一行：上游没按约定收尾
	if malformed == nil {
		malformed = llm.ErrStreamIncomplete
	}
	llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Error: malformed})
}

// Close 关闭客户端
func (c *Client) Close() error {
	return nil
}

// ==================== Helpers ====================

// convertMessages 将 llm.Message 转换为 Ollama 格式
func convertMessages(msgs []llm.Message, systemPrompt string) []messageParam {
	var result []messageParam

	if systemPrompt != "" {
		result = append(result, messageParam{Role: "system", Content: systemPrompt})
	}

	for _, msg := range msgs {
		switch msg.Role {
		case "user":
			result = append(result, messageParam{Role: "user", Content: msg.Content})

		case "assistant":
			param := messageParam{Role: "assistant", Content: msg.Content}
			for _, tc := range msg.ToolCalls {
				var args map[string]any
				if err := json.Unmarshal([]byte(tc.Params), &args); err != nil {
					log.Warn("Tool Call 参数解析失败，使用空参数", "tool", tc.Name, "err", err)
					args = map[string]any{}
				}
				param.ToolCalls = append(param.ToolCalls, toolCall{
					Function: toolCallFunction{Name: tc.Name, Arguments: args},
				})
			}
			result = append(result, param)

		case "tool":
			if msg.ToolResult != nil {
				result = append(result, messageParam{
					Role:    "tool",
					Content: msg.ToolResult.Content,
				})
			}
		}
	}

	return result
}

// toolsFor 这一轮发哪些工具。Ollama 的接口没有 tool_choice：只能调某个工具时只发那一个，不许调时不发
func toolsFor(req *llm.Request) []toolParam {
	if len(req.Tools) == 0 {
		return nil
	}
	switch req.ToolChoice.Mode {
	case llm.ToolChoiceNone:
		return nil
	case llm.ToolChoiceRequired:
		for _, t := range req.Tools {
			if t.Name == req.ToolChoice.Name {
				return convertTools([]llm.ToolDefinition{t})
			}
		}
	}
	return convertTools(req.Tools)
}

// convertTools 将 llm.ToolDefinition 转换为 Ollama 格式
func convertTools(tools []llm.ToolDefinition) []toolParam {
	var result []toolParam
	for _, t := range tools {
		var params any
		if err := json.Unmarshal(t.Parameters, &params); err != nil {
			log.Warn("Tool 参数 Schema 解析失败", "tool", t.Name, "err", err)
			params = map[string]any{"type": "object"}
		}
		result = append(result, toolParam{
			Type: "function",
			Function: functionDef{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  params,
			},
		})
	}
	return result
}

// finishReasonOf Ollama 的 done_reason → 通用的停止原因（调了工具时也是 stop，按有没有工具调用分开）
func finishReasonOf(r string, calledTools bool) llm.FinishReason {
	switch r {
	case "stop":
		if calledTools {
			return llm.FinishToolCalls
		}
		return llm.FinishStop
	case "length":
		return llm.FinishLength
	}
	return ""
}
