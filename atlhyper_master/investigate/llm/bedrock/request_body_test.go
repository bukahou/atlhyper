package bedrock

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// sdkRequestBody 仿 SDK 交给 HTTP 客户端的请求体：关掉之后再读（含 WriteTo）返回 io.EOF 错误
type sdkRequestBody struct {
	r      *bytes.Reader
	closed bool
}

func (b *sdkRequestBody) Read(p []byte) (int, error) {
	if b.closed {
		return 0, io.EOF
	}
	return b.r.Read(p)
}

func (b *sdkRequestBody) WriteTo(w io.Writer) (int64, error) {
	if b.closed {
		return 0, io.EOF
	}
	return b.r.WriteTo(w)
}

func (b *sdkRequestBody) Close() error {
	b.closed = true
	return nil
}

type doFunc func(*http.Request) (*http.Response, error)

func (f doFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

// SDK 在 Do 返回（收到响应头）后关掉请求体；传输层的写协程这时可能才去读请求体的末尾
// （按 Content-Length 写完后再读一次确认没有多余字节）。这次读不能因 SDK 关了请求体而出错，否则传输层会关掉连接
func TestRequestBodyCopier_TransportReadsAfterSDKClosesBody(t *testing.T) {
	payload := []byte(`{"messages":[]}`)
	sdkBody := &sdkRequestBody{r: bytes.NewReader(payload)}
	req := httptest.NewRequest(http.MethodPost, "https://bedrock.example/model/m/converse-stream", nil)
	req.Body, req.ContentLength = sdkBody, int64(len(payload))

	var sent *http.Request
	var written []byte
	next := doFunc(func(r *http.Request) (*http.Response, error) {
		sent = r
		written = make([]byte, r.ContentLength)
		if _, err := io.ReadFull(r.Body, written); err != nil {
			t.Fatalf("写请求体: %v", err)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	if _, err := (requestBodyCopier{next: next}).Do(req); err != nil {
		t.Fatal(err)
	}
	_ = sdkBody.Close() // SDK：Do 返回后关掉请求体

	if n, err := io.Copy(io.Discard, sent.Body); err != nil || n != 0 {
		t.Errorf("SDK 关掉请求体之后传输层再读：n = %d err = %v，应为 0 与 nil", n, err)
	}
	if !bytes.Equal(written, payload) || sent.ContentLength != int64(len(payload)) {
		t.Errorf("发出的请求体 %q（Content-Length %d），应为 %q", written, sent.ContentLength, payload)
	}
}

// 没有请求体或长度未知（流式上传）的请求原样交出去
func TestRequestBodyCopier_PassesThroughWithoutKnownBody(t *testing.T) {
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "https://bedrock.example/x", nil),
		func() *http.Request {
			r := httptest.NewRequest(http.MethodPost, "https://bedrock.example/x", nil)
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader([]byte("stream"))), -1
			return r
		}(),
	} {
		var sent *http.Request
		next := doFunc(func(r *http.Request) (*http.Response, error) {
			sent = r
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})
		if _, err := (requestBodyCopier{next: next}).Do(req); err != nil {
			t.Fatal(err)
		}
		if sent != req {
			t.Errorf("%s Content-Length %d 的请求应原样交出", req.Method, req.ContentLength)
		}
	}
}

// 客户端发请求用的就是这一层（接在 SDK 解析好的 HTTP 客户端外面，测试替换的也一样）
func TestNewBedrockClient_WrapsHTTPClient(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	cfg := llm.Config{APIKey: "k", Model: "m", Region: "ap-northeast-1"}
	plain, err := NewBedrockClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*Client{"默认": plain, "替换": newTestClient(t, srv, cfg)} {
		if _, ok := c.api.Options().HTTPClient.(requestBodyCopier); !ok {
			t.Errorf("%s：HTTP 客户端是 %T，应包上 requestBodyCopier", name, c.api.Options().HTTPClient)
		}
	}
}
