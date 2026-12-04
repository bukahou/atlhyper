package chain

import (
	"context"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/slo"
)

// ProbeSeriesReader 一个域名从外面探测的分桶结果（最近 since、每格 bucket）；probes.Service 满足
type ProbeSeriesReader interface {
	ProbeSeriesSince(ctx context.Context, clusterID, host string, since, bucket time.Duration) (*model.ProbeSeries, error)
}

// PreferHosts 入口一环画哪个域名：一个服务挂几个域名时默认取字母序第一个；hosts（开立或并入这起事件的探测条件盯的域名）
// 里有这个入口背后服务的域名时改用它，最上面的外部一行跟着它画。须在 WithExternal 之前调用
func PreferHosts(c *model.IncidentChain, snap *cluster.ClusterSnapshot, hosts []string) {
	if snap == nil || len(hosts) == 0 {
		return
	}
	for i := range c.Lanes {
		l := &c.Lanes[i]
		if l.Type != "ingress" {
			continue
		}
		served := snap.HostsOf(slo.ServiceKey(l.Entity.Namespace, l.Entity.Name))
		for _, h := range hosts {
			if slices.Contains(served, h) {
				l.Entity.Host = h
				break
			}
		}
	}
}

// WithExternal 链里带域名的入口，各在最上面加一行「外部」：画这个域名从外面打开的总耗时（S1 探测），
// 第一格有失败的标起点（比源头晚多久按那一格的起点算）。probes 为 nil 时只排出这一行、不取曲线（取一环的证据时用）。一个域名只一行
func WithExternal(ctx context.Context, c *model.IncidentChain, detail *aiops.IncidentDetail, signals []aiops.MemberSignal, probes ProbeSeriesReader, now time.Time) {
	if len(c.Timestamps) == 0 {
		return
	}
	times := make([]time.Time, len(c.Timestamps))
	for i, s := range c.Timestamps {
		times[i], _ = time.Parse(time.RFC3339, s)
	}
	step := time.Duration(c.Window.StepSeconds) * time.Second
	index := func(t time.Time) *int {
		if step <= 0 || t.Before(times[0]) || !t.Before(times[len(times)-1].Add(step)) {
			return nil
		}
		i := int(t.Sub(times[0]) / step)
		return &i
	}

	seen := map[string]bool{}
	var lanes []model.ChainLane
	for _, l := range c.Lanes {
		host := l.Entity.Host
		if l.Type != "ingress" || host == "" || seen[host] {
			continue
		}
		seen[host] = true
		key := aiops.EntityKey("", "external", host)
		lane := model.ChainLane{
			Key: "lane-" + key, Type: "external",
			Entity: model.ChainEntity{Key: key, Kind: "external", Name: host, Host: host},
			Values: make([]*float64, len(times)), Role: model.ChainRoleContext, Marks: []model.ChainMark{}, Status: "ok",
		}
		if probes != nil {
			fillExternal(ctx, &lane, detail.ClusterID, host, probes, times[0], step, now, index)
		}
		if lane.OnsetIndex != nil { // 起点按第一格失败的那一格的起点算
			rootAt, ok := rootOnset(signals, detail.RootCause)
			lane.DelayFromRootSeconds = delaySince(times[*lane.OnsetIndex], rootAt, ok)
		}
		lane.Current = currentOf(&lane, times)
		lane.Note = noteOf(&lane)
		lanes = append(lanes, lane)
	}
	if len(lanes) == 0 {
		return
	}
	sort.Slice(lanes, func(i, j int) bool { return lanes[i].Entity.Name < lanes[j].Entity.Name })
	c.Lanes = append(lanes, c.Lanes...)
}

// fillExternal 按时间轴的步长取探测分桶（不细于探测的最小一格），从时间轴起点取到现在；超出探测能取的范围时标 too_long
func fillExternal(ctx context.Context, lane *model.ChainLane, clusterID, host string, probes ProbeSeriesReader, from time.Time, step time.Duration, now time.Time, index func(time.Time) *int) {
	bucket := max(step, time.Duration(command.MinProbeBucket)*time.Second)
	since := (now.Sub(from)/bucket + 2) * bucket // 取整到格（同一时段的查询共用缓存），多取一格让起点那一格不缺
	if since > command.MaxProbeSince || int64(since/bucket) > command.MaxProbeBucketCount {
		lane.Status, lane.Reason = "unavailable", model.ChainReasonTooLong
		return
	}
	series, err := probes.ProbeSeriesSince(ctx, clusterID, host, since, bucket)
	if err != nil {
		lane.Status, lane.Reason = "unavailable", model.ChainReasonQueryFailed
		return
	}
	if series == nil || len(series.Points) == 0 {
		lane.Status, lane.Reason = "unavailable", model.ChainReasonNoSeries
		return
	}
	points := append([]model.ProbeSeriesPoint(nil), series.Points...)
	sort.Slice(points, func(i, j int) bool { return points[i].At < points[j].At }) // RFC 3339（UTC）按字面即按时间
	lane.Metric = &model.ChainMetric{Key: model.ChainMetricExternalTotal, Unit: "ms"}
	for _, p := range points {
		at, err := time.Parse(time.RFC3339, p.At)
		if err != nil {
			continue
		}
		i := index(at)
		if i == nil {
			continue
		}
		v := p.TotalMs
		if old := lane.Values[*i]; old == nil || v > *old {
			lane.Values[*i] = &v
		}
		if p.Failed > 0 && lane.OnsetIndex == nil {
			lane.OnsetIndex, lane.Role = i, model.ChainRolePropagated
		}
	}
}
