// OpenAI LLM 客户端实现
package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/common/logger"
	"AtlHyper/common/truncate"
)

var log = logger.Module("OpenAI")

const (
	defaultEndpoint = "https://api.openai.com/v1/chat/completions"
)

// Client OpenAI 客户端
type Client struct {
	vendor     string // 报错里写的是哪一家（llm.Vendor.ID）
	compatible bool   // 连的是兼容的服务，不是 OpenAI（见 NewCompatibleClient）
	apiKey     string // 兼容的服务可以没有：空的不带 Authorization
	model      string
	endpoint   string
	httpClient *http.Client
}

// NewOpenAIClient 创建 OpenAI 客户端
// baseURL 可选，为空时使用 OpenAI 官方地址；末尾写不写 /v1 都行
func NewOpenAIClient(apiKey, model, baseURL string) (*Client, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("openai api key is required")
	}
	if model == "" {
		model = defaultModel
	}
	c := &Client{vendor: "openai", apiKey: apiKey, model: model, endpoint: defaultEndpoint, httpClient: &http.Client{}}
	if baseURL == "" {
		return c, nil
	}
	endpoint, err := endpointAt(baseURL)
	if err != nil {
		return nil, err
	}
	c.endpoint = endpoint
	return c, nil
}

// NewCompatibleClient 连兼容 OpenAI 接口的服务（自己部署的 vLLM、LM Studio，各种网关）：
// 地址与型号必填，没有默认的；密钥可以没有
func NewCompatibleClient(cfg llm.Config) (*Client, error) {
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("%s requires base_url (e.g. http://vllm.example.com:8000)", cfg.Provider)
	}
	if cfg.Model == "" {
		return nil, fmt.Errorf("%s model is required", cfg.Provider)
	}
	endpoint, err := endpointAt(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	return &Client{vendor: cfg.Provider, compatible: true, apiKey: cfg.APIKey, model: cfg.Model, endpoint: endpoint, httpClient: &http.Client{}}, nil
}

// endpointAt 自己填的地址上，对话接口在哪里
func endpointAt(baseURL string) (string, error) {
	base, err := llm.APIBase(baseURL, "v1")
	if err != nil {
		return "", err
	}
	return base.JoinPath("v1", "chat", "completions").String(), nil
}

// ==================== API Request/Response Types ====================

// chatRequest OpenAI Chat Completions API リクエスト
type chatRequest struct {
	Model         string             `json:"model"`
	Messages      []messageParam     `json:"messages"`
	Tools         []llm.FunctionTool `json:"tools,omitempty"`
	ToolChoice    any                `json:"tool_choice,omitempty"` // "none" / 按名字指定函数；零值不带（模型自己决定）
	Stream        bool               `json:"stream"`
	StreamOptions *streamOptions     `json:"stream_options,omitempty"`
}

// streamOptions ストリームオプション
type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// messageParam メッセージパラメータ
type messageParam struct {
	Role       string          `json:"role"`
	Content    any             `json:"content,omitempty"`
	ToolCalls  []toolCallParam `json:"tool_calls,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
}

// toolCallParam ツール呼び出しパラメータ
type toolCallParam struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function functionCall `json:"function"`
}

// functionCall 関数呼び出し
type functionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// streamChunk SSE チャンク
type streamChunk struct {
	ID      string         `json:"id"`
	Object  string         `json:"object"`
	Choices []streamChoice `json:"choices"`
	Usage   *usageInfo     `json:"usage,omitempty"`
	// Error 提供商在流里报的错（OpenAI 是对象，有的兼容端点是字符串；只看有没有）
	Error json.RawMessage `json:"error,omitempty"`
}

// usageInfo Token 使用量（prompt_tokens 已含缓存命中的部分；completion_tokens 已含推理）
type usageInfo struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	PromptTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details,omitempty"`
	CompletionTokensDetails *struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details,omitempty"`
}

// toUsage 换成通用口径
func (u *usageInfo) toUsage() *llm.Usage {
	out := &llm.Usage{InputTokens: u.PromptTokens, OutputTokens: u.CompletionTokens}
	if u.PromptTokensDetails != nil {
		out.CacheReadInputTokens = u.PromptTokensDetails.CachedTokens
	}
	if u.CompletionTokensDetails != nil {
		out.ReasoningOutputTokens = u.CompletionTokensDetails.ReasoningTokens
	}
	return out
}

// finishReasonOf OpenAI 的 finish_reason 本来就是通用口径的那组值；没见过的为空
func finishReasonOf(r string) llm.FinishReason {
	switch r {
	case "stop":
		return llm.FinishStop
	case "tool_calls", "function_call":
		return llm.FinishToolCalls
	case "length":
		return llm.FinishLength
	case "content_filter":
		return llm.FinishContentFilter
	}
	return ""
}

// streamChoice ストリームチョイス
type streamChoice struct {
	Index        int          `json:"index"`
	Delta        deltaContent `json:"delta"`
	FinishReason string       `json:"finish_reason,omitempty"`
}

// deltaContent デルタコンテンツ
type deltaContent struct {
	Role      string          `json:"role,omitempty"`
	Content   string          `json:"content,omitempty"`
	ToolCalls []toolCallDelta `json:"tool_calls,omitempty"`
}

// toolCallDelta ツール呼び出しデルタ
type toolCallDelta struct {
	Index    int           `json:"index"`
	ID       string        `json:"id,omitempty"`
	Type     string        `json:"type,omitempty"`
	Function functionDelta `json:"function,omitempty"`
}

// functionDelta 関数デルタ
type functionDelta struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

// ==================== LLMClient Implementation ====================

// ChatStream 发送流式对话请求
func (c *Client) ChatStream(ctx context.Context, req *llm.Request) (<-chan *llm.Chunk, error) {
	apiReq := buildChatRequest(c.model, req)
	if c.compatible && req.ToolChoice.Mode == llm.ToolChoiceRequired {
		onlyTool(&apiReq, req.ToolChoice.Name)
	}

	// JSON エンコード
	body, err := json.Marshal(apiReq)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// HTTP リクエスト作成
	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	// リクエスト送信
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return nil, &llm.HTTPError{Provider: c.vendor, StatusCode: resp.StatusCode, Err: errors.New(truncate.Runes(string(body), 500, "…"))}
	}

	// ストリーム読み取り開始
	ch := make(chan *llm.Chunk, 32)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		c.readStream(ctx, resp.Body, ch)
	}()

	return ch, nil
}

// readStream 读 SSE 流。工具调用攒到结束标记 [DONE] 才按模型给的 index 先后交出；流里出现过解不开的分段或错误对象时，
// 照样读到结束标记（拿到用量）再按出错收尾，这一轮的工具调用一个都不交出。停止原因认不出时为空（带工具调用时读流按中断算）
func (c *Client) readStream(ctx context.Context, body io.Reader, ch chan<- *llm.Chunk) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024) // 自己部署的兼容服务可能把整份工具参数放在一行，缺省上限 64 KB 装不下
	toolCalls := make(map[int]*llm.ToolCall)
	var lastUsage *llm.Usage
	var finish llm.FinishReason
	var malformed error

	for scanner.Scan() {
		data, ok := sseData(scanner.Text())
		if !ok {
			continue
		}
		if data == "[DONE]" {
			if malformed != nil {
				llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Usage: lastUsage, Error: malformed})
				return
			}
			for _, i := range slices.Sorted(maps.Keys(toolCalls)) {
				if !llm.SendChunkKnowing(ctx, ch, &llm.Chunk{Type: llm.ChunkToolCall, ToolCall: toolCalls[i]}, lastUsage) {
					return
				}
			}
			llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkDone, Usage: lastUsage, FinishReason: finish})
			return
		}

		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			log.Error("流里有解不开的分段", "err", err)
			if malformed == nil {
				malformed = fmt.Errorf("%w：%v", llm.ErrStreamMalformed, err)
			}
			continue
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			log.Error("提供商在流里报错")
			if malformed == nil {
				malformed = fmt.Errorf("%w：提供商在流里报错", llm.ErrStreamMalformed)
			}
			continue
		}

		// 记录 usage（stream_options.include_usage=true 时最后一个 chunk 会包含）
		if chunk.Usage != nil {
			lastUsage = chunk.Usage.toUsage()
		}

		for _, choice := range chunk.Choices {
			if choice.Delta.Content != "" {
				if !llm.SendChunkKnowing(ctx, ch, &llm.Chunk{Type: llm.ChunkText, Content: choice.Delta.Content}, lastUsage) {
					return
				}
			}

			for _, tcDelta := range choice.Delta.ToolCalls {
				tc, ok := toolCalls[tcDelta.Index]
				if !ok {
					tc = &llm.ToolCall{}
					toolCalls[tcDelta.Index] = tc
				}
				if tcDelta.ID != "" {
					tc.ID = tcDelta.ID
				}
				if tcDelta.Function.Name != "" {
					tc.Name = tcDelta.Function.Name
				}
				if tcDelta.Function.Arguments != "" {
					tc.Params += tcDelta.Function.Arguments
				}
			}

			if choice.FinishReason != "" {
				finish = finishReasonOf(choice.FinishReason)
			}
		}
	}

	if err := scanner.Err(); err != nil {
		log.Error("Scanner error", "err", err)
		llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Usage: lastUsage, Error: err})
		return
	}
	// 响应体结束了却没等到 [DONE]：上游没按约定收尾
	if malformed == nil {
		malformed = llm.ErrStreamIncomplete
	}
	llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Usage: lastUsage, Error: malformed})
}

// sseData SSE 的 data 行去掉字段名后的值（冒号后的一个空格可有可无）；不是 data 行时 ok 为 false
func sseData(line string) (string, bool) {
	value, ok := strings.CutPrefix(line, "data:")
	if !ok {
		return "", false
	}
	return strings.TrimPrefix(value, " "), true
}

// Close 关闭客户端
func (c *Client) Close() error {
	return nil
}

// ==================== Helpers ====================

// buildChatRequest 组装一次流式请求：消息、工具与这一轮的工具要求
func buildChatRequest(model string, req *llm.Request) chatRequest {
	apiReq := chatRequest{
		Model:         model,
		Messages:      convertMessages(req.Messages, req.SystemPrompt),
		Stream:        true,
		StreamOptions: &streamOptions{IncludeUsage: true},
	}
	if len(req.Tools) > 0 {
		apiReq.Tools = llm.FunctionTools(log, req.Tools)
		switch req.ToolChoice.Mode {
		case llm.ToolChoiceNone:
			apiReq.ToolChoice = "none"
		case llm.ToolChoiceRequired:
			apiReq.ToolChoice = namedToolChoice{Type: "function", Function: namedFunction{Name: req.ToolChoice.Name}}
		}
	}
	return apiReq
}

// onlyTool 「这一轮只能调 name」换成只带这一个工具、tool_choice 写 "required"：
// 按名字指定函数的写法（一个对象）不是每种兼容服务都收，LM Studio 的说明里只有 none / auto / required 三个字串
func onlyTool(r *chatRequest, name string) {
	r.Tools = slices.DeleteFunc(r.Tools, func(t llm.FunctionTool) bool { return t.Function.Name != name })
	r.ToolChoice = "required"
}

// namedToolChoice 指定这一轮只能调的函数
type namedToolChoice struct {
	Type     string        `json:"type"`
	Function namedFunction `json:"function"`
}

type namedFunction struct {
	Name string `json:"name"`
}

// convertMessages llm.Message を OpenAI 形式に変換
func convertMessages(msgs []llm.Message, systemPrompt string) []messageParam {
	var result []messageParam

	// システムプロンプト
	if systemPrompt != "" {
		result = append(result, messageParam{
			Role:    "system",
			Content: systemPrompt,
		})
	}

	for _, msg := range msgs {
		switch msg.Role {
		case "user":
			result = append(result, messageParam{
				Role:    "user",
				Content: msg.Content,
			})

		case "assistant":
			param := messageParam{
				Role: "assistant",
			}
			if msg.Content != "" {
				param.Content = msg.Content
			}
			for _, tc := range msg.ToolCalls {
				param.ToolCalls = append(param.ToolCalls, toolCallParam{
					ID:   tc.ID,
					Type: "function",
					Function: functionCall{
						Name:      tc.Name,
						Arguments: tc.Params,
					},
				})
			}
			result = append(result, param)

		case "tool":
			if msg.ToolResult != nil {
				result = append(result, messageParam{
					Role:       "tool",
					Content:    msg.ToolResult.Content,
					ToolCallID: msg.ToolResult.CallID,
				})
			}
		}
	}

	return result
}
