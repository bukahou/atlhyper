// atlhyper_master_v2/ai/llm/bedrock/request_body.go
// 请求体先读进内存再交给传输层，与 SDK 自己的请求体脱钩
package bedrock

import (
	"bytes"
	"fmt"
	"io"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
)

// requestBodyCopier 包在 SDK 的 HTTP 客户端外面：长度已知的请求体先读进内存，交给传输层的是一份独立的副本。
//
// SDK 在 Do 返回（收到响应头）后会关掉它给的请求体，关掉之后再读（含 WriteTo）返回 io.EOF 错误。
// 而 net/http 的写协程把请求体按 Content-Length 写完之后，还要再读一次确认没有多余字节；
// 对端在请求体到齐后马上回响应时，这次读可能落在 SDK 关掉之后，传输层就判定写失败、关掉连接，
// 正在读的流式响应随即报 use of closed network connection（按连接中断分类）。
// 副本是内存里的 bytes.Reader，不受 SDK 关请求体影响。长度未知（流式上传）的请求原样交出
type requestBodyCopier struct {
	next bedrockruntime.HTTPClient
}

// Do 实现 bedrockruntime.HTTPClient
func (c requestBodyCopier) Do(req *http.Request) (*http.Response, error) {
	if req.Body == nil || req.Body == http.NoBody || req.ContentLength <= 0 {
		return c.next.Do(req)
	}
	body, err := io.ReadAll(req.Body)
	_ = req.Body.Close() // 已读完；传输层拿到的是副本，原来的由这里关
	if err != nil {
		return nil, fmt.Errorf("读请求体: %w", err)
	}
	copied := req.Clone(req.Context())
	copied.Body = io.NopCloser(bytes.NewReader(body))
	copied.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	copied.ContentLength = int64(len(body))
	return c.next.Do(copied)
}
