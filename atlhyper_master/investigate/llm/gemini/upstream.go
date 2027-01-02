package gemini

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"google.golang.org/genai"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// upstream 一次提问在 HTTP 这一层的结果。SDK 交出来的错误里不一定有：状态码它取自响应体里写的（网关的错误体可能没写），
// 响应体读到一半断开时它报的是那半截 JSON 解不开。只在读流的那个 goroutine 里读写
type upstream struct {
	status  int   // 最后一次响应的状态码
	readErr error // 响应体读到一半的错误
	stop    context.CancelFunc
}

type upstreamKey struct{}

// watchUpstream 用返回的 ctx 发请求，结果记在返回的 upstream 里；用完要 stop
func watchUpstream(ctx context.Context) (context.Context, *upstream) {
	u := &upstream{}
	ctx, u.stop = context.WithCancel(ctx)
	return context.WithValue(ctx, upstreamKey{}, u), u
}

// watchedTransport 平常的传输层，把结果记进请求 ctx 里的 upstream。
// 连不上时把这次提问停掉：SDK 的重试对连不上的也重试，这里只要它重试 503
type watchedTransport struct{}

func (watchedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	u, watching := req.Context().Value(upstreamKey{}).(*upstream)
	switch {
	case !watching:
	case err != nil:
		u.stop()
	default:
		u.status = resp.StatusCode
		resp.Body = watchedBody{ReadCloser: resp.Body, seen: u}
	}
	return resp, err
}

type watchedBody struct {
	io.ReadCloser
	seen *upstream
}

func (b watchedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && err != io.EOF {
		b.seen.readErr = err
	}
	return n, err
}

// explain 把 SDK 的错误换成可分类的：
//   - 调用方停了、到时限了：按停的原因（可能正等着再试，手里还有上一次的状态码）
//   - 没收到响应（连不上等）：原样
//   - 非 2xx：带上状态码；流里的错误对象按它写的代码
//   - 响应体中途断开：断开的原因
//   - 其余是收到了回答却读不懂：不带 SDK 的原话，里面有那一段的原文（模型的回答）
func (u *upstream) explain(ctx context.Context, err error) error {
	if stopped := ctx.Err(); stopped != nil {
		if u.status >= http.StatusBadRequest {
			return fmt.Errorf("%w（最后一次响应是 %d）", stopped, u.status)
		}
		return stopped
	}
	if u.status == 0 {
		return err
	}
	if u.status >= http.StatusBadRequest {
		return &llm.HTTPError{Provider: "gemini", StatusCode: u.status, Err: err}
	}
	if u.readErr != nil {
		return u.readErr
	}
	var reported genai.APIError
	if !errors.As(err, &reported) {
		return fmt.Errorf("%w：有一段不是 Gemini 的格式", llm.ErrStreamMalformed)
	}
	if reported.Code >= http.StatusBadRequest {
		return &llm.HTTPError{Provider: "gemini", StatusCode: reported.Code, Err: err}
	}
	return fmt.Errorf("%w：%w", llm.ErrStreamMalformed, err)
}
