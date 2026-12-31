package snapshot

import (
	"context"
	"fmt"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/concentrator"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// 每分钟的曲线（总览的请求量、错误率、P95，各节点的 CPU、内存等）只在本进程内存里，重启就没了；要的数 ClickHouse 里都有，启动后补一次

// backfillTimeout 补曲线的一次查询（全站一次，每台节点一次）最多等多久
const backfillTimeout = 30 * time.Second

// curveBackfill 补曲线要的。各种只补一次：查不到就算了，曲线从现在长起
type curveBackfill struct {
	site        repository.SiteHistoryRepository
	nodes       repository.NodeHistoryRepository
	siteStarted bool
	nodeStarted bool
	one         sync.Mutex // 几种一样一样补：刚启动时 ClickHouse 正忙着
}

// WithSiteHistory 启动后把重启之前那一小时的全站曲线补回来
func WithSiteHistory(repo repository.SiteHistoryRepository) SnapshotOption {
	return func(s *snapshotService) { s.curves.site = repo }
}

// WithNodeHistory 启动后把重启之前那一小时的各节点曲线补回来
func WithNodeHistory(repo repository.NodeHistoryRepository) SnapshotOption {
	return func(s *snapshotService) { s.curves.nodes = repo }
}

// backfillSite 第一次查到入口数据之后调用（这时 ClickHouse 一定起来了）；在后台查，不挡住快照
func (s *snapshotService) backfillSite(ctx context.Context, now time.Time) {
	if s.curves.site == nil || s.curves.siteStarted {
		return
	}
	s.curves.siteStarted = true
	go func() {
		s.curves.one.Lock()
		defer s.curves.one.Unlock()
		ctx, cancel := context.WithTimeout(ctx, backfillTimeout)
		defer cancel()
		points, err := s.curves.site.SiteHistory(ctx, now, concentrator.KeptMinutes)
		if err != nil {
			log.Warn("启动之前的全站曲线没补上，从现在长起", "err", err)
			return
		}
		s.conc.BackfillSite(points)
		log.Info("启动之前的全站曲线补上了", "minutes", len(points))
	}()
}

// backfillNodes 第一次查到节点指标之后调用；在后台一台一台查，一台没补上不影响别的
func (s *snapshotService) backfillNodes(ctx context.Context, live []metrics.NodeMetrics) {
	if s.curves.nodes == nil || s.curves.nodeStarted {
		return
	}
	s.curves.nodeStarted = true
	go func() {
		s.curves.one.Lock()
		defer s.curves.one.Unlock()
		for i := range live {
			points, err := s.nodeHistory(ctx, &live[i])
			if err != nil {
				log.Warn("这台节点启动之前的曲线没补上，从现在长起", "node", live[i].NodeName, "err", err)
				continue
			}
			s.conc.BackfillNode(live[i].NodeName, points)
			log.Info("这台节点启动之前的曲线补上了", "node", live[i].NodeName, "minutes", len(points))
		}
	}()
}

// nodeHistory 一台节点最近一小时，每分钟一个点。有一样这一分钟没有数时不给这个点；
// 有一样整段都没有、现在却量得到的，是没查成：整台不补，不拿 0 充数
func (s *snapshotService) nodeHistory(ctx context.Context, live *metrics.NodeMetrics) ([]cluster.NodeMetricsPoint, error) {
	ctx, cancel := context.WithTimeout(ctx, backfillTimeout)
	defer cancel()
	at := time.Now()
	history, err := s.curves.nodes.GetNodeMetricsHistory(ctx, live.NodeName, at.Add(-concentrator.KeptMinutes*time.Minute), at)
	if err != nil {
		return nil, err
	}
	now := concentrator.NodePoint(live, time.Time{})
	byMinute, kinds := map[time.Time]*cluster.NodeMetricsPoint{}, 0
	seen := map[time.Time]int{}
	for _, one := range []struct {
		key  string
		into func(*cluster.NodeMetricsPoint) *float64
	}{
		{"cpu", func(p *cluster.NodeMetricsPoint) *float64 { return &p.CPUPct }},
		{"cpuUser", func(p *cluster.NodeMetricsPoint) *float64 { return &p.UserPct }},
		{"cpuSystem", func(p *cluster.NodeMetricsPoint) *float64 { return &p.SystemPct }},
		{"cpuIOWait", func(p *cluster.NodeMetricsPoint) *float64 { return &p.IOWaitPct }},
		{"memory", func(p *cluster.NodeMetricsPoint) *float64 { return &p.MemPct }},
		{"disk", func(p *cluster.NodeMetricsPoint) *float64 { return &p.DiskPct }},
		{"temp", func(p *cluster.NodeMetricsPoint) *float64 { return &p.CPUTempC }},
		{"memPressure", func(p *cluster.NodeMetricsPoint) *float64 { return &p.MemSomePct }},
		{"diskRead", func(p *cluster.NodeMetricsPoint) *float64 { return &p.DiskReadBps }},
		{"diskWrite", func(p *cluster.NodeMetricsPoint) *float64 { return &p.DiskWriteBps }},
		{"netRx", func(p *cluster.NodeMetricsPoint) *float64 { return &p.NetRxBps }},
		{"netTx", func(p *cluster.NodeMetricsPoint) *float64 { return &p.NetTxBps }},
	} {
		if len(history[one.key]) == 0 {
			if *one.into(&now) > 0 {
				return nil, fmt.Errorf("%s 没有查到", one.key)
			}
			continue
		}
		kinds++
		for _, h := range history[one.key] {
			minute := h.Timestamp.UTC().Truncate(time.Minute)
			if byMinute[minute] == nil {
				byMinute[minute] = &cluster.NodeMetricsPoint{Timestamp: minute}
			}
			*one.into(byMinute[minute]) = h.Value
			seen[minute]++
		}
	}
	points := make([]cluster.NodeMetricsPoint, 0, len(byMinute))
	for minute, p := range byMinute {
		if seen[minute] == kinds {
			points = append(points, *p)
		}
	}
	return points, nil
}
