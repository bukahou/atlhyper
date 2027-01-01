package atlhyper_master_v2

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/model_v3/cluster"
)

// storePresence 指令服务要知道的集群现状，取自 DataHub：在不在线（不在线的不发指令）、最近的快照（判断要读的是不是自己的凭据）
type storePresence struct {
	store datahub.Store
}

func (p storePresence) IsClusterOnline(clusterID string) bool {
	status, err := p.store.GetAgentStatus(clusterID)
	return err == nil && status != nil && status.IsOnline()
}

func (p storePresence) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	return p.store.GetSnapshot(clusterID)
}

// retentionJob 一类只增不减的数据：保留多久、怎么删
type retentionJob struct {
	name  string
	keep  time.Duration // <= 0 表示不清理
	purge func(ctx context.Context, before time.Time) (int64, error)
}

// runRetention 启动时清理一次，之后每小时一次；ctx 结束即退出
func runRetention(ctx context.Context, jobs []retentionJob) {
	logRetentionPlan(jobs)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		purgeOnce(ctx, jobs, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// purgeOnce 每类按自己的保留期删一次；一类出错只记日志，不影响其他类
func purgeOnce(ctx context.Context, jobs []retentionJob, now time.Time) {
	for _, job := range jobs {
		if job.keep <= 0 {
			continue
		}
		deleted, err := job.purge(ctx, now.Add(-job.keep))
		switch {
		case err != nil:
			log.Warn("清理过期数据失败", "kind", job.name, "err", err)
		case deleted > 0:
			log.Info("已清理过期数据", "kind", job.name, "rows", deleted, "retention", job.keep.String())
		}
	}
}

// logRetentionPlan 启动时每类记一行保留期（看得出清理接上了、按多久删；没删到行时平常不写日志）
func logRetentionPlan(jobs []retentionJob) {
	for _, job := range jobs {
		if job.keep <= 0 {
			log.Info("过期数据不清理", "kind", job.name)
			continue
		}
		log.Info("过期数据清理已启动", "kind", job.name, "retention", job.keep.String(), "every", time.Hour.String())
	}
}
