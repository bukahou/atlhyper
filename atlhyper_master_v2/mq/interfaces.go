// atlhyper_master_v2/mq/interfaces.go
// CommandBus 接口定义
// 按调用方拆分为 Producer (上层) 和 Consumer (AgentSDK)
package mq

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/mq/contract"
	"AtlHyper/model_v3/command"
)

// Topic 常量（定义在 contract 包，这里转出供上层使用）
const (
	TopicOps = contract.TopicOps // 系统操作（Web UI 发起的 scale, restart 等）
	TopicAI  = contract.TopicAI  // AI 指令（AI 发起的查询/操作）
)

// QueryBacklogRetryAfter 排着的观测查询满时建议隔多久再试（定义在 contract 包）
const QueryBacklogRetryAfter = contract.QueryBacklogRetryAfter

// 总线错误类别（定义在 contract 包）
var (
	ErrUnknownTopic = contract.ErrUnknownTopic
	ErrQueueFull    = contract.ErrQueueFull
	// ErrQueryBacklogFull 排着的观测查询已满（同时是 ErrQueueFull）
	ErrQueryBacklogFull = contract.ErrQueryBacklogFull
	ErrWaitTimeout      = contract.ErrWaitTimeout
	ErrNotDelivered     = contract.ErrNotDelivered
)

// Producer 指令发送端 (上层: Gateway/Service 使用)
type Producer interface {
	// EnqueueCommand 入队指令到指定 topic。观测查询排在操作后面，排着的查询满了返回 ErrQueryBacklogFull（见 contract）
	EnqueueCommand(clusterID, topic string, cmd *command.Command) error

	// GetCommandStatus 获取指令状态
	GetCommandStatus(cmdID string) (*command.Status, error)

	// WaitCommandResult 等待指令执行完成（同步等待）
	// 阻塞直到 Agent 上报结果、超时、或 ctx 取消
	// 超时返回 ErrWaitTimeout，ctx 取消返回 ctx.Err()；err 为 nil 时结果一定不为 nil
	WaitCommandResult(ctx context.Context, cmdID string, timeout time.Duration) (*command.Result, error)
}

// Consumer 指令消费端 (下层: AgentSDK 使用)
type Consumer interface {
	// WaitCommand 等待指定 topic 的指令（长轮询）
	// Agent 为每个 topic 开独立 goroutine 轮询
	WaitCommand(ctx context.Context, clusterID, topic string, timeout time.Duration) (*command.Command, error)

	// AckCommand 确认指令完成，返回这条指令被采纳的结论：同一条指令已有结论时是那一条（以第一次为准，这一次不写入），
	// 队列里没有这条指令（过了保留期或主控重启过）时是这一次的。
	// clusterID 是回报方的集群：非空且指令属于另一个集群时返回 command.ErrNotOwnedByCluster，不写入结果。
	// 传空串表示不核对归属（Master 自己判定指令过期时使用）。
	AckCommand(clusterID, cmdID string, result *command.Result) (*command.Result, error)
}

// CommandBus 完整接口 (工厂创建 + 生命周期管理)
type CommandBus interface {
	Producer
	Consumer

	// Start 启动 CommandBus
	Start() error

	// Stop 停止 CommandBus
	Stop() error
}
