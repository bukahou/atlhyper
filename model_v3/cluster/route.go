package cluster

import (
	"slices"
	"sort"
)

// HostRoute 一个对外域名与它背后的服务。Agent 把 Gateway API HTTPRoute 与 Ingress 合并成这一种形态，
// Master 的路由映射（SLO 入口、外部探测能配哪些域名）按它认域名
type HostRoute struct {
	Host     string   `json:"host"`
	Backends []string `json:"backends"` // namespace/service，与 SLO 的 serviceKey 同一格式
}

// HostRoutesFrom 域名 → 后端 整理成按域名排序的列表（后端也排序，输出稳定）；没有域名或没有后端的跳过
func HostRoutesFrom(hostBackends map[string][]string) []HostRoute {
	out := []HostRoute{}
	for host, backends := range hostBackends {
		if host == "" || len(backends) == 0 {
			continue
		}
		b := slices.Clone(backends)
		sort.Strings(b)
		out = append(out, HostRoute{Host: host, Backends: b})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}
