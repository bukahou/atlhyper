package sustained

import (
	"context"
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
)

var log = logger.Module("AIOps.Sustained")

// hourOf 一个服务的一个整点小时
type hourOf struct {
	at       int64 // 哪个整点（Unix 秒）
	stats    apm.RequestStats
	logs     float64 // 错误日志条数
	logsRead bool
	p95, p99 float64 // 毫秒；读存着的那一刻算好
}

func (h *hourOf) errorRate() float64 { return float64(h.stats.Errors) / float64(h.stats.Count) }
func (h *hourOf) meanMs() float64    { return float64(h.stats.SumNs) / float64(h.stats.Count) / 1e6 }

// slower 这一小时里比 ms 毫秒慢的有几个
func (h *hourOf) slower(ms float64) float64 {
	var c apm.LatencyCounts
	if err := c.Add(h.stats.Latency, h.stats.MinNs, h.stats.MaxNs); err != nil {
		return float64(h.stats.Count) // 读不了：当它全都慢，宁可不报
	}
	return c.CountAbove(ms)
}

// hourTable 一个整点小时：服务键 → 统计
type hourTable map[string]*hourOf

// everyService 所有服务合起来的错误日志在哪个键上（服务键里都有斜杠，不会撞上）
const everyService = "*"

func tableOf(h *cluster.ServicesHour) hourTable {
	table := make(hourTable, len(h.Services))
	names := aiops.NewServiceKeyIndex(nil)
	for i := range h.Services {
		s := &h.Services[i]
		one := &hourOf{at: s.Hour, stats: s.RequestStats, logsRead: h.LogsStored}
		var c apm.LatencyCounts
		if err := c.Add(s.Latency, s.MinNs, s.MaxNs); err == nil {
			one.p95, one.p99 = c.QuantileMs(0.95), c.QuantileMs(0.99)
		}
		table[aiops.ServiceKey(s.Namespace, s.Name, s.Environment)] = one
		names.Add(s.Namespace, s.Name, s.Environment, s.K8sNamespace)
	}
	every := &hourOf{logsRead: h.LogsStored}
	table[everyService] = every
	bad := logmodel.SeveritiesOf(logmodel.LevelError)
	for i := range h.Logs {
		l := &h.Logs[i]
		key := names.ResolveReported(l.Namespace, l.Service, l.Environment).Key()
		if table[key] == nil {
			table[key] = &hourOf{logsRead: true}
		}
		if slices.Contains(bad, l.Severity) {
			table[key].logs += float64(l.Count)
			every.logs += float64(l.Count)
		}
	}
	return table
}

const (
	// readAgain 还没备好的小时隔多久再问一次；readTimeout 读一次最多等多久（在处理快照的路上）
	readAgain   = time.Minute
	readTimeout = 2 * time.Second
)

// hourStore 一个集群读过的整点小时
type hourStore struct {
	clusterID string
	reader    aiops.ServiceHourReader
	tables    map[int64]hourTable
	askedAt   map[int64]time.Time // 还没备好的：上一次什么时候问的
	// operations 各接口的，只在有服务过了线时才读（mix_hours.go）
	operations operationHours
}

func newHourStore(clusterID string, reader aiops.ServiceHourReader) *hourStore {
	return &hourStore{clusterID: clusterID, reader: reader, tables: map[int64]hourTable{}, askedAt: map[int64]time.Time{}, operations: newOperationHours(reader)}
}

// table 一个整点小时；还没备好、读不出来时为 nil
func (s *hourStore) table(hour, now time.Time) hourTable {
	key := hour.Unix()
	if t := s.tables[key]; t != nil {
		return t
	}
	if asked, ok := s.askedAt[key]; ok && now.Sub(asked) < readAgain {
		return nil
	}
	s.askedAt[key] = now
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	h, err := s.reader.ServicesHour(ctx, s.clusterID, hour)
	if err != nil {
		log.Warn("读按小时的统计失败，过一会儿再读", "cluster", s.clusterID, "hour", hour, "err", err)
		return nil
	}
	if h == nil {
		return nil
	}
	delete(s.askedAt, key)
	s.tables[key] = tableOf(h)
	return s.tables[key]
}

// forget 丢掉用不到的：比 now 早 CompareDays 天以上的。begun 是还没好的几起各从什么时候起：
// 它们之前的几个小时还要对照，丢了的话下一轮又得从库里读
func (s *hourStore) forget(now time.Time, begun []time.Time) {
	oldest := now.Add(-(CompareDays*24 + 3) * time.Hour).Unix()
	unused := func(h int64) bool {
		return h < oldest && !slices.ContainsFunc(begun, func(at time.Time) bool {
			return h <= at.Unix() && h >= at.Add(-(earlierHours+2)*time.Hour).Unix()
		})
	}
	maps.DeleteFunc(s.tables, func(h int64, _ hourTable) bool { return unused(h) })
	maps.DeleteFunc(s.askedAt, func(h int64, _ time.Time) bool { return unused(h) })
}

// begun 还没好的几起各从什么时候起
func (c *clusterTrack) begun() (out []time.Time) {
	for _, tr := range c.tracks {
		if tr.loss != nil {
			out = append(out, tr.loss.from)
		}
		tr.each(func(e *episode) { out = append(out, e.since) })
	}
	return out
}
