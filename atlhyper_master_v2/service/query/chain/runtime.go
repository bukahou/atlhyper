package chain

import (
	"context"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// RuntimeSeriesReader 一个服务在一段时间里的运行时曲线（各 Pod 合计）；runtimeview.Reader 满足
type RuntimeSeriesReader interface {
	ServiceRuntime(ctx context.Context, clusterID, namespace, service string, from, to time.Time) (*apm.RuntimeData, error)
}

// runtimeMetric 基线里的运行时指标名 → 运行时的统一名与单位（画哪一条）
var runtimeMetric = map[string]struct{ unified, unit string }{
	aiops.MetricRuntimeGoroutines: {apm.RuntimeGoroutines, "count"},
	aiops.MetricRuntimeHeapBytes:  {apm.RuntimeHeapBytes, "bytes"},
	aiops.MetricDBPoolSaturated:   {apm.RuntimePoolUsed, "count"},
}

// WithRuntime 有运行时异常信号的服务，在它的服务行下面加一行「运行时」：画最早出问题的那一项，起点取那项信号的首次时间，
// 与其它环一样算比源头晚多久。
// reader 为 nil 时只排出这一行、不取曲线（取一环的证据时用）
func WithRuntime(ctx context.Context, c *model.IncidentChain, detail *aiops.IncidentDetail, signals []aiops.MemberSignal, reader RuntimeSeriesReader, now time.Time) {
	if len(c.Timestamps) == 0 {
		return
	}
	first := map[string]aiops.MemberSignal{} // 服务实体 → 最早的运行时信号
	for _, s := range signals {
		if _, ok := runtimeMetric[s.Metric]; !ok {
			continue
		}
		if cur, ok := first[s.EntityKey]; !ok || s.FirstSeen.Before(cur.FirstSeen) {
			first[s.EntityKey] = s
		}
	}
	if len(first) == 0 {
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
	rootAt, hasRoot := rootOnset(signals, detail.RootCause)
	var out []model.ChainLane
	for _, l := range c.Lanes {
		out = append(out, l)
		sig, ok := first[l.Entity.Key]
		if l.Type != "service" || !ok {
			continue
		}
		key := aiops.EntityKey(l.Entity.Namespace, "runtime", l.Entity.Name)
		// 所属服务就是源头、且这项运行时信号就是它最早的信号：源头的问题就从运行时开始
		role := model.ChainRolePropagated
		if l.Entity.Key == detail.RootCause && hasRoot && !sig.FirstSeen.After(rootAt) {
			role = model.ChainRoleRoot
		}
		lane := model.ChainLane{
			Key: "lane-" + key, Type: "runtime",
			Entity: model.ChainEntity{Key: key, Kind: "runtime", Namespace: l.Entity.Namespace, Name: l.Entity.Name, Environment: l.Entity.Environment, Present: true},
			Values: make([]*float64, len(times)), Role: role, Marks: []model.ChainMark{}, Status: "ok",
			OnsetIndex: index(sig.FirstSeen), DelayFromRootSeconds: delaySince(sig.FirstSeen, rootAt, hasRoot),
		}
		if reader != nil {
			fillRuntime(ctx, &lane, detail.ClusterID, sig.Metric, reader, times[0], times[len(times)-1].Add(step), index)
		}
		lane.Current = currentOf(&lane, times)
		lane.Note = noteOf(&lane)
		out = append(out, lane)
	}
	c.Lanes = out
}

func fillRuntime(ctx context.Context, lane *model.ChainLane, clusterID, signalMetric string, reader RuntimeSeriesReader, from, to time.Time, index func(time.Time) *int) {
	m := runtimeMetric[signalMetric]
	data, err := reader.ServiceRuntime(ctx, clusterID, lane.Entity.Namespace, lane.Entity.Name, from, to)
	if err != nil {
		lane.Status, lane.Reason = "unavailable", reasonOf(err)
		return
	}
	found := false
	if data != nil {
		for _, ser := range data.Series {
			if ser.Metric != m.unified {
				continue
			}
			found = true
			for _, p := range ser.Points {
				i := index(p.At)
				if i == nil {
					continue
				}
				v := p.Value
				if old := lane.Values[*i]; old != nil && strings.HasPrefix(m.unified, "db.pool.") {
					v += *old // 连接池按池分序列：各池相加
				}
				lane.Values[*i] = &v
			}
		}
	}
	if !found {
		lane.Status, lane.Reason = "unavailable", model.ChainReasonNoSeries
		return
	}
	lane.Metric = &model.ChainMetric{Key: m.unified, Unit: m.unit}
}
