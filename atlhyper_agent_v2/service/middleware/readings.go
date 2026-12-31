package middleware

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"AtlHyper/model_v3/middleware"
)

func latest(samples []middleware.Sample, metric, label string) *middleware.Sample {
	i := slices.IndexFunc(samples, func(s middleware.Sample) bool { return s.Metric == metric && s.Label == label })
	if i < 0 {
		return nil
	}
	return &samples[i]
}

// values 从一个 Pod 的各条里取数；没有的、早就停了的是 nil，不是 0
type values struct {
	samples []middleware.Sample
	now     time.Time
}

func (v values) last(metric, label string) *float64 {
	if s := latest(v.samples, metric, label); s != nil && v.now.Sub(s.At) <= freshWithin {
		return &s.Last
	}
	return nil
}

func (v values) grown(metric, label string) *middleware.Sample {
	if s := latest(v.samples, metric, label); s != nil && v.now.Sub(s.At) <= freshWithin && s.Over > 0 {
		return s
	}
	return nil
}

// per 平均每 unit 涨多少；只有一个点时算不出来
func (v values) per(unit time.Duration, metric, label string) *float64 {
	s := v.grown(metric, label)
	if s == nil {
		return nil
	}
	rate := s.Grown / (float64(s.Over) / float64(unit))
	return &rate
}

func (one *found) read(samples []middleware.Sample, now time.Time) {
	if one.answer != nil && one.answer.Version != "" {
		one.Version = one.answer.Version
	}
	if one.Role == middleware.RoleSentinel { // 与 Redis 在同一个 Pod 里的，数是 Redis 的
		return
	}
	for _, s := range samples {
		if s.Metric != middleware.MetricUp && (one.LastSeenAt == nil || s.At.After(*one.LastSeenAt)) {
			one.LastSeenAt = &s.At
		}
	}
	v := values{samples, now}
	switch one.Role {
	case middleware.RoleRedis:
		one.readRedis(v)
		return
	case middleware.RolePostgreSQL, middleware.RoleMySQL:
		one.readDatabase(v)
		return
	case middleware.RoleTiDB:
		one.Connections = v.last(middleware.MetricTiDBConnections, "")
		one.Queries = readQueries(v)
	case middleware.RoleTiKV:
		capacity, available, used := v.last(middleware.MetricTiKVStore, middleware.TiKVCapacity), v.last(middleware.MetricTiKVStore, middleware.TiKVAvailable), v.last(middleware.MetricTiKVStore, middleware.TiKVUsed)
		if capacity != nil && available != nil && used != nil {
			one.Disk = &middleware.DiskReading{CapacityBytes: *capacity, AvailableBytes: *available, UsedBytes: *used}
		}
	}
	one.MemoryBytes = v.last(middleware.MetricMemory, "")
	if started := v.last(middleware.MetricStartedAt, ""); started != nil {
		at := time.Unix(int64(*started), 0).UTC()
		one.StartedAt = &at
	}
}

func (one *found) readRedis(v values) {
	one.Connections, one.MemoryBytes = v.last(middleware.MetricRedisConnections, ""), v.last(middleware.MetricRedisMemory, "")
	if s := latest(v.samples, middleware.MetricRedisUptime, ""); s != nil && v.last(s.Metric, "") != nil {
		at := s.At.Add(-time.Duration(s.Last) * time.Second)
		one.StartedAt = &at
	}
	r := middleware.RedisReading{
		MaxMemoryBytes:    v.last(middleware.MetricRedisMaxMemory, ""),
		CommandsPerSecond: v.per(time.Second, middleware.MetricRedisCommands, ""),
		EvictedPerMinute:  v.per(time.Minute, middleware.MetricRedisEvicted, ""),
	}
	if rejected := v.grown(middleware.MetricRedisRejected, ""); rejected != nil {
		r.RejectedConnections = &rejected.Grown
	}
	if hits, misses := v.grown(middleware.MetricRedisHits, ""), v.grown(middleware.MetricRedisMisses, ""); hits != nil && misses != nil && hits.Grown+misses.Grown > 0 {
		pct := 100 * hits.Grown / (hits.Grown + misses.Grown)
		r.HitPct = &pct
	}
	if a := one.answer; a != nil && a.State == middleware.StateOK {
		r.Primary, r.EvictionPolicy = &a.Primary, a.EvictionPolicy
		if a.MaxClients > 0 {
			most := float64(a.MaxClients)
			r.MaxConnections = &most
		}
		if !a.Primary {
			r.Replication = &middleware.Replication{LinkUp: a.LinkUp, SilentSeconds: a.SilentSeconds}
		}
	}
	if r != (middleware.RedisReading{}) {
		one.Redis = &r
	}
}

func readQueries(v values) *middleware.QueryReading {
	failed := v.per(time.Second, middleware.MetricTiDBQueries, middleware.ResultError)
	total := v.per(time.Second, middleware.MetricTiDBQueries, "OK")
	if total == nil {
		return nil
	}
	if failed != nil {
		sum := *total + *failed
		total = &sum
	}
	q := &middleware.QueryReading{PerSecond: total, FailedPerSecond: failed}
	if count, sum := v.grown(middleware.DurationCount, ""), v.grown(middleware.DurationSum, ""); count != nil && sum != nil && count.Grown > 0 {
		ms := 1000 * sum.Grown / count.Grown
		q.AvgMs = &ms
	}
	for _, s := range v.samples {
		if s.Metric == middleware.MetricTiDBErrors && s.Grown > 0 {
			q.Errors = append(q.Errors, middleware.ErrorCount{Class: s.Label, Count: s.Grown})
		}
	}
	slices.SortFunc(q.Errors, func(a, b middleware.ErrorCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Class, b.Class))
	})
	return q
}

func systemOf(members []*found, samples map[middleware.PodRef][]middleware.Sample, now time.Time) middleware.System {
	slices.SortFunc(members, func(a, b *found) int { return cmp.Or(rank(a)-rank(b), strings.Compare(a.Pod, b.Pod)) })
	head := members[0]
	out := middleware.System{
		ID: head.kind + "/" + head.pod.Namespace + "/" + head.group, Kind: head.kind, Namespace: head.pod.Namespace, Name: head.group, Version: head.Version,
	}
	for _, one := range members {
		one.lag(members)
		if one.LastSeenAt != nil && (out.LastSeenAt == nil || one.LastSeenAt.After(*out.LastSeenAt)) {
			out.LastSeenAt = one.LastSeenAt
		}
		out.Instances = append(out.Instances, one.Instance)
	}
	out.State = middleware.WorstState(out.Instances)
	out.Storage = storageOf(members, samples, now)
	return out
}

// rank 主在前，从、哨兵在后；TiDB、PD、TiKV 的先后照请求走的方向
func rank(one *found) int {
	if one.answer != nil && one.answer.Primary || one.said != nil && one.said.Primary != nil && *one.said.Primary {
		return 0
	}
	return 1 + slices.Index([]string{middleware.RoleTiDB, middleware.RolePD, middleware.RoleTiKV, middleware.RoleRedis, middleware.RoleSentinel}, one.Role)
}

// lag 落后多少只有主说得准：主写到哪、每个从跟到哪是同一刻的。各自报的不是同一刻，写得多时相减会凭空差出一截
func (one *found) lag(members []*found) {
	if one.Redis == nil || one.Redis.Replication == nil {
		return
	}
	for _, primary := range members {
		if primary.answer == nil {
			continue
		}
		for address, offset := range primary.answer.Replicas {
			if at(members, primary, address) == one {
				behind := max(primary.answer.Offset-offset, 0)
				one.Redis.Replication.LagBytes = &behind
			}
		}
	}
}

// storageOf 只有当主的 PD 有整个集群的数；刚换过主时旧的还留着几分钟，取最近的那个
func storageOf(members []*found, samples map[middleware.PodRef][]middleware.Sample, now time.Time) *middleware.TiDBStorage {
	var leader []middleware.Sample
	var at time.Time
	for _, one := range members {
		if s := latest(samples[one.pod], middleware.MetricPDCluster, middleware.PDCapacity); s != nil && now.Sub(s.At) <= freshWithin && s.At.After(at) {
			leader, at = samples[one.pod], s.At
		}
	}
	if leader == nil {
		return nil
	}
	value := func(metric, label string) float64 {
		if s := latest(leader, metric, label); s != nil {
			return s.Last
		}
		return 0
	}
	count := func(label string) int { return int(value(middleware.MetricPDCluster, label)) }
	return &middleware.TiDBStorage{
		CapacityBytes: value(middleware.MetricPDCluster, middleware.PDCapacity), UsedBytes: value(middleware.MetricPDCluster, middleware.PDUsed),
		StoresUp: count(middleware.PDStoresUp), StoresDown: count(middleware.PDStoresDown), StoresDisconnected: count(middleware.PDStoresDisconnected),
		StoresUnhealthy: count(middleware.PDStoresUnhealthy), StoresLowSpace: count(middleware.PDStoresLowSpace),
		RegionsMissingPeer: int(value(middleware.MetricPDRegions, middleware.PDRegionsMissingPeer)), RegionsDownPeer: int(value(middleware.MetricPDRegions, middleware.PDRegionsDownPeer)),
	}
}
