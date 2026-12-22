package capacity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/agentquery"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

var log = logger.Module("Capacity")

// 结果的种类（capacity_results.kind）与整个集群那一行的键
const (
	kindForecast    = "forecast"
	kindRightsizing = "rightsizing"
	rightsizingKey  = "all"
)

const (
	// staleDays 对象这么多天没有新数据（PVC 删了、节点下了）就删掉它的预测
	staleDays = 7
	// dailySince 每次取最近 8 天每天的最大值（ClickHouse 只留 7 天，多一天把跨零点的那天取全）
	dailySince = 8 * 24 * time.Hour
	// manualReuse 手动重算时，同一集群经 Agent 取到的每天最大值在这段时间里重复用（限流：每个集群每分钟最多查一次 ClickHouse）
	manualReuse = time.Minute
)

// Config 运行参数
type Config struct {
	Params       model.CapacityParams
	RefreshEvery time.Duration // 多久算一次；0 = 6 小时
	StartDelay   time.Duration // 启动后多久算第一次（等 Agent 连上、快照到齐）；0 = 1 分钟
	CmdTimeout   time.Duration // 经 Agent 的一次查询的上限；0 = 60 秒
}

// Service Capacity 的实现，也负责定时计算
type Service struct {
	repo     database.CapacityResultRepository
	cmds     CommandRunner
	snaps    SnapshotReader
	clusters ClusterLister
	plans    PlanProposer
	cfg      Config
	now      func() time.Time
	// manual 手动重算一项时经 Agent 查询：短缓存 + 合并同时到达的相同查询
	manual *agentquery.Runner

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewCapacityService 创建容量服务；plans 为 nil 时不能生成方案
func NewCapacityService(repo database.CapacityResultRepository, cmds CommandRunner, snaps SnapshotReader, clusters ClusterLister, plans PlanProposer, cfg Config) *Service {
	if cfg.RefreshEvery <= 0 {
		cfg.RefreshEvery = 6 * time.Hour
	}
	if cfg.StartDelay <= 0 {
		cfg.StartDelay = time.Minute
	}
	if cfg.CmdTimeout <= 0 {
		cfg.CmdTimeout = 60 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{repo: repo, cmds: cmds, snaps: snaps, clusters: clusters, plans: plans, cfg: cfg, now: time.Now, ctx: ctx, cancel: cancel,
		manual: agentquery.NewAgentQueryRunner(cmds)}
}

// Start 启动后等一会儿算第一次，之后每 RefreshEvery 算一次
func (s *Service) Start() {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		wait := time.NewTimer(s.cfg.StartDelay)
		defer wait.Stop()
		select {
		case <-s.ctx.Done():
			return
		case <-wait.C:
		}
		s.refreshAll()
		t := time.NewTicker(s.cfg.RefreshEvery)
		defer t.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
				s.refreshAll()
			}
		}
	}()
	log.Info("容量计算已启动", "every", s.cfg.RefreshEvery.String())
}

// Stop 停止计算并等这一轮结束
func (s *Service) Stop() {
	s.cancel()
	s.wg.Wait()
}

func (s *Service) refreshAll() {
	agents, err := s.clusters.ListAgents()
	if err != nil {
		log.Warn("读集群列表失败，这一轮容量不算", "err", err)
		return
	}
	seen := map[string]bool{}
	for _, a := range agents {
		if a.ClusterID == "" || seen[a.ClusterID] {
			continue
		}
		seen[a.ClusterID] = true
		ctx, cancel := context.WithTimeout(s.ctx, 3*s.cfg.CmdTimeout)
		if err := s.Refresh(ctx, a.ClusterID); err != nil {
			log.Warn("容量计算失败", "cluster", a.ClusterID, "err", err)
		}
		cancel()
	}
}

// freshEntry 这一轮新取到的一个对象
type freshEntry struct {
	item   model.CapacityForecast
	points []model.CapacityPoint
}

// Refresh 算一个集群：每天的最大值并进历史 → 预测；实际用量 + 快照 → 申请的和实际用的。
// 取不到 Agent 的数据、或取到的被截断时，已有的历史照旧，不删任何预测（宁可旧，不丢）
func (s *Service) Refresh(ctx context.Context, clusterID string) error {
	now := s.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	snap, _ := s.snaps.GetSnapshot(clusterID)

	fresh := map[string]freshEntry{}
	var daily metrics.CapacityDaily
	dailyErr := s.query(ctx, clusterID, command.MetricsCapacityDaily, dailySince, &daily)
	if dailyErr != nil {
		log.Warn("取每天的最大用量失败，沿用已有的历史", "cluster", clusterID, "err", dailyErr)
	} else {
		if daily.Truncated {
			log.Warn("每天的最大用量到了 Agent 的行数上限，后面的节点 / PVC 这一轮没有新数据，也不删它们的预测", "cluster", clusterID, "nodes", len(daily.Nodes), "volumes", len(daily.Volumes))
		}
		collectDaily(fresh, &daily)
	}
	if e, ok := podSlotsToday(snap, today); ok {
		fresh[e.item.Key] = e
	}

	existing, err := s.repo.List(ctx, clusterID, kindForecast)
	if err != nil {
		return fmt.Errorf("读已有的预测: %w", err)
	}
	old := map[string]model.CapacityForecastDetail{}
	for _, r := range existing {
		var d model.CapacityForecastDetail
		if err := json.Unmarshal([]byte(r.ResultJSON), &d); err != nil {
			log.Warn("库里的预测解析失败，重新累积", "cluster", clusterID, "key", r.Key, "err", err)
			continue
		}
		old[r.Key] = d
	}

	keys := map[string]bool{}
	for k := range fresh {
		keys[k] = true
	}
	for k := range old {
		keys[k] = true
	}
	stale := today.AddDate(0, 0, -staleDays).Format(dayLayout)
	// 只有这一轮完整取到了每天的最大用量，「没有新数据」才说明对象真的不在了（取失败、被截断时没取到的不算）
	complete := dailyErr == nil && !daily.Truncated
	for key := range keys {
		f, hasFresh := fresh[key]
		prev, hasOld := old[key]
		item, history := s.merged(f, hasFresh, prev, today)
		if !hasFresh && complete && (len(history) == 0 || history[len(history)-1].Day < stale) {
			if err := s.repo.Delete(ctx, clusterID, kindForecast, key); err != nil {
				return fmt.Errorf("删过期的预测 %s: %w", key, err)
			}
			continue
		}
		if !hasOld && len(history) == 0 {
			continue
		}
		detail := forecastOf(item, history, today, s.cfg.Params, nil)
		detail.ComputedAt = now.Format(time.RFC3339)
		if err := s.save(ctx, clusterID, kindForecast, key, now, detail); err != nil {
			return err
		}
	}

	var usage []metrics.ContainerUsage
	if err := s.query(ctx, clusterID, command.MetricsCapacityUsage, time.Duration(s.cfg.Params.UsageWindowDays)*24*time.Hour, &usage); err != nil {
		log.Warn("取实际用量失败，「申请的和实际用的」沿用上一次的结果", "cluster", clusterID, "err", err)
		return nil
	}
	if snap == nil {
		return nil
	}
	rs := rightsize(indexWorkloads(snap), usage, s.cfg.Params, planable)
	rs.ComputedAt = now.Format(time.RFC3339)
	return s.save(ctx, clusterID, kindRightsizing, rightsizingKey, now, rightsizingRecord{CapacityRightsizing: rs, Version: rightsizingVersion})
}

// merged 一项预测的对象与历史：这一轮取到了新数就并进已有的历史（对象的容量、用量取新的），没取到只有已有的
func (s *Service) merged(f freshEntry, hasFresh bool, prev model.CapacityForecastDetail, today time.Time) (model.CapacityForecast, []model.CapacityPoint) {
	item := f.item
	if !hasFresh {
		item = prev.Item
	}
	return item, mergeHistory(prev.History, f.points, today, s.cfg.Params.HistoryDays)
}

// RefreshForecast 见 Capacity：只重算、改写这一项（别的项与「申请的和实际用的」不动，也不删任何项）。
// 集群申请量看快照；节点内存、节点系统盘、存储卷经 Agent 取每天的最大值 —— 同一集群 manualReuse 内的几次重算共用一次查询结果，
// 同时来的只发一条（挡住反复触发 ClickHouse 查询）；取不到时返回错误，已有的结果不动
func (s *Service) RefreshForecast(ctx context.Context, clusterID, key string) (*model.CapacityForecastDetail, error) {
	r, err := s.repo.Get(ctx, clusterID, kindForecast, key)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, model.ErrCapacityNotFound
	}
	var prev model.CapacityForecastDetail
	if err := json.Unmarshal([]byte(r.ResultJSON), &prev); err != nil {
		return nil, fmt.Errorf("解析预测 %s: %w", key, err)
	}
	now := s.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	f, hasFresh, err := s.freshOf(ctx, clusterID, prev.Item.Kind, key, today)
	if err != nil {
		return nil, err
	}
	item, history := s.merged(f, hasFresh, prev, today)
	detail := forecastOf(item, history, today, s.cfg.Params, nil)
	detail.ComputedAt = now.Format(time.RFC3339)
	if err := s.save(ctx, clusterID, kindForecast, key, now, detail); err != nil {
		return nil, err
	}
	snap, _ := s.snaps.GetSnapshot(clusterID)
	detail = s.withLive(detail, snap)
	return &detail, nil
}

// freshOf 手动重算一项要的新数；第二个返回值为假表示这次没有它的新数（对象不在了，或 Agent 的结果被截断）
func (s *Service) freshOf(ctx context.Context, clusterID, kind, key string, today time.Time) (freshEntry, bool, error) {
	if kind == model.CapacityKindPodSlots {
		snap, _ := s.snaps.GetSnapshot(clusterID)
		e, ok := podSlotsToday(snap, today)
		return e, ok, nil
	}
	var daily metrics.CapacityDaily
	params := command.QueryMetricsParams{SubAction: command.MetricsCapacityDaily, Since: dailySince.String()}
	if err := s.manual.RunInto(ctx, clusterID, command.ActionQueryMetrics, params, manualReuse, &daily); err != nil {
		return freshEntry{}, false, err
	}
	fresh := map[string]freshEntry{}
	collectDaily(fresh, &daily)
	f, ok := fresh[key]
	return f, ok, nil
}

// collectDaily 节点内存、节点系统盘与 PVC 的每天最大值 → 各自一项
func collectDaily(fresh map[string]freshEntry, daily *metrics.CapacityDaily) {
	for node, days := range primaryDiskDays(daily.Disks) {
		key := model.CapacityKindNodeDisk + ":" + node
		e := fresh[key]
		for _, d := range days {
			e.item = model.CapacityForecast{Key: key, Kind: model.CapacityKindNodeDisk, Subject: model.CapacitySubject{Name: node}, Mount: d.Mount,
				CapacityBytes: d.TotalBytes, UsedBytes: int64(d.MaxPct / 100 * float64(d.TotalBytes))}
			e.points = append(e.points, model.CapacityPoint{Day: d.Day, Value: round1(d.MaxPct)})
		}
		fresh[key] = e
	}
	for _, n := range daily.Nodes {
		key := model.CapacityKindNodeMemory + ":" + n.Node
		e := fresh[key]
		e.item = model.CapacityForecast{Key: key, Kind: model.CapacityKindNodeMemory, Subject: model.CapacitySubject{Name: n.Node},
			CapacityBytes: n.TotalBytes, UsedBytes: int64(n.MaxPct / 100 * float64(n.TotalBytes))}
		e.points = append(e.points, model.CapacityPoint{Day: n.Day, Value: round1(n.MaxPct)})
		fresh[key] = e
	}
	for _, v := range daily.Volumes {
		if v.CapacityBytes <= 0 {
			continue
		}
		key := model.CapacityKindVolume + ":" + v.Namespace + ":" + v.PVC
		e := fresh[key]
		e.item = model.CapacityForecast{Key: key, Kind: model.CapacityKindVolume, Subject: model.CapacitySubject{Namespace: v.Namespace, Name: v.PVC},
			CapacityBytes: v.CapacityBytes, UsedBytes: v.MaxUsedBytes}
		e.points = append(e.points, model.CapacityPoint{Day: v.Day, Value: round1(float64(v.MaxUsedBytes) / float64(v.CapacityBytes) * 100)})
		fresh[key] = e
	}
}

// primaryDiskDays 每个节点主磁盘（metrics.PrimaryDiskIndex：根分区，没有时取容量最大的已挂载分区，与节点表同一块）每天的最大值，
// 按日期排（最后一天在最后）。挑选看这段时间里出现过的全部分区
func primaryDiskDays(days []metrics.NodeDiskDay) map[string][]metrics.NodeDiskDay {
	byNode := map[string][]metrics.NodeDiskDay{}
	for _, d := range days {
		if d.Node != "" && d.Mount != "" && d.TotalBytes > 0 {
			byNode[d.Node] = append(byNode[d.Node], d)
		}
	}
	out := make(map[string][]metrics.NodeDiskDay, len(byNode))
	for node, rows := range byNode {
		largest := map[string]metrics.NodeDisk{}
		for _, d := range rows {
			if cur, ok := largest[d.Mount]; !ok || d.TotalBytes > cur.TotalBytes {
				largest[d.Mount] = metrics.NodeDisk{MountPoint: d.Mount, Device: d.Device, TotalBytes: d.TotalBytes}
			}
		}
		mounts := make([]string, 0, len(largest))
		for m := range largest {
			mounts = append(mounts, m)
		}
		slices.Sort(mounts)
		nm := metrics.NodeMetrics{}
		for _, m := range mounts {
			nm.Disks = append(nm.Disks, largest[m])
		}
		primary := nm.GetPrimaryDisk()
		if primary == nil {
			continue
		}
		picked := []metrics.NodeDiskDay{}
		for _, d := range rows {
			if d.Mount == primary.MountPoint {
				picked = append(picked, d)
			}
		}
		slices.SortStableFunc(picked, func(a, b metrics.NodeDiskDay) int { return strings.Compare(a.Day, b.Day) })
		out[node] = picked
	}
	return out
}

// podSlotsToday 集群按内存的申请量还能放多少：没结束的 Pod 申请的内存合计 ÷ 所有节点可分配的内存
func podSlotsToday(snap *cluster.ClusterSnapshot, today time.Time) (freshEntry, bool) {
	requested, allocatable, known := memoryRequested(snap)
	if !known || allocatable <= 0 {
		return freshEntry{}, false
	}
	key := model.CapacityKindPodSlots
	pct := round1(float64(requested) / float64(allocatable) * 100)
	return freshEntry{
		item:   model.CapacityForecast{Key: key, Kind: model.CapacityKindPodSlots, CapacityBytes: allocatable, UsedBytes: requested},
		points: []model.CapacityPoint{{Day: today.Format(dayLayout), Value: pct}},
	}, true
}

// memoryRequested 全部没结束的 Pod 申请的内存与各节点可分配的内存；有一项的写法认不出时合计不知道（known 为 false）
func memoryRequested(snap *cluster.ClusterSnapshot) (requested, allocatable int64, known bool) {
	if snap == nil {
		return 0, 0, true
	}
	known = true
	add := func(total *int64, quantity string) {
		v, ok := model_v3.ParseMemory(quantity)
		*total, known = *total+v, known && ok
	}
	for i := range snap.Nodes {
		add(&allocatable, snap.Nodes[i].Allocatable.Memory)
	}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.IsFinished() {
			continue
		}
		for _, c := range p.Containers {
			add(&requested, c.Requests["memory"])
		}
	}
	return requested, allocatable, known
}

// planable 方案目前能改的对象
func planable(kind string) bool { return slices.Contains(model.PlanTargetKinds, kind) }

func (s *Service) query(ctx context.Context, clusterID, sub string, since time.Duration, out any) error {
	params := command.QueryMetricsParams{SubAction: sub, Since: since.String()}
	if err := params.Validate(); err != nil {
		return err
	}
	res, err := s.cmds.ExecuteCommandSync(ctx, &model.CreateCommandRequest{ClusterID: clusterID, Action: command.ActionQueryMetrics,
		Source: command.SourceWeb, Params: params.ToParams()}, s.cfg.CmdTimeout)
	if err != nil {
		return err
	}
	if !res.Success {
		return fmt.Errorf("Agent 查询失败: %s", res.Error)
	}
	return json.Unmarshal([]byte(res.Output), out)
}

func (s *Service) save(ctx context.Context, clusterID, kind, key string, at time.Time, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("序列化 %s/%s: %w", kind, key, err)
	}
	if err := s.repo.Upsert(ctx, &database.CapacityResult{ClusterID: clusterID, Kind: kind, Key: key, ComputedAt: at, ResultJSON: string(b)}); err != nil {
		return fmt.Errorf("保存 %s/%s: %w", kind, key, err)
	}
	return nil
}

// ==================== 读 ====================

// Forecasts 见 Capacity
func (s *Service) Forecasts(ctx context.Context, clusterID string) (*model.CapacityForecastList, error) {
	rows, err := s.repo.List(ctx, clusterID, kindForecast)
	if err != nil {
		return nil, err
	}
	out := &model.CapacityForecastList{Items: []model.CapacityForecast{}, Params: s.cfg.Params,
		Summary: model.CapacitySummary{UnderRequested: model.CapacityUnderRequested{Items: []model.CapacityListedWorkload{}}}}
	var latest time.Time
	snap, _ := s.snaps.GetSnapshot(clusterID)
	for _, r := range rows {
		var d model.CapacityForecastDetail
		if err := json.Unmarshal([]byte(r.ResultJSON), &d); err != nil {
			return nil, fmt.Errorf("解析预测 %s: %w", r.Key, err)
		}
		d = s.withLive(d, snap)
		out.Items = append(out.Items, d.Item)
		out.DataDays = max(out.DataDays, d.Item.Days)
		if r.ComputedAt.After(latest) {
			latest = r.ComputedAt
		}
		if d.Item.Kind == model.CapacityKindPodSlots {
			pct := d.Item.NowPct
			out.Summary.RequestedPct = &pct
			out.Summary.RequestedBytes, out.Summary.AllocatableBytes = d.Item.UsedBytes, d.Item.CapacityBytes
		}
	}
	sortForecasts(out.Items)
	out.Summary.First = model.FirstToRunOut(out.Items)
	if !latest.IsZero() {
		out.ComputedAt = latest.UTC().Format(time.RFC3339)
	}

	rs, err := s.loadRightsizingRecord(ctx, clusterID) // 合计是上一次计算的读数，与表里的判断同一次；建议失效不影响它
	if err != nil {
		return nil, err
	}
	// 列出的都是有实际用量、判过的（合适的与数据不够的不列）
	out.Summary.Compared = rs.Rest.Fine + len(rs.Items)
	var under []model.CapacityWorkload
	for _, it := range rs.Items {
		if sg := it.Suggestion; sg != nil && sg.Code == model.SuggestLowerRequest && sg.Resource == resourceMemory {
			out.Summary.OverRequested.Bytes += int64(sg.Savings)
			out.Summary.OverRequested.Services++
		}
		if it.Verdict == model.RightsizeTight || it.Verdict == model.RightsizeUnder {
			under = append(under, it.Workload)
		}
	}
	out.Summary.UnderRequested.Count = len(under)
	out.Summary.UnderRequested.Items = model.ListedWorkloads(under)[:min(underNamed, len(under))]
	return out, nil
}

// underNamed 「申请不够的」点名几个（最要紧的在前）；其余看 rightsizing 表
const underNamed = 2

// ForecastDetail 见 Capacity
func (s *Service) ForecastDetail(ctx context.Context, clusterID, key string) (*model.CapacityForecastDetail, error) {
	r, err := s.repo.Get(ctx, clusterID, kindForecast, key)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, model.ErrCapacityNotFound
	}
	var d model.CapacityForecastDetail
	if err := json.Unmarshal([]byte(r.ResultJSON), &d); err != nil {
		return nil, fmt.Errorf("解析预测 %s: %w", key, err)
	}
	snap, _ := s.snaps.GetSnapshot(clusterID)
	d = s.withLive(d, snap)
	return &d, nil
}

// withLive 读的时候按存下的每天最大值与现在的实时读数现算一遍（「现在」、跳变、多久用满、往后推的曲线），
// 不停在上次重算的值；每天的最大值仍是定时重算时取的，上次算的时刻照旧
func (s *Service) withLive(d model.CapacityForecastDetail, snap *cluster.ClusterSnapshot) model.CapacityForecastDetail {
	now := s.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	out := forecastOf(d.Item, d.History, today, s.cfg.Params, liveOf(snap, d.Item))
	out.ComputedAt = d.ComputedAt
	return out
}

// liveOf 一项的实时读数：节点的内存与系统盘取指标快照里同一个节点（系统盘按同一个挂载点，与节点页同一块），
// 存储卷取 kubelet 统计（VolumesNow），集群申请量取 K8s 快照。没有快照、这一节没采到、对象不在、有一项数量认不出时为 nil
func liveOf(snap *cluster.ClusterSnapshot, item model.CapacityForecast) *liveReading {
	if snap == nil {
		return nil
	}
	if item.Kind == model.CapacityKindPodSlots {
		requested, allocatable, known := memoryRequested(snap)
		if !known || allocatable <= 0 {
			return nil
		}
		return &liveReading{pct: float64(requested) / float64(allocatable) * 100, usedBytes: requested, capacityBytes: allocatable}
	}
	if snap.OTel == nil {
		return nil
	}
	switch item.Kind {
	case model.CapacityKindVolume:
		for _, v := range snap.OTel.VolumesNow {
			if v.Namespace == item.Subject.Namespace && v.PVC == item.Subject.Name && v.CapacityBytes > 0 {
				return &liveReading{pct: float64(v.UsedBytes) / float64(v.CapacityBytes) * 100, usedBytes: v.UsedBytes, capacityBytes: v.CapacityBytes}
			}
		}
	case model.CapacityKindNodeMemory, model.CapacityKindNodeDisk:
		for i := range snap.OTel.MetricsNodes {
			nm := &snap.OTel.MetricsNodes[i]
			if nm.NodeName != item.Subject.Name {
				continue
			}
			if item.Kind == model.CapacityKindNodeMemory {
				if slices.Contains(nm.Unavailable, metrics.SectionMemory) || nm.Memory.TotalBytes <= 0 {
					return nil
				}
				return &liveReading{pct: nm.Memory.UsagePct, usedBytes: nm.Memory.TotalBytes - nm.Memory.AvailableBytes, capacityBytes: nm.Memory.TotalBytes}
			}
			if slices.Contains(nm.Unavailable, metrics.SectionDisks) {
				return nil
			}
			for _, disk := range nm.Disks {
				if disk.MountPoint == item.Mount && disk.TotalBytes > 0 {
					return &liveReading{pct: disk.UsagePct, usedBytes: disk.TotalBytes - disk.AvailBytes, capacityBytes: disk.TotalBytes}
				}
			}
		}
	}
	return nil
}

// Rightsizing 见 Capacity（从容量页生成的方案现取，状态随时在变）
func (s *Service) Rightsizing(ctx context.Context, clusterID string) (*model.CapacityRightsizing, error) {
	rs, err := s.loadRightsizing(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if s.plans != nil {
		listing, err := s.plans.ListSourcePlans(ctx, clusterID, model.PlanSourceCapacity, model.CapacityPlansShown)
		if err != nil {
			return nil, fmt.Errorf("读方案: %w", err)
		}
		for _, p := range listing.Plans {
			rs.Plans = append(rs.Plans, *p)
		}
		// 某一项有没有没结束的方案：与 ProposeChange 去重同一判法（过了期限、对象已重建的不算，再提会另建）
		open, err := s.plans.OpenByTarget(ctx, clusterID, model.PlanSourceCapacity)
		if err != nil {
			return nil, fmt.Errorf("读没结束的方案: %w", err)
		}
		for i := range rs.Items {
			if rs.Items[i].Suggestion != nil {
				rs.Items[i].OpenPlanID = open[changeOf(rs.Items[i]).EntityKey()]
				rs.Items[i].PlanOpen = rs.Items[i].OpenPlanID != ""
			}
		}
	}
	return rs, nil
}

// loadRightsizing 还没算过时是空的结果（参数照给）；缓存的建议失效时给出原因（见 suggestionsUnavailable），
// 并且各项不给建议、不能生成方案（页面、证据、生成方案都经这里）。概览的「多申请的」合计按存下的建议算（loadRightsizingRecord）
func (s *Service) loadRightsizing(ctx context.Context, clusterID string) (*model.CapacityRightsizing, error) {
	out, err := s.loadRightsizingRecord(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if out.SuggestionsUnavailable != nil {
		for i := range out.Items {
			out.Items[i].Suggestion, out.Items[i].Planable = nil, false
		}
	}
	return out, nil
}

// loadRightsizingRecord 库里存的结果，建议照旧留着；失效时只给原因
func (s *Service) loadRightsizingRecord(ctx context.Context, clusterID string) (*model.CapacityRightsizing, error) {
	r, err := s.repo.Get(ctx, clusterID, kindRightsizing, rightsizingKey)
	if err != nil {
		return nil, err
	}
	out := &model.CapacityRightsizing{Items: []model.RightsizingItem{}, Plans: []model.ActionPlan{}}
	if r != nil {
		rec := rightsizingRecord{CapacityRightsizing: *out}
		if err := json.Unmarshal([]byte(r.ResultJSON), &rec); err != nil {
			return nil, fmt.Errorf("解析申请与实际: %w", err)
		}
		out = &rec.CapacityRightsizing
		out.SuggestionsUnavailable = s.suggestionsUnavailable(r, &rec)
		out.Plans = []model.ActionPlan{}
	}
	out.Params = s.cfg.Params
	return out, nil
}

// ProposePlan 见 Capacity
func (s *Service) ProposePlan(ctx context.Context, clusterID string, w model.CapacityWorkload, actor string) (*model.ActionPlan, error) {
	if s.plans == nil {
		return nil, errors.New("方案服务没有接上")
	}
	rs, err := s.loadRightsizing(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	for _, it := range rs.Items {
		if !strings.EqualFold(it.Workload.Kind, w.Kind) || it.Workload.Namespace != w.Namespace || it.Workload.Name != w.Name {
			continue
		}
		if rs.SuggestionsUnavailable != nil {
			return nil, model.ErrCapacityStale
		}
		if it.Suggestion == nil {
			if it.LowerHeld != nil {
				return nil, model.ErrCapacityLowerUnproven // 只有估算：证明不了中间一直有读数
			}
			return nil, model.ErrCapacityNotFound
		}
		if !planable(it.Workload.Kind) {
			return nil, model.ErrCapacityNotPlanable
		}
		snap, err := s.snaps.GetSnapshot(clusterID)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", model.ErrCapacityNoSnapshot, err)
		}
		if err := checkAgainstSnapshot(snap, it); err != nil {
			return nil, err
		}
		return s.plans.ProposeChange(ctx, clusterID, model.PlanSourceCapacity, changeOf(it), actor)
	}
	return nil, model.ErrCapacityNotFound
}

// changeOf 建议 → 方案的改动：调上限写 limits，其余写 requests（只写要改的那一项）
func changeOf(it model.RightsizingItem) model.PlanChange {
	sg := it.Suggestion
	c := model.PlanChange{Kind: model.ChangeSetResources, Container: sg.Container,
		Target: model.PlanTarget{Kind: it.Workload.Kind, Namespace: it.Workload.Namespace, Name: it.Workload.Name}}
	q := map[string]string{sg.Resource: kubeQuantity(sg.Resource, sg.To)}
	if sg.Code == model.SuggestRaiseLimit {
		c.Limits = q
	} else {
		c.Requests = q
	}
	return c
}

var _ Capacity = (*Service)(nil)
