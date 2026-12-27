package model

import "errors"

// 创建与执行指令的错误类别。Gateway 按 errors.Is 映射成状态码，⛔ 不比对错误文案。
var (
	// ErrInvalidCommand 指令参数不合法（缺字段、目标名不合法、来源 × 动作不在名单里）
	ErrInvalidCommand = errors.New("指令参数不合法")
	// ErrClusterOffline 集群没有在线的 Agent：发了也没人取
	ErrClusterOffline = errors.New("集群没有在线的 Station")
	// ErrEnqueueFailed 指令没能放进队列
	ErrEnqueueFailed = errors.New("指令未能入队")
	// ErrHistoryNotRecorded 会改集群的指令写不进指令历史：为了留痕，没有下发
	ErrHistoryNotRecorded = errors.New("指令历史写不进，指令没有下发")
	// ErrOwnCredentials 要读的内容是 AtlHyper 自己的凭据：谁都不给看，没有下发
	ErrOwnCredentials = errors.New("内容是 AtlHyper 自己的凭据，不给看")
	// ErrOwnershipUnknown 要读的内容是不是 AtlHyper 自己的凭据，现在判断不了（还没收到这个集群的快照）：没有下发
	ErrOwnershipUnknown = errors.New("还判断不了内容是不是 AtlHyper 自己的凭据，没有下发")
)
