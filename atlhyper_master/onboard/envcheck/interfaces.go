// Package envcheck 环境体检：这个集群是什么样，每一样数据到没到、没到的为什么、怎么开。
// 只看事实（Station 带来的环境、各样数据最近一次什么时候到），认不出的写认不出，不猜。
//
// 文件分布：
//   - judge.go      — 一份事实判一遍（纯函数），合成四类与最上面那一句
//   - recognise.go  — 认入口、网格、网络插件：控制器名、接口组、节点注解 → 产品名
//   - ingress.go    — 入口的请求；ingress_install.go — 入口自己的指标怎么开（按它怎么装的给命令）
//   - logs.go       — 日志
//   - traces.go     — 链路、只送来一部分的、没有说是哪个 Pod 的
//   - apps.go      — 应用发给本节点的 Agent 时，哪几台节点上没有它
//   - usage.go      — 机器、容器、卷
//   - rest.go       — 探测、丢包、存储、Station、K8s、etcd、温度、网格
//   - howto.go      — 怎么开：能复制的一行按这套装法给
//   - tags.go       — 顶上那一排「认出了什么」
//   - service.go    — 取事实；记「先不管」
package envcheck

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

// Checker 网关用
type Checker interface {
	// Check 整页；没有这个集群时返回 ErrNoCluster
	Check(ctx context.Context, clusterID string) (*model.EnvironmentCheck, error)
	// Brief 总览那一条与三页空着时的原因；userID 为 0 = 没登录。不向 Station 现查
	Brief(ctx context.Context, clusterID string, userID int64) (*model.EnvironmentBrief, error)
	// Clusters 每个集群几样要做、几件要留意
	Clusters(ctx context.Context) ([]model.EnvironmentCluster, error)
	// Dismiss 这个人对这几样「先不管」；认不出的键不收（ErrInvalidItems）
	Dismiss(ctx context.Context, userID int64, clusterID string, items []string) error
}

var (
	ErrNoCluster    = errors.New("没有这个集群")
	ErrInvalidItems = errors.New("没有这几样")
)

// Store 集群的快照与在线状态（datahub.Store 满足）
type Store interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
	ListAgents() ([]agent.AgentInfo, error)
}

// Freshness 各样数据最近一次什么时候到（query.OTelQuery 满足）
type Freshness interface {
	GetSignalFreshness(ctx context.Context, clusterID string) (*model.FreshnessResponse, error)
}

// Probes 各域名从外面探测的结果（probes.Service 满足）
type Probes interface {
	ProbeStatuses(ctx context.Context, clusterID string) ([]model.ProbeHostStatus, error)
}

// Dismissals 谁对哪几样说过先不管（database.EnvironmentDismissalRepository 满足）
type Dismissals interface {
	List(ctx context.Context, userID int64, clusterID string) ([]string, error)
	Save(ctx context.Context, userID int64, clusterID string, items []string, at time.Time) error
}
