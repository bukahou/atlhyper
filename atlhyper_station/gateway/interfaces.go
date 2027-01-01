// Package gateway 封装与 Master 的通信
//
// Gateway 层负责 Agent 与 Master 之间的所有 HTTP 通信。
// 上层只依赖 MasterGateway 接口，不感知具体的 HTTP 实现细节。
//
// 通信模式:
//   - Agent 主动发起所有请求 (推送快照、拉取指令、上报结果)
//   - Master 被动响应
//   - 长轮询获取指令 (减少轮询频率)
//
// 架构位置:
//
//	Scheduler
//	    ↓
//	Service
//	    ↓
//	Gateway (本包) ← HTTP 通信
//	    ↓
//	Master 服务
package gateway

import (
	"context"

	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// MasterGateway Master 通信接口
//
// 封装所有与 Master 的通信，提供以下功能:
//   - 推送集群快照
//   - 拉取待执行指令
//   - 上报执行结果
//   - 心跳保活
//
// 配置了集群令牌时，每个请求都带 Authorization: Bearer 头。
// Master 以 401 / 403 拒绝时，各方法返回的错误可用 errors.Is(err, ErrMasterRejectedIdentity) 识别；
// 以 426 拒绝协议版本时用 IsProtocolRejection 识别（之后各方法一起暂停、到点再试，暂停中返回 ErrProtocolHold）。
type MasterGateway interface {
	// PushSnapshot 推送集群快照到 Master
	//
	// Agent 定时调用此方法，将采集的快照推送给 Master。
	// 数据使用 JSON + Gzip 压缩传输。
	//
	// HTTP: POST /agent/snapshot
	// Header: X-Cluster-ID, Content-Encoding: gzip
	PushSnapshot(ctx context.Context, snapshot *cluster.ClusterSnapshot) error

	// PollCommands 从 Master 拉取待执行指令
	//
	// 使用长轮询方式，Master 会 hold 请求直到有指令或超时。
	// 204 No Content 表示无指令。
	// topic: agentproto.TopicOps 或 TopicAI，分别对应系统操作和 AI 查询；这个话题里排着的都取，按先后一条一条给。
	//
	// HTTP: GET /agent/commands?cluster_id=xxx&topic=yyy
	PollCommands(ctx context.Context, topic string) ([]command.Command, error)

	// PollWrites 同 PollCommands，但不要只读的指令（它们由 PollReads 取）；旧版 Master 分不开，仍都给
	//
	// HTTP: GET /agent/commands?cluster_id=xxx&topic=yyy&reads=separate
	PollWrites(ctx context.Context, topic string) ([]command.Command, error)

	// PollReads 只取这个话题里的只读指令（长轮询），连同最多同时跑几条。Master 是旧版时返回 ErrReadsUnsupported
	//
	// HTTP: GET /agent/commands?cluster_id=xxx&topic=yyy-reads
	PollReads(ctx context.Context, topic string) (*agentproto.CommandResponse, error)

	// CheckReads 只问 Master 能不能把只读指令分开取、最多同时几条：立刻返回，不取指令。旧版时返回 ErrReadsUnsupported
	//
	// HTTP: GET /agent/commands?cluster_id=xxx&topic=yyy-reads&check=1
	CheckReads(ctx context.Context, topic string) (maxParallel int, err error)

	// ReportResult 上报指令执行结果到 Master
	//
	// 每执行完一个指令，立即上报结果。返回 nil = Master 已存下；
	// 返回错误时用 ResultRefusedForGood 判断以后还可不可能收下（旧版 Master 没存下也回 200，由它自己重试）。
	//
	// HTTP: POST /agent/result
	ReportResult(ctx context.Context, result *command.Result) error

	// Heartbeat 心跳
	//
	// 定时发送心跳，让 Master 知道 Agent 存活。
	//
	// HTTP: POST /agent/heartbeat
	Heartbeat(ctx context.Context) error

	// GetProbeTargets 拉外部探测的配置（只含配置过的域名，其余用默认值）
	//
	// HTTP: GET /agent/probe-targets
	GetProbeTargets(ctx context.Context) ([]probe.Target, error)
}
