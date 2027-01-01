package serviceidentity

import (
	"cmp"
	"slices"

	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// maxSeen 一个集群最多认多少个服务：外面的机器上的应用名字随便写，不能让它把这一份撑得没有边
const maxSeen = 2000

// SeenIn 快照里见过的、有链路数据的服务：这一刻的，加上主控记下的最近 7 天的；忙的在前
func SeenIn(snap *cluster.ClusterSnapshot) []Seen {
	if snap == nil || snap.OTel == nil {
		return nil
	}
	at := map[apm.ServiceRef]int{}
	var out []Seen
	add := func(ref apm.ServiceRef, k8sNamespace string, rps float64) {
		if ref.Name == "" {
			return
		}
		i, ok := at[ref]
		if !ok {
			i = len(out)
			at[ref] = i
			out = append(out, Seen{Namespace: ref.Namespace, Name: ref.Name, Environment: ref.Environment, Traced: true})
		}
		if out[i].K8sNamespace == "" {
			out[i].K8sNamespace = k8sNamespace
		}
		out[i].RPS += rps
	}
	for i := range snap.OTel.APMServices {
		a := &snap.OTel.APMServices[i]
		add(a.Ref(), a.K8sNamespace, a.RPS)
	}
	for _, k := range snap.OTel.KnownServiceEnvs {
		add(apm.ServiceRef{Namespace: k.Namespace, Name: k.Name, Environment: k.Environment}, k.K8sNamespace, 0)
	}
	slices.SortStableFunc(out, func(a, b Seen) int {
		return cmp.Or(cmp.Compare(b.RPS, a.RPS), cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Environment, b.Environment))
	})
	return out[:min(len(out), maxSeen)]
}

// k8sServices 快照里带选择器的 K8s Service：在链路里另有名字的给出是哪一个（alias），其余的当没有链路数据的服务
func k8sServices(snap *cluster.ClusterSnapshot, traced []Seen) (untraced []Seen, alias map[Seen]serviceresolve.TracedIdentity) {
	alias = map[Seen]serviceresolve.TracedIdentity{}
	have := tracedHere(traced)
	names := serviceresolve.Of(snap).TracedServiceNames()
	for i := range snap.Services {
		svc := &snap.Services[i]
		ns, name := svc.Summary.Namespace, svc.Summary.Name
		if len(svc.Selector) == 0 || have[[2]string{ns, name}] || len(untraced) >= maxSeen {
			continue
		}
		s := Seen{Namespace: ns, Name: name, K8sNamespace: ns}
		if id, ok := names[ns+"/"+name]; ok {
			alias[s] = id
		}
		untraced = append(untraced, s)
	}
	return untraced, alias
}

// tracedHere 哪些（K8s 命名空间，名字）就是清单里有链路数据的那一个，不用再列。服务自己写的命名空间在几个环境里可以一样（都写 shop）：
// 知道它落在另一个 K8s 命名空间时不算 —— 开发里有链路，不等于正式里的同一个也有
func tracedHere(traced []Seen) map[[2]string]bool {
	have := map[[2]string]bool{}
	for _, s := range traced {
		if s.K8sNamespace == "" || s.K8sNamespace == s.Namespace {
			have[[2]string{s.Namespace, s.Name}] = true
		}
	}
	return have
}

// workloadsWithoutService 名字与服务都对不上的工作负载：没有 K8s Service 的（后台干活的），日志里用的多半就是它的名字
func workloadsWithoutService(snap *cluster.ClusterSnapshot, traced, services []Seen) []Seen {
	have := tracedHere(traced)
	for _, s := range services {
		have[[2]string{s.Namespace, s.Name}] = true
	}
	var out []Seen
	add := func(namespace, name string) {
		key := [2]string{namespace, name}
		if name == "" || have[key] || len(services)+len(out) >= maxSeen {
			return
		}
		have[key] = true
		out = append(out, Seen{Namespace: namespace, Name: name, K8sNamespace: namespace})
	}
	for i := range snap.Deployments {
		add(snap.Deployments[i].Summary.Namespace, snap.Deployments[i].Summary.Name)
	}
	for i := range snap.StatefulSets {
		add(snap.StatefulSets[i].Summary.Namespace, snap.StatefulSets[i].Summary.Name)
	}
	for i := range snap.DaemonSets {
		add(snap.DaemonSets[i].Summary.Namespace, snap.DaemonSets[i].Summary.Name)
	}
	return out
}
