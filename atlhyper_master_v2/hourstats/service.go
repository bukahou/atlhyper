package hourstats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"AtlHyper/atlhyper_master_v2/agentquery"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// unsupportedFor 旧版 Agent 不认按小时的查询：这么久之内不再问它（升级后自己会认出来）
const unsupportedFor = 10 * time.Minute

// Service 按整点小时的统计：回答长时间范围的查询，后台把已经过去的小时备好
type Service struct {
	cmds   CommandRunner
	agents AgentLister
	repo   database.HourStatsRepository
	now    func() time.Time
	// live 现查没存下的那几段；一页同时来的几个查询要同一段时只查一次
	live *agentquery.Runner
	// asking 正在等 Agent 的查询有几条：后台备数据时让着它们
	asking atomic.Int32

	mu    sync.Mutex
	index map[string]map[string]map[int64]stored // 集群 → 哪一份 → 整点 → 存着的
	// unsupported 哪个集群的 Agent 不认哪一组按小时的查询，到什么时候再问
	unsupported map[asker]time.Time

	fill filler
}

// stored 一份存着的统计是哪一版取法、照多少行算的
type stored struct {
	scheme     int
	sourceRows int64
}

// NewHourStatsService 创建按整点小时的统计；cmds 是真正下发指令的那一层
func NewHourStatsService(repo database.HourStatsRepository, cmds CommandRunner, agents AgentLister) *Service {
	s := &Service{cmds: cmds, agents: agents, repo: repo, now: time.Now, index: map[string]map[string]map[int64]stored{}, unsupported: map[asker]time.Time{}}
	s.live = agentquery.NewAgentQueryRunner(counted{s})
	s.fill = newFiller()
	return s
}

// counted 真的向 Agent 发的查询，计进 asking
type counted struct{ s *Service }

func (c counted) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error) {
	c.s.asking.Add(1)
	defer c.s.asking.Add(-1)
	return c.s.cmds.ExecuteCommandSync(ctx, req, timeout)
}

// ExecuteCommandSync 能由存下的小时合出来的由它们合，其余原样下发
func (s *Service) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error) {
	if res, err, ok := s.fromHours(ctx, req, timeout); ok {
		return res, err
	}
	if res, err, ok := s.errorGroups(ctx, req, timeout); ok {
		return res, err
	}
	return counted{s}.ExecuteCommandSync(ctx, req, timeout)
}

// fromHours 由各小时合出这次查询的结果；ok 为假时要整段现查
func (s *Service) fromHours(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error, bool) {
	started := s.now()
	q := questionOf(req, started)
	if q == nil {
		return nil, nil, false
	}
	h, err := s.gather(ctx, req, timeout, q)
	if errors.Is(err, errUseDirect) {
		return nil, nil, false
	}
	if err != nil {
		return nil, err, true
	}
	out, err := q.answer(h)
	if err == nil {
		var raw []byte
		if raw, err = json.Marshal(out); err == nil {
			return &command.Result{CommandID: req.CommandID, Success: true, Output: string(raw), ExecutedAt: started, ExecTime: s.now().Sub(started)}, nil, true
		}
	}
	log.Warn("各小时的统计合不起来，改为整段现查", "cluster", req.ClusterID, "query", command.QueryName(req.Action, req.Params), "err", err)
	return nil, nil, false
}

// load 读回各集群存着哪些小时（不读内容）
func (s *Service) load(ctx context.Context) error {
	keys, err := s.repo.Keys(ctx)
	if err != nil {
		return fmt.Errorf("读按小时的统计存着哪些: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range keys {
		s.remember(k)
	}
	return nil
}

// remember 记下存着的一行（调用方持有 s.mu）
func (s *Service) remember(k database.HourStatsKey) {
	parts := s.index[k.ClusterID]
	if parts == nil {
		parts = map[string]map[int64]stored{}
		s.index[k.ClusterID] = parts
	}
	if parts[k.Part] == nil {
		parts[k.Part] = map[int64]stored{}
	}
	parts[k.Part][k.Hour.Unix()] = stored{k.Scheme, k.SourceRows}
}

// lookup 一个集群的一份、一个整点存着没有；旧取法的不算：ClickHouse 里还有的会重新算，过期了的不拿来合
func (s *Service) lookup(clusterID, part string, hour int64) (stored, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.index[clusterID][part][hour]
	return st, ok && st.scheme == schemeOf(part)
}

func (s *Service) has(clusterID string, parts []string) func(hour int64) bool {
	return func(hour int64) bool {
		for _, p := range parts {
			if _, ok := s.lookup(clusterID, p, hour); !ok {
				return false
			}
		}
		return true
	}
}

// save 存下几行并记进目录
func (s *Service) save(ctx context.Context, rows []database.HourStatsRow) error {
	if len(rows) == 0 {
		return nil
	}
	if err := s.repo.Save(ctx, rows); err != nil {
		return fmt.Errorf("存按小时的统计: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rows {
		s.remember(r.HourStatsKey)
	}
	return nil
}

// DeleteBefore 删掉早于 before 的小时（定期清理用）
func (s *Service) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	n, err := s.repo.DeleteBefore(ctx, before)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, parts := range s.index {
		for _, hours := range parts {
			for h := range hours {
				if h < before.Unix() {
					delete(hours, h)
				}
			}
		}
	}
	return n, nil
}

// asker 向哪个集群问哪一组
type asker struct{ clusterID, group string }

// supports 这个集群的 Agent 认不认这一组按小时的查询（没问过的当认得）
func (s *Service) supports(clusterID, group string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.now().Before(s.unsupported[asker{clusterID, group}])
}

func (s *Service) markUnsupported(clusterID, group string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	who := asker{clusterID, group}
	if s.now().Before(s.unsupported[who]) {
		return
	}
	if s.unsupported[who].IsZero() {
		log.Info("Station 或 v3 的 Agent 不认这一组按小时的统计（多半版本较旧）", "cluster", clusterID, "what", group, "effect", unsupportedMeans[group])
	}
	s.unsupported[who] = s.now().Add(unsupportedFor)
}
