// engine_lifecycle.go 启动、停止，与两个后台循环（定时落库、检查恢复）。

package core

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops/correlator"
)

// ==================== 生命周期 ====================

// Start 启动引擎
func (e *engine) Start(ctx context.Context) error {
	e.memoryKills.from = e.clockNow()
	// 1. 从数据库恢复基线状态
	if err := e.stateManager.LoadFromDB(ctx); err != nil {
		log.Warn("加载基线状态失败", "err", err)
	}

	e.memory.load(ctx)

	// 2. 从数据库恢复依赖图
	clusterIDs, err := e.graphRepo.ListClusterIDs(ctx)
	if err != nil {
		log.Warn("加载依赖图集群列表失败", "err", err)
	}
	for _, cid := range clusterIDs {
		data, err := e.graphRepo.Load(ctx, cid)
		if err != nil || data == nil {
			continue
		}
		graph, err := correlator.Deserialize(data)
		if err != nil {
			log.Warn("反序列化依赖图失败", "cluster", cid, "err", err)
			continue
		}
		e.corr.Update(cid, graph)
	}
	log.Info("依赖图恢复完成", "clusters", len(clusterIDs))

	// 3. 先把复发日志里停机前没写进库的复发补写进去，再从数据库恢复活跃事件到状态机：
	//    读不出来或补写不进时重试，仍不成启动失败（不带着空的、或少了复发的状态评估）
	if e.sm != nil {
		if err := e.restoreActiveIncidents(ctx); err != nil {
			return fmt.Errorf("从库里恢复进行中的事件失败: %w", err)
		}
	}

	// 4. 启动定期 flush + Recovery→Stable 检查 goroutine
	e.bgCtx, e.cancel = context.WithCancel(context.Background())
	e.graphSaver = newGraphSnapshotSaver(e.bgCtx, e.graphRepo)
	if e.riskRepo != nil {
		e.riskHistory = newRiskHistoryRecorder(e.bgCtx, e.riskRepo)
	}

	// 5. 恢复拓扑归并的有效关联（订阅者据此重建抑制）
	e.reloadLinks()
	// 6. 恢复同一时刻一起出问题的组（订阅者据此把一组的通知合成一条）
	e.reloadCoGroups()

	var loops context.Context
	loops, e.stopLoops = context.WithCancel(e.bgCtx)
	e.wg.Add(1)
	go e.flushLoop(loops)

	if e.sm != nil {
		e.wg.Add(1)
		go e.recoveryCheckLoop(loops)
	}

	log.Info("AIOps 引擎已启动", "flushInterval", e.flushInterval)
	return nil
}

// clockNow 这一轮检测的时刻
func (e *engine) clockNow() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

// finalFlushTimeout 停机前补写积压的事件写入最多等多久（存储仍卡住时不拖住停机）
const finalFlushTimeout = 10 * time.Second

// Stop 停止引擎（须在不再有快照进来之后）：定时循环正在做的那一轮、状态机在后台交的变化都做完，再取消写库的 ctx、补写积压
func (e *engine) Stop() error {
	if e.stopLoops != nil {
		e.stopLoops()
	}
	e.wg.Wait()
	if e.sm != nil {
		e.sm.Wait()
	}
	if e.cancel != nil {
		e.cancel()
	}
	if e.graphSaver != nil {
		e.graphSaver.wait()
	}
	if e.riskHistory != nil {
		e.riskHistory.wait()
	}

	// 退出前再真的试一次积压的事件写入（退避期内也试，限时）；仍写不进去的只能丢弃（队列只在内存里），逐步留痕。
	// 其中的复发留在复发日志里，下次启动时补写
	if e.incidentStore != nil {
		ctx, cancel := context.WithTimeout(context.Background(), finalFlushTimeout)
		left := e.incidentStore.FlushPendingBeforeExit(ctx)
		cancel()
		if len(left) > 0 {
			log.Error("退出时仍有事件写入未完成，已丢弃", "pending", len(left), "writes", left)
		}
	}

	e.memory.save(context.Background(), e.clockNow(), true)

	// 最终 flush
	if err := e.stateManager.FlushToDB(context.Background()); err != nil {
		log.Error("最终 flush 基线状态失败", "err", err)
		return err
	}

	log.Info("AIOps 引擎已停止")
	return nil
}

// flushLoop 定期将脏状态写入数据库；stop 结束时停下
func (e *engine) flushLoop(stop context.Context) {
	defer e.wg.Done()
	ticker := time.NewTicker(e.flushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-stop.Done():
			return
		case <-ticker.C:
			if err := e.stateManager.FlushToDB(e.bgCtx); err != nil {
				log.Error("定期 flush 基线状态失败", "err", err)
			}
			e.memory.save(e.bgCtx, e.clockNow(), false)
		}
	}
}

// staleAfter 主体这么久没有新的评估（Agent 一直没连上来）才按失联关掉它的事件。Agent 断一两个小时又回来是常事：关得早，回来时问题还在，
// 又当成新的开一遍、再通知一遍。Agent 失联本身另有通知，等的这段时间不会没人知道
const staleAfter = 24 * time.Hour

// recoveryCheckLoop 定期关闭观察期已满的事件，并把失联的主体按「失联」关闭；stop 结束时停下
func (e *engine) recoveryCheckLoop(stop context.Context) {
	defer e.wg.Done()
	ticker := time.NewTicker(10 * time.Minute) // 每 10 分钟检查一次
	defer ticker.Stop()

	for {
		select {
		case <-stop.Done():
			return
		case <-ticker.C:
			e.sm.CheckRecoveryToStable(e.bgCtx)
			e.sm.CleanupStaleEntries(e.bgCtx, staleAfter)
		}
	}
}
