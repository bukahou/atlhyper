package codehost

import (
	"errors"
	"fmt"
	"time"
)

// 错误（调用方用 errors.Is / errors.As 判断，⛔ 不比较文案）
var (
	// ErrNotFound 托管上没有这个东西（仓库、提交、文件，或读不了的私有仓库）
	ErrNotFound = errors.New("codehost: 没有这个东西")
	// ErrInvalid 参数不合格（仓库名、提交号、路径）
	ErrInvalid = errors.New("codehost: 参数不合格")
	// ErrTooLarge 有这个文件，但太大：超过读取的上限，或托管不给内容（⛔ 不当成没有、不当成空文件）
	ErrTooLarge = errors.New("codehost: 文件太大")
	// ErrBudgetExhausted 这一次请求的调用次数用完了（见 WithCallBudget）
	ErrBudgetExhausted = errors.New("codehost: 这一次的调用次数用完了")
)

// 限流的额度（GitHub 各自分开算）
const (
	ResourceCore    = "core"    // REST
	ResourceSearch  = "search"  // 代码搜索（每分钟 10 次）
	ResourceGraphQL = "graphql" // 按行追溯
)

// RateLimitedError 被限流：RetryAt 之前不再调用（退避期间结果写「限流中」，⛔ 不当成没有）
type RateLimitedError struct {
	Resource string
	RetryAt  time.Time
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("codehost: %s 被限流，%s 之后再试", e.Resource, e.RetryAt.UTC().Format(time.RFC3339))
}

// RateLimited err 是不是被限流
func RateLimited(err error) (*RateLimitedError, bool) {
	var e *RateLimitedError
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}
