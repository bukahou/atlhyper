package atlhyper_station

import (
	"context"
	"time"

	"AtlHyper/atlhyper_station/config"
	checkquery "AtlHyper/atlhyper_station/repository/ch/query/check"
	"AtlHyper/model/apm"
)

// storeRetry 存储还没就绪时隔多久再问一次
const storeRetry = 5 * time.Second

// startSelfChecks 起定时的自查，跑到 ctx 结束；没有 ClickHouse 时没有可查的。
// 都从存储就绪起算：本程序比它先起来，一启动就查的话头一次总是查不成，要再等十分钟
func (a *Agent) startSelfChecks(ctx context.Context) {
	if a.chClient == nil {
		return
	}
	go func() {
		if a.store.Wait(ctx, storeRetry) {
			a.runSelfChecks(ctx)
		}
	}()
}

func (a *Agent) runSelfChecks(ctx context.Context) {
	// 契约自检: otel_traces / otel_logs 的枚举字符串、node-exporter 指标清单、节点的主机标识
	// 都由 Collector exporter 或上报方 SDK 决定，对不上时查询会静默返回空行。先查一次并
	// 每 10 分钟重跑 —— 被观测应用往往在 Agent 启动之后才开始上报，只查一次会错过。
	objects := a.contractWith
	objects.NodeAgentsSince = config.GlobalConfig.ClickHouse.NodeAgentsSince(time.Now())
	go checkquery.RunEnumContractChecks(ctx, a.chClient, objects, a.contractDelay, 10*time.Minute)
	if a.probeExport {
		go checkquery.RunProbeContractChecks(ctx, a.chClient, 10*time.Minute)
	}
	// 接入体检：每 10 分钟自查一次各服务报了哪些属性名、指标名，结果随快照带给主控
	if a.conformance != nil {
		go a.conformance.Run(ctx, apm.ConformanceInterval)
	}
}
