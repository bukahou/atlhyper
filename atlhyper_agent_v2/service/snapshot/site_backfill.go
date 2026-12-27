package snapshot

import (
	"context"
	"time"

	"AtlHyper/atlhyper_agent_v2/concentrator"
	"AtlHyper/atlhyper_agent_v2/repository"
)

// siteBackfillTimeout 补全站曲线的那一次查询最多等多久
const siteBackfillTimeout = 30 * time.Second

// siteBackfill 全站时序（总览的请求量、错误率、P95 曲线）只在本进程内存里，重启就没了；要的数 ClickHouse 里都有，启动后补一次
type siteBackfill struct {
	repo    repository.SiteHistoryRepository
	started bool // 只补一次：查不到就算了，曲线从现在长起
}

// WithSiteHistory 启动后把重启之前那一小时的全站曲线补回来
func WithSiteHistory(repo repository.SiteHistoryRepository) SnapshotOption {
	return func(s *snapshotService) { s.site.repo = repo }
}

// backfillSite 第一次查到入口数据之后调用（这时 ClickHouse 一定起来了）；在后台查，不挡住快照
func (s *snapshotService) backfillSite(ctx context.Context, now time.Time) {
	if s.site.repo == nil || s.site.started {
		return
	}
	s.site.started = true
	go func() {
		ctx, cancel := context.WithTimeout(ctx, siteBackfillTimeout)
		defer cancel()
		points, err := s.site.repo.SiteHistory(ctx, now, concentrator.SiteMinutes)
		if err != nil {
			log.Warn("启动之前的全站曲线没补上，从现在长起", "err", err)
			return
		}
		s.conc.BackfillSite(points)
		log.Info("启动之前的全站曲线补上了", "minutes", len(points))
	}()
}
