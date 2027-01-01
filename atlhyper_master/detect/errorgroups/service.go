package errorgroups

import (
	"context"
	"fmt"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/command"
)

var log = logger.Module("ErrorGroups")

// 每次最多算几种（按次数从多到少）、库里一个集群最多读几种
const (
	maxListGroups   = 200
	maxStoredGroups = 5000
	detailSamples   = 5
	maxEpisodes     = 10
	maxLogLines     = 20
	// sampleLogWindow 样例请求前后多久的日志
	sampleLogWindow = 15 * time.Minute
)

// Service ErrorGroups 的实现；Start 之后每分钟刷新一次
type Service struct {
	repo      database.ErrorGroupRepository
	query     *agentQuery
	agents    AgentLister
	incidents IncidentReader    // nil = 一回开始时不记事件
	watchers  ConditionWatchers // nil = 不反查盯着这一种的条件开的事件
	snaps     SnapshotReader    // nil = 详情不列被终止的容器
	progress  IncidentProgress  // nil = 详情不带挂着的事件查到哪一步
	now       func() time.Time

	mu        sync.Mutex
	watermark map[string]time.Time  // 各集群已经刷新到的时刻（库里另存一份，重启后从库里接着刷）
	recent    map[string]*recentLog // 各集群最近一小时每次刷新的次数（告警条件数次数用，只在内存里）

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewErrorGroupService 创建错误合并服务
func NewErrorGroupService(repo database.ErrorGroupRepository, cmds CommandRunner, agents AgentLister, incidents IncidentReader, snaps SnapshotReader) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{repo: repo, agents: agents, incidents: incidents, snaps: snaps, now: time.Now, watermark: map[string]time.Time{}, recent: map[string]*recentLog{}, ctx: ctx, cancel: cancel}
	s.query = newAgentQuery(cmds)
	return s
}

func rulesFor(from, to time.Time) model.ErrorGroupRules {
	return model.ErrorGroupRules{
		FreshHours: model.ErrorFreshHours,
		QuietHours: model.ErrorQuietHours, RisingFactor: model.ErrorRisingFactor, BaselineDays: model.ErrorBaselineDays,
		RisingApplies: to.Sub(from) <= model.ErrorBaselineMaxWindow,
	}
}

func baselineDaysFor(r model.ErrorGroupRules) int {
	if !r.RisingApplies {
		return 0
	}
	return r.BaselineDays
}

// MarkKnown 标为已知
func (s *Service) MarkKnown(ctx context.Context, clusterID, fingerprint, actor string) error {
	if !model.ValidErrorFingerprint(fingerprint) {
		return model.ErrErrorGroupNotFound
	}
	ok, err := s.repo.SetKnown(ctx, clusterID, fingerprint, actor, s.now())
	if err != nil {
		return fmt.Errorf("标为已知: %w", err)
	}
	if !ok {
		// 分法加命名空间与环境之后还没再出现过的一种：页面上读的是旧指纹那一行，按新指纹还没记进库。先记进库（按旧指纹继承）再标
		if err := s.recordUnseen(ctx, clusterID, fingerprint); err != nil {
			return err
		}
		if ok, err = s.repo.SetKnown(ctx, clusterID, fingerprint, actor, s.now()); err != nil {
			return fmt.Errorf("标为已知: %w", err)
		}
		if !ok {
			return model.ErrErrorGroupNotFound
		}
	}
	return nil
}

// recordUnseen 按指纹在最近 7 天的分组里找到这一种并记进库（与每分钟刷新同样的写法，按旧指纹继承第一次出现与已知）；
// 找不到时返回 model.ErrErrorGroupNotFound。只查分组、样例、请求数三条（不要曲线与往日同时段）
func (s *Service) recordUnseen(ctx context.Context, clusterID, fp string) error {
	to := s.now().UTC().Truncate(time.Minute)
	res, err := s.query.errorGroups(ctx, clusterID, command.QueryTracesParams{
		TimeWindow: windowParams(to.Add(-command.MaxErrorGroupsWindow), to), Samples: 1, Limit: maxListGroups,
	}, pageCacheTTL)
	if err != nil {
		return err
	}
	for i := range res.Groups {
		g := &res.Groups[i]
		if Fingerprint(g.ErrorGroupKey) != fp {
			continue
		}
		if err := s.repo.UpsertGroup(ctx, groupRow(clusterID, res.Scheme, g)); err != nil {
			return fmt.Errorf("记下错误种类: %w", err)
		}
		return nil
	}
	return model.ErrErrorGroupNotFound
}

var _ ErrorGroups = (*Service)(nil)

// SetWatchers 接上告警条件：错误分组能反查「哪起事件在盯它」（条件过线晚于这一回开始时，回合里记不到那起事件）
func (s *Service) SetWatchers(w ConditionWatchers) { s.watchers = w }

// SetIncidentProgress 接上事件的调查进度（错误详情里挂着的那起事件查到哪一步）
func (s *Service) SetIncidentProgress(p IncidentProgress) { s.progress = p }
