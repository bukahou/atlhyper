// Package serviceworkload 链路里的服务名 → 采集器给它标的 Deployment，由 Master 记下并存进库：Deployment 还在就一直记着。
// Agent 只带最近 7 天见过的；服务更久没请求时，服务名对应规则（serviceresolve.Resolver.ResolveService / TracedName）
// 靠这里记下的照样认得出它的工作负载，AIOps 引擎里它的实体键因此不变。
// 快照进 DataHub 之前补进 OTel.ServiceWorkloads，引擎与读快照的各处看到的是同一份对应
package serviceworkload

import (
	"context"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// Memory 链路服务名与 Deployment 的对应（满足 processor.SnapshotEnricher）
type Memory interface {
	// EnrichSnapshot 合进这份快照带来的对应，再把记下的、Agent 没带的补进快照的 OTel.ServiceWorkloads
	EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot)
	// Start 从库里读回（须在开始收快照之前调用），开始定期写库
	Start(ctx context.Context)
	// Stop 停止定期写库，最后写一次
	Stop()
}

// NewServiceWorkloadMemory 创建对应的记忆；行存在 repo 里
func NewServiceWorkloadMemory(repo database.TracedServiceWorkloadRepository) Memory {
	return newMemory(repo)
}
