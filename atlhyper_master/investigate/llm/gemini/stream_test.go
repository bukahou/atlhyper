package gemini_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/investigate/llm/gemini"
)

// answer 假的服务端的一次响应
type answer struct {
	status int // 0 = 200
	body   string
	cut    bool // 写完就断开，不收尾
}

const finished = `data: {"candidates":[{"content":{"parts":[{"text":"好"}]},"finishReason":"STOP"}]}` + "\n\n"

// ask 问一次，假的服务端依次给出 answers（用完后重复最后一个）；返回读完的结果、收到几次请求
func ask(t *testing.T, answers ...answer) (llm.StreamResult, int, error) {
	t.Helper()
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := answers[min(asked, len(answers)-1)]
		asked++
		if a.status != 0 {
			w.WriteHeader(a.status)
		}
		fmt.Fprint(w, a.body)
		if a.cut {
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		}
	}))
	defer srv.Close()
	result, err := askAt(t, srv.URL)
	return result, asked, err
}

func askAt(t *testing.T, address string) (llm.StreamResult, error) {
	t.Helper()
	c, err := gemini.NewGeminiClient(redactTestKey, "gemini-test", address)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := c.ChatStream(t.Context(), &llm.Request{Messages: []llm.Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	return llm.ReadStream(t.Context(), stream, nil)
}

// 提问或回答被安全审核拦下的是「拒绝回答」，不是中断；思考的内容不当作回答
func TestChatStream_BlockedAndThought(t *testing.T) {
	for name, c := range map[string]struct {
		body, text string
		finish     llm.FinishReason
	}{
		"提问被拦下":  {`{"promptFeedback":{"blockReason":"SAFETY"}}`, "", llm.FinishContentFilter},
		"回答被拦下":  {`{"candidates":[{"finishReason":"SAFETY"}]}`, "", llm.FinishContentFilter},
		"思考与回答":  {`{"candidates":[{"content":{"parts":[{"text":"想","thought":true},{"text":"好"}]},"finishReason":"STOP"}]}`, "好", llm.FinishStop},
		"到了输出上限": {`{"candidates":[{"content":{"parts":[{"text":"说到"}]},"finishReason":"MAX_TOKENS"}]}`, "说到", llm.FinishLength},
	} {
		got, _, err := ask(t, answer{body: "data: " + c.body + "\n\n"})
		if err != nil || got.Text != c.text || got.FinishReason != c.finish {
			t.Errorf("%s：%q、%q、%v", name, got.Text, got.FinishReason, err)
		}
	}
}

// 用量照通用层的口径：输入已含缓存的那部分；思考的用量另有一项（回答的用量里不含它），按输出计费，算进输出并单列出来
func TestChatStream_Usage(t *testing.T) {
	for name, c := range map[string]struct {
		usage string
		want  llm.Usage
	}{
		"有思考": {`"promptTokenCount":100,"cachedContentTokenCount":40,"candidatesTokenCount":7,"thoughtsTokenCount":30,"totalTokenCount":137`,
			llm.Usage{InputTokens: 100, OutputTokens: 37, CacheReadInputTokens: 40, ReasoningOutputTokens: 30}},
		"没有思考": {`"promptTokenCount":100,"candidatesTokenCount":7,"totalTokenCount":107`, llm.Usage{InputTokens: 100, OutputTokens: 7}},
	} {
		body := `{"candidates":[{"content":{"parts":[{"text":"好"}]},"finishReason":"STOP"}],"usageMetadata":{` + c.usage + `}}`
		got, _, err := ask(t, answer{body: "data: " + body + "\n\n"})
		if err != nil || got.Usage == nil || *got.Usage != c.want {
			t.Errorf("%s：%+v、%v，要 %+v", name, got.Usage, err, c.want)
		}
	}
}

// 失败按 HTTP 状态码分类，响应体里写没写代码都一样；读到一半断开的是断开，不说成解不开；报错里没有密钥，也没有解不开的那段回答
func TestChatStream_Failures(t *testing.T) {
	for name, c := range map[string]struct {
		answer answer
		want   llm.ErrorKind
	}{
		"错误体没写代码":    {answer{status: 401, body: `{"error":{"message":"bad key ` + redactTestKey + `"}}`}, llm.ErrKindAuth},
		"错误体不是 JSON": {answer{status: 403, body: "<html>" + redactTestKey}, llm.ErrKindForbidden},
		"流里报限流":      {answer{body: `data: {"error":{"code":429,"message":"slow down"}}` + "\n\n"}, llm.ErrKindRateLimited},
		"流里报错没写代码":   {answer{body: `data: {"error":{"message":"oops"}}` + "\n\n"}, llm.ErrKindProviderError},
		"一段解不开":      {answer{body: `data: {"candidates":[{"content":"机密"` + "\n\n"}, llm.ErrKindProviderError},
		"回的不是事件流":    {answer{body: `[{"candidates":[{"content":"机密"}]}]`}, llm.ErrKindProviderError},
		"一段写到一半断开":   {answer{body: `data: {"candidates":[{"content":"机密`, cut: true}, llm.ErrKindConnectionLost},
	} {
		_, asked, err := ask(t, c.answer)
		if kind := llm.Classify(err); kind != c.want || asked != 1 {
			t.Errorf("%s：分类 %q，应为 %q；请求 %d 次；%v", name, kind, c.want, asked, err)
		}
		if err != nil && (strings.Contains(err.Error(), redactTestKey) || strings.Contains(err.Error(), "机密")) {
			t.Errorf("%s：报错里带着不该有的内容：%v", name, err)
		}
	}
}

// 503 隔一会儿再试；别的状态码、连不上都当场报；没说完的不自己再发请求接着要
func TestChatStream_Retries(t *testing.T) {
	if got, asked, err := ask(t, answer{status: 503}, answer{body: finished}); err != nil || got.Text != "好" || asked != 2 {
		t.Errorf("503 之后再试：%q，请求 %d 次，%v", got.Text, asked, err)
	}
	if _, asked, err := ask(t, answer{status: 500}, answer{body: finished}); llm.Classify(err) != llm.ErrKindProviderError || asked != 1 {
		t.Errorf("500 不再试：请求 %d 次，%v", asked, err)
	}
	half := answer{body: `data: {"candidates":[{"content":{"parts":[{"text":"说到"}]},"continuationToken":"dG9rZW4="}]}` + "\n\n"}
	if _, asked, err := ask(t, half, answer{body: finished}); llm.Classify(err) != llm.ErrKindIncomplete || asked != 1 {
		t.Errorf("没说完：请求 %d 次，%v", asked, err)
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	start := time.Now()
	if _, err := askAt(t, gone.URL); llm.Classify(err) != llm.ErrKindUnreachable || time.Since(start) > 900*time.Millisecond {
		t.Errorf("连不上要当场报：%v 之后 %v", time.Since(start), err)
	}
}

// 等着再试 503 的时候调用方停了、到时限了，当场收尾，按停的原因算，不按最后一次的状态码算
func TestChatStream_StoppedWhileRetrying(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer srv.Close()
	c, err := gemini.NewGeminiClient(redactTestKey, "gemini-test", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	late, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	for want, ctx := range map[llm.ErrorKind]context.Context{llm.ErrKindCanceled: canceled, llm.ErrKindTimeout: late} {
		start := time.Now()
		stream, err := c.ChatStream(ctx, &llm.Request{Messages: []llm.Message{{Role: "user", Content: "hi"}}})
		if err != nil {
			t.Fatal(err)
		}
		for chunk := range stream {
			if kind := llm.Classify(chunk.Error); kind != want {
				t.Errorf("分类 %q，应为 %q：%v", kind, want, chunk.Error)
			}
		}
		if took := time.Since(start); took > 900*time.Millisecond {
			t.Errorf("%s：%v 之后才收尾", want, took)
		}
	}
}

// 密钥、地址、走哪个后端只看给的配置，不看 SDK 认得的环境变量
func TestNewGeminiClient_IgnoresEnvironment(t *testing.T) {
	asked := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path + " " + r.Header.Get("X-Goog-Api-Key")
		fmt.Fprint(w, finished)
	}))
	defer srv.Close()
	for name, value := range map[string]string{
		"GOOGLE_API_KEY": "env-key-placeholder", "GEMINI_API_KEY": "env-key-placeholder", "GOOGLE_GEMINI_BASE_URL": srv.URL,
		"GOOGLE_GENAI_USE_VERTEXAI": "true", "GOOGLE_GENAI_USE_ENTERPRISE": "true", "GOOGLE_GENAI_API_VERSION": "v9",
		"GOOGLE_CLOUD_PROJECT": "demo", "GOOGLE_CLOUD_LOCATION": "global",
	} {
		t.Setenv(name, value)
	}
	if c, err := gemini.NewGeminiClient("", "gemini-test", srv.URL); err == nil {
		t.Errorf("没有给密钥应报错：%v", c)
	}
	if _, err := askAt(t, ""); err == nil || asked != "" {
		t.Errorf("没填地址时应去官方地址（测试里连不上），却发到了 %q：%v", asked, err)
	}
	if _, err := askAt(t, srv.URL); err != nil || asked != "/v1beta/models/gemini-test:streamGenerateContent "+redactTestKey {
		t.Errorf("发到 %q：%v", asked, err)
	}
}

// 进程注册了全局的 tracer provider 时，SDK 也不另打段（公共层已经打了一份）
func TestChatStream_NoSDKSpans(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	if _, _, err := ask(t, answer{body: finished}); err != nil {
		t.Fatal(err)
	}
	for _, s := range rec.Ended() {
		t.Errorf("SDK 不应自己打段：%s", s.Name())
	}
}
