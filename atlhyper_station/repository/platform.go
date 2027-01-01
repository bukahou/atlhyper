package repository

import (
	"context"
	"time"
)

// Attempt 往外试一次的结果
type Attempt struct {
	OK        bool
	LatencyMs float64
	ErrorType string // 没成的原因（cluster.EndpointError*）；成了为空
}

// PlatformProbeRepository 集群底层的检查：每次调用试一次，时限由实现自己定（ctx 取消时提前返回）— 实现: repository/platform/
type PlatformProbeRepository interface {
	// ConnectPod 连一个 Pod 的端口，连上就断开
	ConnectPod(ctx context.Context, address string) Attempt
	// ConnectKubelet 连一台节点的 kubelet 端口，连上就断开
	ConnectKubelet(ctx context.Context, nodeIP string) Attempt
	// CheckEtcd 问一个 API server 它背后的 etcd 正不正常；LatencyMs 是花在 etcd 上的时间
	CheckEtcd(ctx context.Context, apiServer string) Attempt
	// ResolveName 向一个 DNS 地址问一个完整的名字
	ResolveName(ctx context.Context, server, name string) Attempt
}

// PlatformProbeTimeout 试一次最多多久。etcd 的检查在 API server 里自己有 2 秒的上限，要等得到它的结论
const (
	PlatformConnectTimeout = 2 * time.Second
	PlatformAnswerTimeout  = 4 * time.Second
)
