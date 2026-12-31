package convert

import (
	"math"
	"slices"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/middleware"
)

// MiddlewareSystem 一套中间件：比例、各种角色几个、谁是主都算好；没有的读数是 null，不写成 0
func MiddlewareSystem(src *middleware.System) model.MiddlewareSystem {
	out := model.MiddlewareSystem{
		ID: src.ID, Kind: src.Kind, Namespace: src.Namespace, Name: src.Name, Version: src.Version, LastSeenAt: stampPtr(src.LastSeenAt),
		Roles: []model.MiddlewareRole{}, Primaries: []string{}, Instances: make([]model.MiddlewareInstance, len(src.Instances)),
	}
	for i := range src.Instances {
		one := middlewareInstance(&src.Instances[i])
		out.Instances[i] = one
		at := slices.IndexFunc(out.Roles, func(r model.MiddlewareRole) bool { return r.Role == one.Role })
		if at < 0 {
			at, out.Roles = len(out.Roles), append(out.Roles, model.MiddlewareRole{Role: one.Role})
		}
		out.Roles[at].Total++
		if one.Status.Tone == model.ToneOK {
			out.Roles[at].OK++
		}
		if one.Redis != nil && one.Redis.Primary != nil && *one.Redis.Primary {
			out.Primaries = append(out.Primaries, one.Pod)
		}
	}
	out.Status = model.WorstMiddlewareStatus(out.Instances)
	if s := src.Storage; s != nil {
		out.Storage = &model.MiddlewareStorage{
			Space: *usageOf(&s.UsedBytes, &s.CapacityBytes), StoresUp: s.StoresUp, StoresDown: s.StoresDown, StoresDisconnected: s.StoresDisconnected,
			StoresUnhealthy: s.StoresUnhealthy, StoresLowSpace: s.StoresLowSpace, RegionsMissingPeer: s.RegionsMissingPeer, RegionsDownPeer: s.RegionsDownPeer,
		}
	}
	return out
}

func middlewareInstance(src *middleware.Instance) model.MiddlewareInstance {
	out := model.MiddlewareInstance{
		Pod: src.Pod, Role: src.Role, Version: src.Version, Status: model.MiddlewareStatusOf(src.State),
		LastSeenAt: stampPtr(src.LastSeenAt), StartedAt: stampPtr(src.StartedAt),
		Memory: usageOf(src.MemoryBytes, nil), Connections: usageOf(src.Connections, nil),
	}
	if d := src.Disk; d != nil {
		taken := d.CapacityBytes - d.AvailableBytes
		out.Disk = &model.MiddlewareDisk{CapacityBytes: d.CapacityBytes, AvailableBytes: d.AvailableBytes, OwnBytes: d.UsedBytes, Pct: pctOf(&taken, &d.CapacityBytes)}
	}
	if q := src.Queries; q != nil {
		out.Queries = &model.MiddlewareQueries{PerSecond: rounded(q.PerSecond), FailedPct: pctOf(q.FailedPerSecond, q.PerSecond), AvgMs: rounded(q.AvgMs), Errors: []model.MiddlewareErrorCount{}}
		for _, e := range q.Errors {
			out.Queries.Errors = append(out.Queries.Errors, model.MiddlewareErrorCount(e))
		}
	}
	r := src.Redis
	if r == nil {
		return out
	}
	out.Memory, out.Connections = usageOf(src.MemoryBytes, r.MaxMemoryBytes), usageOf(src.Connections, r.MaxConnections)
	out.Redis = &model.MiddlewareRedis{
		Primary: r.Primary, EvictionPolicy: r.EvictionPolicy,
		Evicts:            r.EvictionPolicy != "" && r.EvictionPolicy != "noeviction" && r.MaxMemoryBytes != nil && *r.MaxMemoryBytes > 0,
		CommandsPerSecond: rounded(r.CommandsPerSecond), HitPct: rounded(r.HitPct), EvictedPerMinute: rounded(r.EvictedPerMinute), RejectedConnections: rounded(r.RejectedConnections),
	}
	if rep := r.Replication; rep != nil {
		out.Replication = &model.MiddlewareReplication{LinkUp: rep.LinkUp, LagBytes: rep.LagBytes, SilentSeconds: rep.SilentSeconds}
		if !rep.LinkUp {
			out.Status = model.MiddlewareStatusOf(model.MiddlewareStatusLinkDown)
		}
	}
	return out
}

// usageOf 没有数为 nil；上限没有、是 0（没有设）时只给用了多少
func usageOf(used, limit *float64) *model.MiddlewareUsage {
	if used == nil {
		return nil
	}
	if limit != nil && *limit <= 0 {
		limit = nil
	}
	return &model.MiddlewareUsage{Used: *used, Limit: limit, Pct: pctOf(used, limit)}
}

// pctOf 占百分之几；少一样、整体是 0 时算不出来
func pctOf(part, whole *float64) *float64 {
	if part == nil || whole == nil || *whole <= 0 {
		return nil
	}
	pct := 100 * *part / *whole
	return rounded(&pct)
}

// rounded 留两位小数
func rounded(v *float64) *float64 {
	if v == nil {
		return nil
	}
	short := math.Round(*v*100) / 100
	return &short
}
