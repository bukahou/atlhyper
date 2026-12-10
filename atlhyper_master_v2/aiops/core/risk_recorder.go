// atlhyper_master_v2/aiops/core/risk_recorder.go
// 集群风险分的历史：每个集群每分钟记一点，保留 7 天
package core

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

const (
	riskRecordTimeout = 10 * time.Second
	riskRetention     = 7 * 24 * time.Hour
	riskCleanupEvery  = 24 * time.Hour
)

// riskHistoryRecorder 把集群风险分异步写库。
//
// 风险分每份快照（10 秒）算一次，这里每分钟只取第一份：
//   - 同一集群这一分钟已经写成时不写
//   - 同一集群同时只有一个写在进行；写库慢时后来的直接跳过，不堆积
//   - 写失败不记分钟，下一份快照到来时自然重试
//   - 距上次清理满一天时，写完顺带删 7 天前的
type riskHistoryRecorder struct {
	ctx  context.Context
	repo database.AIOpsRiskHistoryRepository

	mu          sync.Mutex
	written     map[string]time.Time // clusterID → 上次写成的分钟
	inFlight    map[string]bool
	lastCleanup time.Time
	wg          sync.WaitGroup
}

func newRiskHistoryRecorder(ctx context.Context, repo database.AIOpsRiskHistoryRepository) *riskHistoryRecorder {
	return &riskHistoryRecorder{ctx: ctx, repo: repo, written: map[string]time.Time{}, inFlight: map[string]bool{}}
}

// Observe 记下这一刻的风险分；立即返回，不阻塞调用方
func (r *riskHistoryRecorder) Observe(clusterID string, score float64, at time.Time) {
	minute := at.UTC().Truncate(time.Minute)
	r.mu.Lock()
	if r.written[clusterID].Equal(minute) || r.inFlight[clusterID] {
		r.mu.Unlock()
		return
	}
	r.inFlight[clusterID] = true
	cleanup := minute.Sub(r.lastCleanup) >= riskCleanupEvery
	if cleanup {
		r.lastCleanup = minute
	}
	r.mu.Unlock()

	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		ctx, cancel := context.WithTimeout(r.ctx, riskRecordTimeout)
		defer cancel()
		err := r.repo.Record(ctx, clusterID, minute, score)
		r.mu.Lock()
		delete(r.inFlight, clusterID)
		if err == nil {
			r.written[clusterID] = minute
		}
		r.mu.Unlock()
		if err != nil {
			log.Error("记录集群风险分失败", "cluster", clusterID, "err", err)
			return
		}
		if cleanup {
			if n, err := r.repo.DeleteBefore(ctx, minute.Add(-riskRetention)); err != nil {
				log.Warn("清理风险分历史失败", "err", err)
			} else if n > 0 {
				log.Debug("清理风险分历史", "rows", n)
			}
		}
	}()
}

// wait 等待进行中的写入结束（退出与测试用）
func (r *riskHistoryRecorder) wait() {
	r.wg.Wait()
}
