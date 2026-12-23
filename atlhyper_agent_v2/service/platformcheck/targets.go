package platformcheck

import (
	"sort"
	"time"

	"AtlHyper/model_v3/cluster"
)

const (
	// podsPerNode 每台节点一轮连几个 Pod
	podsPerNode = 3
	// giveUpAfter 从没连上过的工作负载试了几轮还不行就往后排：多半是网络策略不让连
	giveUpAfter = 2
)

// podTarget 能当目标的一个 Pod 端口
type podTarget struct {
	namespace string
	// workload 哪个工作负载的哪个端口：网络策略按标签选 Pod，同一个工作负载的各个副本能不能连是一样的，
	// 在别的节点上连上过，就知道这一个平时也连得上
	workload string
	address  string
	http     bool // kubelet 用 httpGet 探它（没有时是 tcpSocket）
	spread   int  // 这个工作负载在几台节点上有能当目标的 Pod
}

// podTargets 各节点上能当目标的 Pod：在运行、已就绪、不在删除、不用宿主机网络，
// 而且 kubelet 自己就在用 HTTP / TCP 探那个端口 —— 连上就断开对它不是新鲜事，不会当成错误记下，也不会把来源拉黑。
// HTTPS 的不要：连上就断会让对方每次记一行握手失败
func podTargets(snap *cluster.ClusterSnapshot) map[string][]podTarget {
	type ref struct{ namespace, name string }
	replicaSetOwner := map[ref]string{}
	for i := range snap.ReplicaSets {
		if rs := &snap.ReplicaSets[i]; rs.OwnerName != "" {
			replicaSetOwner[ref{rs.Namespace, rs.Name}] = rs.OwnerKind + "/" + rs.OwnerName
		}
	}
	out := map[string][]podTarget{}
	nodesOf := map[string]map[string]bool{}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.NodeName == "" || !p.IsRunning() || !p.IsReady() || p.Summary.DeletionTimestamp != nil || p.Spec.HostNetwork || p.Status.PodIP == "" {
			continue
		}
		port, http := probedPort(p)
		if port == 0 {
			continue
		}
		owner := p.Summary.OwnerKind + "/" + p.Summary.OwnerName
		if p.Summary.OwnerName == "" {
			owner = "Pod/" + p.Summary.Name
		} else if up := replicaSetOwner[ref{p.Summary.Namespace, p.Summary.OwnerName}]; p.Summary.OwnerKind == "ReplicaSet" && up != "" {
			owner = up
		}
		t := podTarget{namespace: p.Summary.Namespace, address: join(p.Status.PodIP, port), http: http}
		t.workload = p.Summary.Namespace + "/" + owner + join("", port)
		out[p.Summary.NodeName] = append(out[p.Summary.NodeName], t)
		if nodesOf[t.workload] == nil {
			nodesOf[t.workload] = map[string]bool{}
		}
		nodesOf[t.workload][p.Summary.NodeName] = true
	}
	for _, list := range out {
		for i := range list {
			list[i].spread = len(nodesOf[list[i].workload])
		}
	}
	return out
}

// probedPort kubelet 用 HTTP / TCP 探的端口，先挑 HTTP 的；没有为 0
func probedPort(p *cluster.Pod) (port int32, http bool) {
	for i := range p.Containers {
		c := &p.Containers[i]
		for _, probe := range []*cluster.Probe{c.ReadinessProbe, c.LivenessProbe} {
			if probe == nil || probe.Port == 0 || probe.Host != "" {
				continue
			}
			switch {
			case probe.Type == "httpGet" && probe.Scheme != "HTTPS":
				return probe.Port, true
			case probe.Type == "tcpSocket" && port == 0:
				port = probe.Port
			}
		}
	}
	return port, false
}

// tryState 一个工作负载的端口：最近一次连上、最近一次试、（从没连上过时）试过几轮
type tryState struct {
	connectedAt time.Time
	triedAt     time.Time
	misses      int
	// oddRounds 同一台节点上别的连得上、只有它连不上，连着几轮：是它自己的事（换了策略、程序不听了）
	oddRounds int
}

// connected 连上过、现在还能当依据
func (t *tryState) connected() bool { return t != nil && !t.connectedAt.IsZero() }

// pick 每台节点挑几个：依次看「没有往后排的 → 命名空间还没挑过的 → 连上过的 → 分布的节点多的 → HTTP 的 → 最久没试的」。
// 几个目标分在不同命名空间：给一个命名空间加一条网络策略，不会让它们一起连不上
func (b *reachBook) pick(in *inputs, now time.Time) map[string][]podTarget {
	out := map[string][]podTarget{}
	for node, all := range in.pods {
		left := append([]podTarget(nil), all...)
		used := map[string]bool{}
		for len(out[node]) < podsPerNode && len(left) > 0 {
			sort.SliceStable(left, func(i, j int) bool { return b.better(left[i], left[j], used) })
			chosen := left[0]
			out[node], left = append(out[node], chosen), left[1:]
			used[chosen.namespace] = true
		}
		for _, t := range out[node] {
			b.stateOf(t.workload).triedAt = now
		}
	}
	return out
}

func (b *reachBook) better(x, y podTarget, usedNamespace map[string]bool) bool {
	sx, sy := b.tried[x.workload], b.tried[y.workload]
	if gx, gy := gaveUp(sx), gaveUp(sy); gx != gy {
		return !gx
	}
	if ux, uy := usedNamespace[x.namespace], usedNamespace[y.namespace]; ux != uy {
		return !ux
	}
	if cx, cy := sx.connected(), sy.connected(); cx != cy {
		return cx
	}
	if x.spread != y.spread {
		return x.spread > y.spread
	}
	if x.http != y.http {
		return x.http
	}
	if !sx.connected() { // 都没连上过：轮着试
		if tx, ty := triedAt(sx), triedAt(sy); !tx.Equal(ty) {
			return tx.Before(ty)
		}
	}
	if x.workload != y.workload {
		return x.workload < y.workload
	}
	return x.address < y.address
}

func gaveUp(t *tryState) bool { return t != nil && !t.connected() && t.misses >= giveUpAfter }

func triedAt(t *tryState) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.triedAt
}
