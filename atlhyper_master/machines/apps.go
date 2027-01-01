package machines

import (
	"slices"
	"strings"
	"sync"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
)

// 外面的机器上跑着哪些服务：按收到的请求认（Station 的服务列表带着是哪几台），闲下来的也记着。

const (
	// appsKept 多久没有请求的服务忘掉
	appsKept = apm.ServiceWorkloadWindow
	// placeKept 比这个服务最近一次有请求早这么久以上的机器，当成已经不在那台上跑了（服务列表看的是最近一刻钟）
	placeKept = time.Hour
	// quietSuspect 一台机器这么久没有数据，它上面的服务没有请求了就先算在它头上，不等它满 SilentAfter 才算没有声音：
	// 平时 15 秒一次，两边的钟与攒批也差不了这么多
	quietSuspect = 90 * time.Second
)

type apps struct {
	mu   sync.Mutex
	seen map[string]map[apm.ServiceRef]map[string]time.Time // 集群 → 服务 → 机器的名字 → 最近一次有请求
}

// noteApps 记下这份快照里的，给出这个集群外面的服务（按命名空间、名字、环境排）
func (s *Service) noteApps(clusterID string, otel *cluster.OTelSnapshot) []cluster.OutsideService {
	now := s.now()
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	if s.apps.seen == nil {
		s.apps.seen = map[string]map[apm.ServiceRef]map[string]time.Time{}
	}
	services := s.apps.seen[clusterID]
	if services == nil {
		services = map[apm.ServiceRef]map[string]time.Time{}
		s.apps.seen[clusterID] = services
	}
	for i := range otel.APMServices {
		row := &otel.APMServices[i]
		if !machine.IsOutside(row.Namespace) || row.Repeated {
			continue
		}
		at := now
		if latest := time.Unix(0, row.LatestSpanUnixNano); row.LatestSpanUnixNano > 0 && latest.Before(now) {
			at = latest
		}
		places := services[row.Ref()]
		if places == nil {
			places = map[string]time.Time{}
			services[row.Ref()] = places
		}
		for _, name := range row.Machines {
			places[name] = at
		}
	}

	quiet := s.quietMachines(clusterID, now)
	var out []cluster.OutsideService
	for ref, places := range services {
		one := cluster.OutsideService{ServiceRef: ref}
		for _, at := range places {
			if at.After(one.LastSeen) {
				one.LastSeen = at
			}
		}
		if now.Sub(one.LastSeen) > appsKept {
			delete(services, ref)
			continue
		}
		for name, at := range places {
			if one.LastSeen.Sub(at) > placeKept {
				continue
			}
			one.Machines = append(one.Machines, name)
			one.MachineQuiet = one.MachineQuiet || quiet[name]
		}
		slices.Sort(one.Machines)
		out = append(out, one)
	}
	for _, k := range otel.KnownServiceEnvs { // 主控重启之前见过的：不知道在哪一台上，有机器没有声音时宁可不说
		ref := apm.ServiceRef{Namespace: k.Namespace, Name: k.Name, Environment: k.Environment}
		if _, known := services[ref]; !known && machine.IsOutside(k.Namespace) {
			out = append(out, cluster.OutsideService{ServiceRef: ref, LastSeen: k.LastSeen, MachineQuiet: len(quiet) > 0})
		}
	}
	slices.SortFunc(out, func(a, b cluster.OutsideService) int {
		return strings.Compare(a.Namespace+"\x00"+a.Name+"\x00"+a.Environment, b.Namespace+"\x00"+b.Name+"\x00"+b.Environment)
	})
	return out
}

// quietMachines 这个集群外面的机器里没有声音的，与刚停下来、多半是没有声音了的
func (s *Service) quietMachines(clusterID string, now time.Time) map[string]bool {
	out := map[string]bool{}
	for _, m := range s.registry.list(clusterID) {
		if m.LastSeenAt.IsZero() {
			continue
		}
		since, ok := s.quietSince(m)
		if !m.SilentSince.IsZero() && m.backAt.IsZero() || ok && now.Sub(since) >= quietSuspect {
			out[m.Name] = true
		}
	}
	return out
}
