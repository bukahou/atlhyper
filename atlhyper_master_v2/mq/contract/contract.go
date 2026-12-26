// Package contract 指令总线各实现共用的约定：话题、排法与错误类别（叶子包，避免 mq ↔ 实现循环引用）
package contract

import (
	"context"
	"errors"
	"fmt"
	"time"

	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/command"
)

// 话题：入队时按来源分。每个集群每个话题两条队列：会改集群的一条，只读的一条（command.RunsInParallel）
const (
	TopicOps = agentproto.TopicOps // Web 页面发起的操作与查询
	TopicAI  = agentproto.TopicAI  // AI 工具调用
)

// 来取时除了整个话题（先给会改集群的，再给只读的；只会一条一条取的旧版 Agent 用），还能只取其中一类：
// 只读的另有人在取（reads=separate）的只取会改集群的；只读的可以同时跑几条，各取各的
const (
	TakeOpsWrites = "ops-writes"
	TakeAIWrites  = "ai-writes"
)

var (
	TakeOpsReads = agentproto.ReadsTopic(TopicOps)
	TakeAIReads  = agentproto.ReadsTopic(TopicAI)
)

// 只读队列里两类指令的排法：内容读取（日志、配置）排在观测查询（command.IsTelemetryQuery）前面，两类各自先来先取。
// 观测查询排着的条数有上限，超了这一条不入队。
const (
	// MaxQueuedQueries 一条队列里最多排着几条观测查询（不含 Agent 正在做的）。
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

// CheckTopic 入队的话题是否在名单里
func CheckTopic(topic string) error {
	switch topic {
	case TopicOps, TopicAI:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrUnknownTopic, topic)
	}
}

// QueueOf 一条指令在它的话题里排哪条队列
func QueueOf(topic, action string) string {
	if command.RunsInParallel(action) {
		return agentproto.ReadsTopic(topic)
	}
	return topic + writesSuffix
}

const writesSuffix = "-writes"

// QueuesFor 来取 take 的看哪几条队列（按先后）；take 是整个话题，或其中一类
func QueuesFor(take string) ([]string, error) {
	switch take {
	case TopicOps, TopicAI:
		return []string{take + writesSuffix, agentproto.ReadsTopic(take)}, nil
	case TakeOpsWrites, TakeAIWrites, TakeOpsReads, TakeAIReads:
		return []string{take}, nil
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownTopic, take)
	}
}

// QueueToReturn 按 take 取出来、没能交出去的指令放回哪条队列
func QueueToReturn(take, action string) (string, error) {
	queues, err := QueuesFor(take)
	if err != nil {
		return "", err
	}
	if len(queues) == 1 {
		return queues[0], nil
	}
	return QueueOf(take, action), nil
}

// OnlyReads 来取的是不是只读那一类
func OnlyReads(take string) bool { return take == TakeOpsReads || take == TakeAIReads }
