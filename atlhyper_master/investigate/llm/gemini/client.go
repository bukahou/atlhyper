// Gemini LLM 客户端实现（官方 Go SDK：google.golang.org/genai，走 Gemini API）
package gemini

import (
	"context"
	"fmt"
	"net/http"

	"google.golang.org/genai"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/common/logger"
)

var log = logger.Module("Gemini")

const (
	officialURL = "https://generativelanguage.googleapis.com"
	apiVersion  = "v1beta"
)

// Client Gemini 客户端
type Client struct {
	client *genai.Client
	model  string
	apiKey string // 只用于从错误文字里抹掉密钥（见 redactAPIKey）
}

// NewGeminiClient 创建 Gemini 客户端（不发请求）
//
// baseURL 可选，为空时使用官方地址；末尾写不写 /v1beta 都行（SDK 自己接）。
// ⚠️ 走哪个后端、密钥、地址、接口版本都要写明：没写的 SDK 会去读进程的环境变量（GOOGLE_API_KEY、GOOGLE_GEMINI_BASE_URL 等）
func NewGeminiClient(apiKey, model, baseURL string) (*Client, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("gemini api key is required")
	}
	if baseURL == "" {
		baseURL = officialURL
	}
	base, err := llm.APIBase(baseURL, apiVersion)
	if err != nil {
		return nil, err
	}
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:     apiKey,
		Backend:    genai.BackendGeminiAPI,
		HTTPClient: &http.Client{Transport: watchedTransport{}},
		HTTPOptions: genai.HTTPOptions{
			BaseURL:    base.String(),
			APIVersion: apiVersion,
			// 503（型号一时忙不过来）隔 1 秒起、逐次拉长到 10 秒再试，合计约 10 分钟，先到调用方的时限就停；
			// 别的状态码与连不上都不再试（见 watchedTransport）
			RetryOptions: &genai.HTTPRetryOptions{
				Attempts:        genai.Ptr(int32(66)),
				InitialDelay:    genai.Ptr(1.0),
				ExpBase:         genai.Ptr(1.3),
				MaxDelay:        genai.Ptr(10.0),
				HTTPStatusCodes: []int32{http.StatusServiceUnavailable},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create gemini client: %w", redactAPIKey(err, apiKey))
	}
	return &Client{client: client, model: model, apiKey: apiKey}, nil
}

// ChatStream 发送流式对话请求
func (c *Client) ChatStream(ctx context.Context, req *llm.Request) (<-chan *llm.Chunk, error) {
	config := &genai.GenerateContentConfig{
		AutomaticContinuation: genai.Ptr(false), // 断了就是断了：SDK 默认会自己再发请求接着要
	}
	if req.SystemPrompt != "" {
		config.SystemInstruction = genai.NewContentFromText(req.SystemPrompt, genai.RoleUser)
	}
	if len(req.Tools) > 0 {
		config.Tools = convertTools(req.Tools)
		config.ToolConfig = toolConfigFor(req.ToolChoice)
	}

	ch := make(chan *llm.Chunk, 32)
	go func() {
		defer close(ch)
		watchedCtx, watched := watchUpstream(ctx)
		defer watched.stop()
		c.readStream(ctx, c.client.Models.GenerateContentStream(watchedCtx, c.model, contentsFor(req.Messages), config), watched, ch)
	}()
	return ch, nil
}

// Close 无需释放资源（HTTP 连接由标准库管理）
func (c *Client) Close() error { return nil }
