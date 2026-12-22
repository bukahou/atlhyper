// snapshot_loop.go 快照采集与推送的循环，与 OTel 数据的刷新循环。

package scheduler

import (
	"context"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
)

// =============================================================================
// 快照采集循环
// =============================================================================

// runSnapshotLoop 快照采集循环
//
// 工作流程:
//  1. 启动时立即采集一次
//  2. 之后每隔 SnapshotInterval 采集一次
//  3. 采集失败只记录日志，不中断循环
func (s *Scheduler) runSnapshotLoop() {
	defer s.wg.Done()

	ticker := time.NewTicker(s.config.SnapshotInterval)
	defer ticker.Stop()

	// 立即执行一次
	s.collectAndPushSnapshot()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.collectAndPushSnapshot()
		}
	}
}

// runOTelLoop OTel 概览刷新循环：与快照循环同节奏，ctx 随调度器取消
func (s *Scheduler) runOTelLoop() {
	defer s.wg.Done()

	ticker := time.NewTicker(s.config.SnapshotInterval)
	defer ticker.Stop()

	s.snapshotSvc.RefreshOTel(s.ctx)
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.snapshotSvc.RefreshOTel(s.ctx)
		}
	}
}

// collectAndPushSnapshot 采集并推送快照
//
// Collect 和 Push 使用独立 ctx，互不干扰：
//   - Collect ctx 超时只影响采集本身
//   - Push ctx 拥有全新的超时预算，即使 Collect 耗时较长也能正常发送
func (s *Scheduler) collectAndPushSnapshot() {
	defer func() { s.lastLoopDone.Store(time.Now().UnixNano()) }()

	// 采集快照（独立超时）
	collectCtx, cancelCollect := context.WithTimeout(s.ctx, s.config.SnapshotTimeout)
	snapshot, err := s.snapshotSvc.Collect(collectCtx)
	cancelCollect()
	if err != nil {
		log.Error("采集快照失败", "err", err)
		return
	}

	// 推送到 Master（独立超时，不受 Collect 耗时影响）
	pushCtx, cancelPush := context.WithTimeout(s.ctx, s.config.SnapshotPushTimeout)
	defer cancelPush()
	if err := s.masterGw.PushSnapshot(pushCtx, snapshot); err != nil {
		if !gateway.IsProtocolRejection(err) { // 协议版本被拒由网关统一记、统一暂停
			log.Error(masterFailureMessage("推送快照失败", err), "err", err)
		}
		return
	}
	s.lastPushOK.Store(time.Now().UnixNano())

	// 检测资源数量变化
	podCount := len(snapshot.Pods)
	nodeCount := len(snapshot.Nodes)
	deploymentCount := len(snapshot.Deployments)

	if podCount != s.lastPodCount || nodeCount != s.lastNodeCount || deploymentCount != s.lastDeploymentCount {
		// 资源数量变化，输出 INFO 日志
		log.Info("快照已推送（资源变化）",
			"pods", podCount,
			"nodes", nodeCount,
			"deployments", deploymentCount,
		)
		s.lastPodCount = podCount
		s.lastNodeCount = nodeCount
		s.lastDeploymentCount = deploymentCount
	} else {
		// 无变化，输出 DEBUG 日志
		log.Debug("快照已推送",
			"pods", podCount,
			"nodes", nodeCount,
			"deployments", deploymentCount,
		)
	}
}
