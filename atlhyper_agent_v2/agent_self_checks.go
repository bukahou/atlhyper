package atlhyper_agent_v2

import (
	"context"
	"time"

	chquery "AtlHyper/atlhyper_agent_v2/repository/ch/query"
	"AtlHyper/model_v3/apm"
)

// startSelfChecks 起定时的自查，跑到 ctx 结束；没有 ClickHouse 时没有可查的
func (a *Agent) startSelfChecks(ctx context.Context) {
	// 契约自检: otel_traces / otel_logs 的枚举字符串、node-exporter 指标清单、节点的主机标识
	// 都由 Collector exporter 或上报方 SDK 决定，对不上时查询会静默返回空行。启动后查一次并
	// 每 10 分钟重跑 —— 被观测应用往往在 Agent 启动之后才开始上报，只查一次会错过。
	if a.chClient != nil {
		go chquery.RunEnumContractChecks(ctx, a.chClient, a.contractWith, a.contractDelay, 10*time.Minute)
		if a.probeExport {
			go chquery.RunProbeContractChecks(ctx, a.chClient, 10*time.Minute)
		}
	}
	// 接入体检：每 10 分钟自查一次各服务报了哪些属性名、指标名，结果随快照带给主控
	if a.conformance != nil {
		go a.conformance.Run(ctx, apm.ConformanceInterval)
	}
}
