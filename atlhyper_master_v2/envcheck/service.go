package envcheck

import (
	"context"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

var log = logger.Module("EnvCheck")

// probeWait 向 Station 要探测结果最多等多久：等不到就写「没有读到」，不让整页等着
const probeWait = 5 * time.Second

// Sources 取事实的几处
type Sources struct {
	Store      Store
	Freshness  Freshness
	Probes     Probes // nil = 外部探测没有接上
	Dismissals Dismissals
	Machines   MachineCounter // nil = 不在 K8s 里的机器没有接上
}

// MachineCounter 一个集群下面不在 K8s 里的机器有几台、几台没有声音
type MachineCounter interface {
	CountForEnvironment(clusterID string) Machines
}

// Service 环境体检（满足 Checker）
type Service struct {
	src Sources
	now func() time.Time
}

// NewEnvironmentService now 为 nil 用 time.Now（测试换成固定时钟）
func NewEnvironmentService(src Sources, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{src: src, now: now}
}

var _ Checker = (*Service)(nil)

// facts 取一份事实；withProbes 为假时不向 Station 现查
func (s *Service) facts(ctx context.Context, a *agent.AgentInfo, withProbes bool) (Facts, error) {
	f := Facts{ClusterID: a.ClusterID, Online: a.Status == agent.StatusOnline}
	snap, err := s.src.Store.GetSnapshot(a.ClusterID)
	if err != nil {
		return f, err
	}
	f.Snapshot = snap
	if snap == nil {
		return f, nil
	}
	if s.src.Machines != nil {
		f.Machines = s.src.Machines.CountForEnvironment(a.ClusterID)
	}
	if f.Freshness, err = s.src.Freshness.GetSignalFreshness(ctx, a.ClusterID); err != nil {
		return f, err
	}
	if !withProbes || !f.Online || s.src.Probes == nil {
		return f, nil
	}
	ctx, cancel := context.WithTimeout(ctx, probeWait)
	defer cancel()
	hosts, err := s.src.Probes.ProbeStatuses(ctx, a.ClusterID)
	if err != nil {
		log.Warn("环境体检：探测结果没有读到", "cluster", a.ClusterID, "err", err)
		return f, nil
	}
	f.Hosts, f.HostsKnown = hosts, true
	return f, nil
}

func (s *Service) agentOf(clusterID string) (*agent.AgentInfo, error) {
	agents, err := s.src.Store.ListAgents()
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(agents, func(a agent.AgentInfo) bool { return a.ClusterID == clusterID }); i >= 0 {
		return &agents[i], nil
	}
	return nil, ErrNoCluster
}

// Check 见 Checker
func (s *Service) Check(ctx context.Context, clusterID string) (*model.EnvironmentCheck, error) {
	return s.CheckAs(ctx, clusterID, nil)
}

// CheckAs 与 Check 同一份判断，只是先用 view 把快照换一份：不该让看的人看到的对象拿掉之后再判，
// 点到的名字与各处的个数才都和「集群里没有它们」一样。view 为 nil 时就是 Check
func (s *Service) CheckAs(ctx context.Context, clusterID string, view func(*cluster.ClusterSnapshot) *cluster.ClusterSnapshot) (*model.EnvironmentCheck, error) {
	a, err := s.agentOf(clusterID)
	if err != nil {
		return nil, err
	}
	f, err := s.facts(ctx, a, true)
	if err != nil {
		return nil, err
	}
	if view != nil && f.Snapshot != nil {
		seen := view(f.Snapshot)
		f.Hosts = hostsStillServed(f.Hosts, f.Snapshot, seen)
		f.Snapshot = seen
	}
	out := Judge(f)
	return &out, nil
}

// hostsStillServed 去掉这样的域名：原来有后端，换过之后一个也不剩（它只转给被拿掉的那些服务）
func hostsStillServed(hosts []model.ProbeHostStatus, before, after *cluster.ClusterSnapshot) []model.ProbeHostStatus {
	backends := map[string]int{}
	for _, r := range after.EntryRoutes() {
		backends[r.Host] = len(r.Backends)
	}
	gone := map[string]bool{}
	for _, r := range before.EntryRoutes() {
		gone[r.Host] = len(r.Backends) > 0 && backends[r.Host] == 0
	}
	return slices.DeleteFunc(slices.Clone(hosts), func(h model.ProbeHostStatus) bool { return gone[h.Host] })
}

// Brief 见 Checker
func (s *Service) Brief(ctx context.Context, clusterID string, userID int64) (*model.EnvironmentBrief, error) {
	a, err := s.agentOf(clusterID)
	if err != nil {
		return nil, err
	}
	f, err := s.facts(ctx, a, false)
	if err != nil {
		return nil, err
	}
	check := Judge(f)
	out := &model.EnvironmentBrief{Reasons: reasonsOf(&check)}
	var dismissed []string
	if userID != 0 && len(check.Todo) > 0 {
		if dismissed, err = s.src.Dismissals.List(ctx, userID, clusterID); err != nil {
			return nil, err
		}
	}
	items := []string{}
	for _, it := range check.Todo {
		if !slices.Contains(dismissed, it.Key) {
			items = append(items, it.Key)
		}
	}
	// 断着的时候不提：先是连不上的事
	if len(items) > 0 && f.Online {
		out.Notice = &model.EnvironmentNotice{Items: items, CanDismiss: userID != 0}
	}
	return out, nil
}

// reasonsOf 三页为什么没有数据。有数据的（在「都正常」里）不给
func reasonsOf(check *model.EnvironmentCheck) map[string]model.EnvironmentReason {
	out := map[string]model.EnvironmentReason{}
	for page, key := range map[string]string{
		model.EnvironmentPageSLO: model.EnvironmentIngress, model.EnvironmentPageLogs: model.EnvironmentLogs, model.EnvironmentPageServices: model.EnvironmentTraces,
	} {
		if slices.ContainsFunc(check.Fine, func(r model.EnvironmentRow) bool { return r.Key == key }) {
			continue
		}
		for _, it := range slices.Concat(check.Todo, check.Attention) {
			if it.Key == key {
				out[page] = model.EnvironmentReason{Text: it.Why, Steps: it.How != nil}
			}
		}
		for _, r := range slices.Concat(check.Absent, check.Unknown) {
			if r.Key == key {
				out[page] = model.EnvironmentReason{Text: r.Text}
			}
		}
	}
	return out
}

// Clusters 见 Checker
func (s *Service) Clusters(ctx context.Context) ([]model.EnvironmentCluster, error) {
	agents, err := s.src.Store.ListAgents()
	if err != nil {
		return nil, err
	}
	out := make([]model.EnvironmentCluster, 0, len(agents))
	for i := range agents {
		f, err := s.facts(ctx, &agents[i], true)
		if err != nil {
			return nil, err
		}
		out = append(out, clusterRow(f))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClusterID < out[j].ClusterID })
	return out, nil
}

func clusterRow(f Facts) model.EnvironmentCluster {
	check := Judge(f)
	row := model.EnvironmentCluster{ClusterID: f.ClusterID, Todo: len(check.Todo), Attention: len(check.Attention)}
	switch {
	case f.Snapshot == nil:
		row.Text = say(model.EnvRowWaiting)
	case !f.Online:
		row.Text = say(model.EnvRowOffline)
	case row.Todo > 0 && row.Attention > 0:
		row.Text = say(model.EnvRowBoth, "todo", row.Todo, "attention", row.Attention)
	case row.Todo > 0:
		row.Text = say(model.EnvRowTodo, "todo", row.Todo)
	case row.Attention > 0:
		row.Text = say(model.EnvRowAttention, "attention", row.Attention)
	default:
		row.Text = say(model.EnvRowOK)
	}
	return row
}

// Dismiss 见 Checker
func (s *Service) Dismiss(ctx context.Context, userID int64, clusterID string, items []string) error {
	if len(items) == 0 || slices.ContainsFunc(items, func(i string) bool { return !slices.Contains(model.EnvironmentKeys(), i) }) {
		return ErrInvalidItems
	}
	if _, err := s.agentOf(clusterID); err != nil {
		return err
	}
	return s.src.Dismissals.Save(ctx, userID, clusterID, items, s.now())
}
