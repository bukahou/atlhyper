package atlhyper_master_v2

import (
	"cmp"
	"math"
	"math/rand/v2"
	"time"

	"AtlHyper/model_v3/apm"
)

// sceneDependency 集群外面的一处：数据库（记的是种类与库名）或一个地址。它自己不上报，只有调用它的一侧记着
type sceneDependency struct {
	system, name, host string
	// address 数据库的地址，照应用自己写的（db.data.svc）；空 = 应用没报
	address string
	// slower 比平时慢几倍；fails 失败的比例
	slower, fails change
}

func (d *sceneDependency) key() string {
	if d.system != "" {
		return d.system + ":" + d.name
	}
	return d.host
}

// sceneUse 一个应用怎么用它：每个请求平均调几次，平时一次多少毫秒；own 自己的查询慢了几倍
type sceneUse struct {
	on      *sceneDependency
	per, ms float64
	own     change
	// more 每个请求调它的次数是平时的几倍；pool 每个请求另外等连接等几毫秒（调用的那一段里看不到）；address 这个应用自己写的地址，空 = 与别人一样
	more, pool change
	address    string
	slots      [serviceSlots]callSlot
	next       int
}

type callSlot struct {
	calls, errors int64
	sumMs         float64
}

func (u *sceneUse) msAt(at time.Time) float64 { return u.ms * u.on.slower.at(at, 1) * u.own.at(at, 1) }

// waiting 一个请求比平时多等多少毫秒
func (u *sceneUse) waiting(at time.Time) float64 {
	return u.per*(u.more.at(at, 1)*u.msAt(at)-u.ms) + u.pool.at(at, 0)
}

// push 这一格里的调用：请求带来的，加上就绪检查每十秒一次的
func (u *sceneUse) push(rng *rand.Rand, at time.Time, requests int64) {
	s := callSlot{calls: poisson(rng, float64(requests)*u.per*u.more.at(at, 1)) + 3}
	s.errors = min(poisson(rng, float64(s.calls)*u.on.fails.at(at, 0)), s.calls)
	if u.on.fails.at(at, 0) >= 1 {
		s.errors = s.calls
	}
	s.sumMs = float64(s.calls) * u.msAt(at) * math.Exp(0.05*rng.NormFloat64())
	u.slots[u.next] = s
	u.next = (u.next + 1) % serviceSlots
}

// addDependencies 拓扑里这个应用调的数据库、外部地址：十五分钟合计，与每一分钟自己的数
func (w *sceneWorld) addDependencies(topo *apm.Topology, a *sceneApp, id string, now time.Time) {
	for _, u := range a.uses {
		key := apm.ClientCallKey{Service: a.name, Namespace: a.ns, Environment: "prod", K8sNamespace: a.ns, DBSystem: u.on.system, DBName: u.on.name, PeerHost: u.on.host}
		var total callSlot
		var minutes, calls, errs, sumNs []uint64
		for back := serviceSlots - 1; back >= 0; back-- {
			s := u.slots[(u.next-1-back+2*serviceSlots)%serviceSlots]
			if s.calls == 0 {
				continue
			}
			total = callSlot{total.calls + s.calls, total.errors + s.errors, total.sumMs + s.sumMs}
			minute := uint64(w.filled.Add(-time.Duration(back+1)*sceneSlot).Unix() / 60)
			if n := len(minutes); n == 0 || minutes[n-1] != minute {
				minutes, calls, errs, sumNs = append(minutes, minute), append(calls, 0), append(errs, 0), append(sumNs, 0)
			}
			n := len(minutes) - 1
			calls[n], errs[n], sumNs[n] = calls[n]+uint64(s.calls), errs[n]+uint64(s.errors), sumNs[n]+uint64(s.sumMs*1e6)
		}
		if total.calls == 0 {
			continue
		}
		failed, avg := float64(total.errors)/float64(total.calls), total.sumMs/float64(total.calls)
		if u.on.system != "" {
			topo.Nodes = append(topo.Nodes, apm.TopologyNode{Id: u.on.key(), Name: u.on.key(), Type: "database"})
			topo.Edges = append(topo.Edges, apm.TopologyEdge{Source: id, Target: u.on.key(), CallCount: total.calls, AvgMs: avg, P95Ms: avg * 2, ErrorRate: failed})
		} else {
			topo.CallerEdges = append(topo.CallerEdges, apm.CallerEdge{Namespace: a.ns, Service: a.name, Environment: "prod", K8sNamespace: a.ns, PeerHost: u.on.host, PeerPort: "443", Calls: total.calls, Errors: total.errors, P95Ms: avg * 2, DurationNs: total.sumMs * 1e6})
		}
		if one, err := apm.CallMinutesFromSums(key, minutes, calls, errs, sumNs); err == nil && !w.oldAgent {
			if address := cmp.Or(u.address, u.on.address); address != "" {
				one.Addresses = []string{address}
			}
			topo.CallMinutes, topo.CallMinutesAt = append(topo.CallMinutes, one), now
		}
	}
}
