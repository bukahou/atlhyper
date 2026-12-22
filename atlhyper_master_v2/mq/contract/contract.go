// Package contract 指令总线各实现共用的约定：话题名单与错误类别（叶子包，避免 mq ↔ 实现循环引用）
package contract

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// 话题：每个集群每个话题一条队列，互不阻塞
const (
	TopicOps = "ops" // Web 页面发起的操作与查询
	TopicAI  = "ai"  // AI 工具调用
)

// 同一条队列里两类指令的排法：Agent 一个话题一次只取一条、做完再取下一条，
// 所以观测查询（command.IsTelemetryQuery）排在其余指令（操作、内容读取）后面，操作不等前面排着的查询；
// 两类各自先来先取。观测查询排着的条数有上限，超了这一条不入队。
const (
	// MaxQueuedQueries 一条队列里最多排着几条观测查询（不含 Agent 正在做的那一条）。
	// 查询一条通常不到 1 秒，排得更多的大多等不到结果（等待上限 30 秒）就被撤回
	MaxQueuedQueries = 32
	// QueryBacklogRetryAfter 查询排满时建议调用方隔多久再试
	QueryBacklogRetryAfter = 5 * time.Second
)

var (
	// ErrUnknownTopic 话题不在名单里（不为它建队列）
	ErrUnknownTopic = errors.New("未知的指令话题")
	// ErrQueueFull 队列已满：没人取的指令不能无限堆积
	ErrQueueFull = errors.New("指令队列已满")
	// ErrQueryBacklogFull 这个队列里排着的观测查询已到 MaxQueuedQueries：这一条查询不入队（操作不受影响）；同时是 ErrQueueFull
	ErrQueryBacklogFull = fmt.Errorf("排着的观测查询已满: %w", ErrQueueFull)
	// ErrWaitTimeout 等指令结果等到了上限（同时是 context.DeadlineExceeded）。
	// 「超时」是一种失败，⛔ 不用 (nil, nil) 表示
	ErrWaitTimeout = fmt.Errorf("等待指令结果超时: %w", context.DeadlineExceeded)
	// ErrNotDelivered 等到上限时指令还没被 Agent 取走，已从队列撤回（不会再执行）；同时是 ErrWaitTimeout
	ErrNotDelivered = fmt.Errorf("指令没被取走，已撤回: %w", ErrWaitTimeout)
	// ErrWithdrawn 等的过程中指令被撤回了（人点了撤回，或下发的理由不成立了），没有交给 Agent、不会再执行
	ErrWithdrawn = errors.New("指令已被撤回")
)

// CheckTopic 话题是否在名单里
func CheckTopic(topic string) error {
	switch topic {
	case TopicOps, TopicAI:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrUnknownTopic, topic)
	}
}
