package atlhyper_master

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/auth/accountmail"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/code/codelocate/live"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/services/profiles"
	"AtlHyper/model/cluster"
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

// retentionJobs 各样只增不减的数据留多久、怎么删
func retentionJobs(cfg *config.AppConfig, modules moduleParts) []retentionJob {
	return append(hourStatsRetention(modules.hourStats), []retentionJob{
		{name: "已结束（退出、作废、过期）的登录会话", keep: session.EndedRetention, purge: modules.db.AuthSessions.DeleteEndedBefore},
		{name: "给成员寄的信寄成没有", keep: accountmail.Retention, purge: modules.db.AccountMail.DeleteBefore},
		{name: "指令历史", keep: cfg.Database.CommandHistoryRetention, purge: modules.commands.PurgeHistoryBefore},
		{name: "审计记录", keep: cfg.Database.AuditRetention, purge: modules.db.Audit.DeleteBefore},
		{name: "已恢复的 AIOps 事件", keep: cfg.Database.AIOpsIncidentRetention, purge: modules.db.AIOpsIncident.DeleteResolvedBefore},
		// 挂在事件上的方案随事件删；不挂的（容量页、手动建的）按同一个保留期、从方案自己结束时算
		{name: "不挂在事件上的方案", keep: cfg.Database.AIOpsIncidentRetention, purge: modules.planner.PurgeDetachedBefore},
		{name: "AI 分析报告", keep: cfg.Database.AIReportRetention, purge: modules.db.AIReport.DeleteBefore},
		// AI 读到的内容档原文：到期只清内容、行保留（工具调用与结果要成对）
		{name: "AI 对话工具结果原文", keep: cfg.Database.AIToolResultRetention, purge: modules.db.AIMessage.ClearToolContentBefore},
		{name: "AI 调查步骤摘要", keep: cfg.Database.AIToolResultRetention, purge: modules.db.AIReport.ClearStepContentBefore},
		// 对话从最后一次提问算：还在用的对话不会因为建得早被删
		{name: "AI 对话", keep: cfg.Database.AIConversationRetention, purge: modules.db.AIConversation.DeleteInactiveBefore},
		{name: "变更记录", keep: record.Keep, purge: modules.db.ChangeEvents.DeleteBefore},
		{name: "剖析结果", keep: profiles.Retention, purge: modules.db.Profile.DeleteBefore},
		{name: "工作负载的版本历史", keep: live.HistoryRetention, purge: modules.db.CodeLocate.DeleteWorkloadRevisionsSeenBefore},
	}...)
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
