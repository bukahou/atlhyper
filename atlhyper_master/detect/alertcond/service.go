package alertcond

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("AlertCond")

// Service Conditions 的实现，也负责每 30 秒的判断（Start 之后）
type Service struct {
	repo    database.AlertConditionRepository
	sink    IncidentSink
	entries EntryVerdicts // nil = 不知道入口后面的服务怎么样
	snaps   SnapshotReader
	now     func() time.Time

	// states 条件 ID → 判断进度（每轮之后存进库，重启时读回）。只有判断的那个循环（与它开始之前的恢复）读写，不加锁：
	// 一轮里要读写库、等 Station，别处要看的在 shown 里
	states map[string]*condState
	shown  shownStates

	savedNone bool // 上一次存进库的是空的（都没有进度时不重复写）

	cmds       CommandRunner // 回放用的历史查询；nil = 回放不了
	cmdTimeout time.Duration
	probes     ProbeReader                 // 探测条件的读数与回放；nil = 探测条件没有数据
	errors     ErrorCounter                // 错误条件的读数与回放；nil = 错误条件没有数据
	briefs     ErrorGroupBriefReader       // 错误条件盯的是哪一种（服务、类型、操作）；nil = 只写指纹
	gate       DetectorGate                // 两项自带检测的开关；nil = 自带检测不开事件
	agents     AgentLister                 // 自带检测看哪些集群的路由
	machines   MachineSource               // 可选：不在 K8s 里的机器
	disks      DiskSource                  // 可选：各台节点与机器的盘
	middleware MiddlewareSource            // 可选：各套数据库、缓存
	hardware   HardwareSource              // 可选：各台节点与机器的盘、内存
	expected   aiops.ExpectedInterruptions // 计划内的中断；nil = 一律按正常故障

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	// retrySleep 启动恢复重试之间的等待；nil = 真等（测试换成不等的）
	retrySleep func(ctx context.Context, d time.Duration) error
	// newRound 一轮的时限；nil = tickTimeout（测试换成到点由自己定的）
	newRound func(parent context.Context) (context.Context, context.CancelFunc)
}

// NewConditionService 创建告警条件服务；Start 之后才判断
func NewConditionService(repo database.AlertConditionRepository, sink IncidentSink, snaps SnapshotReader) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	entries, _ := sink.(EntryVerdicts)
	return &Service{repo: repo, entries: entries, sink: sink, snaps: snaps, now: time.Now, states: map[string]*condState{}, ctx: ctx, cancel: cancel}
}

// List 见 Conditions
func (s *Service) List(ctx context.Context, clusterID string) (*model.ConditionList, error) {
	rows, err := s.repo.List(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读告警条件: %w", err)
	}
	views := s.newViews(ctx)
	out := &model.ConditionList{Conditions: make([]*model.AlertCondition, 0, len(rows)), Options: model.ConditionOptionsNow(),
		Services: serviceOptions(views.of(clusterID).snap)}
	for _, r := range rows {
		c, err := toModel(r)
		if err != nil {
			return nil, err
		}
		s.decorate(c, views)
		out.Conditions = append(out.Conditions, c)
	}
	return out, nil
}

// Create 见 Conditions
func (s *Service) Create(ctx context.Context, in model.ConditionInput, actor string) (*model.AlertCondition, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	n, err := s.repo.Count(ctx, in.ClusterID)
	if err != nil {
		return nil, err
	}
	if n >= model.MaxConditionsPerCluster {
		return nil, fmt.Errorf("%w：一个集群最多 %d 条", model.ErrConditionTooMany, model.MaxConditionsPerCluster)
	}
	id, err := newConditionID()
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	row, err := toRow(id, in, actor, now, now)
	if err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, row); err != nil {
		return nil, fmt.Errorf("写告警条件: %w", err)
	}
	return s.one(ctx, id)
}

// Update 见 Conditions：集群不能改；判断进度保留（改了线，下一轮按新线判）
func (s *Service) Update(ctx context.Context, id string, in model.ConditionInput) (*model.AlertCondition, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	old, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if old == nil {
		return nil, model.ErrConditionNotFound
	}
	if old.ClusterID != in.ClusterID {
		return nil, fmt.Errorf("%w：条件所属的集群不能改", model.ErrConditionInvalid)
	}
	row, err := toRow(id, in, old.CreatedBy, old.CreatedAt, s.now().UTC())
	if err != nil {
		return nil, err
	}
	found, err := s.repo.Update(ctx, row)
	if err != nil {
		return nil, fmt.Errorf("改告警条件: %w", err)
	}
	if !found {
		return nil, model.ErrConditionNotFound
	}
	return s.one(ctx, id)
}

// Delete 见 Conditions：它开立、还没关闭的事件下一轮起按「回到线内」处理
func (s *Service) Delete(ctx context.Context, id string) error {
	found, err := s.repo.Delete(ctx, id)
	if err != nil {
		return fmt.Errorf("删告警条件: %w", err)
	}
	if !found {
		return model.ErrConditionNotFound
	}
	return nil
}

// Name 见 Conditions
func (s *Service) Name(ctx context.Context, id string) (string, bool) {
	r, err := s.repo.Get(ctx, id)
	if err != nil || r == nil {
		return "", false
	}
	return r.Name, true
}

// ClusterOf 条件属于哪个集群
func (s *Service) ClusterOf(ctx context.Context, id string) (string, bool) {
	r, err := s.repo.Get(ctx, id)
	if err != nil || r == nil {
		return "", false
	}
	return r.ClusterID, true
}

func (s *Service) one(ctx context.Context, id string) (*model.AlertCondition, error) {
	r, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, model.ErrConditionNotFound
	}
	c, err := toModel(r)
	if err != nil {
		return nil, err
	}
	s.decorate(c, s.newViews(ctx))
	return c, nil
}

// decorate 补「现在」一列（启用的才算）与还没关闭的事件
func (s *Service) decorate(c *model.AlertCondition, views *readingViews) {
	if c.Enabled {
		if v := views.verdict(c); v.has {
			c.Current = &model.ConditionCurrent{Value: round2(v.worst.value), Unit: c.Threshold.Unit,
				Ratio: round2(model.ConditionRatio(c.Op, v.worst.value, c.Threshold.Value)), Breached: len(v.breached) > 0,
				Entity: v.worst.entityKey, Matched: v.matched}
		}
	}
	c.IncidentID = s.shown.incidentOf(c.ID)
	if key := model.ConditionOverlapDetector(c.Metric); key != "" && s.gate != nil {
		c.Overlap = &model.ConditionOverlap{Detector: key, Enabled: s.gate.Enabled(key)}
	}
	c.TargetError = s.targetError(views.ctx, c)
}

// targetError 盯的是一种错误时，库里记着的那一种（启用与停用的都给：停用的也要看得出盯的是什么、要不要改盯）；读不到时为 nil
func (s *Service) targetError(ctx context.Context, c *model.AlertCondition) *model.ConditionTargetError {
	if c.Target.Kind != model.ConditionTargetErrorGroup || s.briefs == nil {
		return nil
	}
	b, found, err := s.briefs.GroupBrief(ctx, c.ClusterID, c.Target.Name)
	if err != nil {
		log.Warn("读条件盯的错误种类失败", "condition", c.ID, "err", err)
		return nil
	}
	if !found {
		return nil
	}
	return model.TargetErrorOf(b)
}

func toRow(id string, in model.ConditionInput, createdBy string, createdAt, updatedAt time.Time) (*database.AlertCondition, error) {
	spec, _ := model.ConditionMetricOf(in.Metric) // Validate 已确认在允许名单里
	target, err := json.Marshal(in.Target)
	if err != nil {
		return nil, err
	}
	return &database.AlertCondition{ID: id, ClusterID: in.ClusterID, Name: in.Name, Source: in.Source, TargetJSON: string(target),
		Metric: in.Metric, Op: in.Op, Threshold: *in.Threshold, Unit: spec.Unit, ForSeconds: *in.ForSeconds, Severity: in.Severity,
		Enabled: *in.Enabled, CreatedBy: createdBy, CreatedAt: createdAt, UpdatedAt: updatedAt}, nil
}

func toModel(r *database.AlertCondition) (*model.AlertCondition, error) {
	c := &model.AlertCondition{ID: r.ID, ClusterID: r.ClusterID, Name: r.Name, Source: r.Source, Metric: r.Metric, Op: r.Op,
		Threshold: model.ConditionThreshold{Value: r.Threshold, Unit: r.Unit}, ForSeconds: r.ForSeconds, Severity: r.Severity,
		Enabled: r.Enabled, CreatedBy: r.CreatedBy, CreatedAt: stamp(r.CreatedAt), UpdatedAt: stamp(r.UpdatedAt)}
	if err := json.Unmarshal([]byte(r.TargetJSON), &c.Target); err != nil {
		return nil, fmt.Errorf("条件 %s 的对象: %w", r.ID, err)
	}
	return c, nil
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func round2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }

func newConditionID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "cond-" + hex.EncodeToString(b), nil
}

var (
	_ Conditions   = (*Service)(nil)
	_ IncidentSink = (aiops.Engine)(nil)
)
