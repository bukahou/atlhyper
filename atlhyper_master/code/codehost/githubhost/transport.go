package githubhost

import (
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
)

// maxResponseBytes 一次响应最多读多少（递归目录树 GitHub 自己限 7 MB 左右；按行追溯的 JSON 也在这个量级以内）
const maxResponseBytes = 16 << 20

// maxFileBytes 读一个文件最多多大：超过的不取（整份在内存里处理、进缓存）；GitHub 自己的上限是 100 MB
const maxFileBytes = 8 << 20

// limitBody 响应体读到上限就报错，⛔ 不无限读
type limitBody struct {
	r io.ReadCloser
	n int64
}

func (b *limitBody) Read(p []byte) (int, error) {
	if b.n <= 0 {
		return 0, errResponseTooLarge
	}
	if int64(len(p)) > b.n {
		p = p[:b.n]
	}
	n, err := b.r.Read(p)
	b.n -= int64(n)
	return n, err
}

func (b *limitBody) Close() error { return b.r.Close() }

type tooLargeError struct{}

func (tooLargeError) Error() string { return "github: 响应超过上限" }

var errResponseTooLarge error = tooLargeError{}

// limitTransport 给每个响应体套上上限
type limitTransport struct{ base http.RoundTripper }

func (t limitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = &limitBody{r: resp.Body, n: maxResponseBytes}
	return resp, nil
}

// rateGate GraphQL 的限流（go-github 自己记 REST 的限流，GraphQL 客户端不记）：
// 按响应头（X-RateLimit-Remaining / X-RateLimit-Reset / Retry-After，结构化字段）记下到什么时候不能调，期间不发请求
type rateGate struct {
	mu    sync.Mutex
	until time.Time
	now   func() time.Time
	base  http.RoundTripper
}

// secondaryBackoff 被二级限流、又没给 Retry-After 时等多久
const secondaryBackoff = time.Minute

func (g *rateGate) RoundTrip(req *http.Request) (*http.Response, error) {
	now := g.now()
	g.mu.Lock()
	until := g.until
	g.mu.Unlock()
	if now.Before(until) {
		return nil, &codehost.RateLimitedError{Resource: codehost.ResourceGraphQL, RetryAt: until}
	}
	resp, err := g.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	limited := resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests
	exhausted := resp.Header.Get("X-RateLimit-Remaining") == "0"
	if !limited && !exhausted {
		return resp, nil
	}
	retryAt := time.Time{}
	if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s >= 0 {
		retryAt = now.Add(time.Duration(s) * time.Second)
	} else if exhausted {
		if reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			retryAt = time.Unix(reset, 0)
		}
	}
	if retryAt.IsZero() {
		if !exhausted && resp.Header.Get("Retry-After") == "" && resp.StatusCode == http.StatusForbidden {
			return resp, nil // 403 但不是限流（没权限）：照常交给客户端
		}
		retryAt = now.Add(secondaryBackoff)
	}
	g.mu.Lock()
	if retryAt.After(g.until) {
		g.until = retryAt
	}
	g.mu.Unlock()
	if !limited {
		return resp, nil // 这一次成功了，额度刚用完：下次再拦
	}
	_ = resp.Body.Close()
	return nil, &codehost.RateLimitedError{Resource: codehost.ResourceGraphQL, RetryAt: retryAt}
}
