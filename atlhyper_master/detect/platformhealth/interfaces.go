// Package platformhealth 集群底层正不正常：把 Agent 报来的事实（节点之间、etcd、DNS，见 cluster.PlatformChecks）
// 与节点指标里的磁盘写入耗时判成「出没出事、是哪台、哪一层」，给 AIOps 引擎开事件、给页面与 AI 看。
//
// 文件分布：
//   - judge.go    — 一份快照判一遍（纯函数），把各项合起来
//   - outlook.go  — 从 Agent 往外的路这一轮怎么样：etcd 与 DNS 下结论之前先看它
//   - network.go  — 节点之间
//   - disk.go     — 磁盘写入（要记着过线多久、平时多快）
//   - etcd.go     — 每个 API server 背后的 etcd
//   - dns.go      — 集群 DNS
//   - drops.go    — 各节点丢的包，和平时比（只作证据，不判成出事）
//   - tracker.go  — 各集群最近一次的判断；查不到的那一会儿接着用上一次的；归组认哪台节点
package platformhealth

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// Watcher AIOps 引擎每份快照调一次，拿这一轮的不正常
type Watcher interface {
	// Observe recovering 是不就绪、或刚重启回来的节点：它们的事已有「节点不就绪」管，这里不另说
	Observe(clusterID string, snap *cluster.ClusterSnapshot, recovering map[string]bool, now time.Time) []aiops.PlatformFault
	// NodeTroubles 归组认的：正在出事、与好了不到 within 的，按哪台先当代表排好（一台有几处时都在）
	NodeTroubles(clusterID string, within time.Duration, now time.Time) []aiops.PlatformFault
}

// Reader 页面与 AI 看最近一次的判断
type Reader interface {
	// View 没有这个集群的快照时四行都是「不知道」；IncidentID 由调用方按 Subject 填
	View(clusterID string) model.PlatformHealth
}
