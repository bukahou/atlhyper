package correlator

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// ServiceTargets 这一轮建图时认定的「服务键 → 评分目标」：链路里的一个服务（服务清单的行、调用边的端点）自己不在图上，
// 而与图上某个 K8s Service 的服务实体是同一个服务时（规则见 serviceRouter.targetOf），它的确定性信号与调用边都记到那个实体上。
// 只列换了实体的键；不在表里的键就是它自己
type ServiceTargets map[string]string

// TargetOf 原始服务键记到哪个实体上：换过的给目标，否则原样
func (t ServiceTargets) TargetOf(key string) string {
	if dst, ok := t[key]; ok {
		return dst
	}
	return key
}

// serviceOwner 一个服务按对应规则的归属：服务命名空间、环境、K8s 落点（命名空间）与工作负载（「类型/名字」）
type serviceOwner struct {
	Namespace, Env, K8sNamespace, Workload string
}

// serviceRouter 建图时认目标用：图上 K8s Service 实体的归属表在第一次用到时才算（之后图上新加的链路服务不当目标）
type serviceRouter struct {
	g       *aiops.DependencyGraph
	snap    *cluster.ClusterSnapshot
	names   aiops.ServiceEntityNames
	keys    *aiops.ServiceKeyIndex
	keepOwn func(serviceKey string) bool
	owners  map[serviceOwner]string // 归属 → 目标实体键；同一归属有几个不同的目标时为空串（认不准）
	routed  ServiceTargets
}

func newServiceRouter(g *aiops.DependencyGraph, snap *cluster.ClusterSnapshot, names aiops.ServiceEntityNames, keys *aiops.ServiceKeyIndex, keepOwn func(string) bool) *serviceRouter {
	return &serviceRouter{g: g, snap: snap, names: names, keys: keys, keepOwn: keepOwn, routed: ServiceTargets{}}
}

// targetOf 服务键（链路里的命名空间、服务名、环境拼的）记到哪个实体上，第二个返回值为假 = 记在它自己身上：
//   - 它自己已在图上（K8s Service 并过来的、或本来就同名）：就是它；
//   - keepOwn 说它自己的键上还有没结束的事件：这一轮仍记在它自己身上（事件号不换，那起事件结束后再并）；
//   - 否则按对应规则（serviceresolve.Resolver.ResolveServiceEnv）认出它的 K8s 落点与工作负载，图上 K8s Service 的实体里
//     服务命名空间、环境、K8s 命名空间、工作负载四样都相同的只有一个时并到那个实体上；认不出落点、对不上、或对上几个都不并。
//
// 一个工作负载在链路里有两个名字（改名前后）、或同一个 K8s Service 背后有几个环境时，不会只评到其中一个、另一个的异常落空
func (r *serviceRouter) targetOf(key string) (string, bool) {
	if dst, ok := r.routed[key]; ok {
		return dst, true
	}
	if r.g.Nodes[key] != nil || r.snap == nil {
		return key, false
	}
	id, ok := aiops.ParseServiceKey(key)
	if !ok || id.Name == "" || (r.keepOwn != nil && r.keepOwn(key)) {
		return key, false
	}
	t := serviceresolve.Of(r.snap).ResolveServiceEnv(id.Namespace, id.Name, &id.Env)
	if t.K8sNamespace == "" || t.WorkloadKey() == "" {
		return key, false
	}
	dst := r.targetOwners()[serviceOwner{id.Namespace, id.Env, t.K8sNamespace, t.WorkloadKey()}]
	if dst == "" || dst == key {
		return key, false
	}
	r.routed[key] = dst
	return dst, true
}

// targetOwners 图上各 K8s Service 实体的归属：服务命名空间与环境取实体键（K8s Service 并到的链路服务），K8s 命名空间取 K8s Service 所在的，
// 工作负载取它选中的 Pod 同属的；实体键自己按对应规则认出的落点与工作负载也要是这两样（链路服务确实落在这里），否则不当目标
func (r *serviceRouter) targetOwners() map[serviceOwner]string {
	if r.owners != nil {
		return r.owners
	}
	r.owners = map[serviceOwner]string{}
	for i := range r.snap.Services {
		svc := &r.snap.Services[i]
		dst := r.keys.K8sServiceKey(r.names, svc.Summary.Namespace, svc.Summary.Name)
		id, ok := aiops.ParseServiceKey(dst)
		if !ok || r.g.Nodes[dst] == nil {
			continue
		}
		w := serviceresolve.Of(r.snap).SelectedWorkloadKey(svc)
		if w == "" {
			continue
		}
		if self := serviceresolve.Of(r.snap).ResolveServiceEnv(id.Namespace, id.Name, &id.Env); self.K8sNamespace != svc.Summary.Namespace || self.WorkloadKey() != w {
			continue
		}
		owner := serviceOwner{id.Namespace, id.Env, svc.Summary.Namespace, w}
		if prev, seen := r.owners[owner]; seen && prev != dst {
			r.owners[owner] = ""
		} else {
			r.owners[owner] = dst
		}
	}
	return r.owners
}

// addTracedServices 第 5 步：服务清单里的服务，自己不在图上时按 targetOf 并到 K8s Service 的实体上，并不上的各成一个服务实体
func (r *serviceRouter) addTracedServices(services []serviceRef) {
	for _, svc := range services {
		if svc.Name == "" {
			continue
		}
		key := aiops.ServiceKey(svc.Namespace, svc.Name, svc.Env)
		if _, routed := r.targetOf(key); routed || r.g.Nodes[key] != nil {
			continue
		}
		r.g.AddNode(key, "service", entityNamespace(svc.Namespace), svc.Name, nil)
	}
}

// addCalls 第 6 步：调用边的两端按 targetOf 换到目标上（与确定性信号同一个对应）；换完成了自环（同一个服务的两个名字互相调用）
// 或与已有的边重复的不再加
func (r *serviceRouter) addCalls(calls []ServiceCall) {
	seen := make(map[[2]string]bool, len(calls))
	for _, call := range calls {
		from := r.endpoint(call.From, call.FromNamespace, call.FromName)
		to := r.endpoint(call.To, call.ToNamespace, call.ToName)
		if from == to && call.From != call.To {
			continue
		}
		if seen[[2]string{from, to}] {
			continue
		}
		seen[[2]string{from, to}] = true
		r.g.AddEdge(from, to, "calls", 1.0)
	}
}

// endpoint 调用边一端的实体：并到目标上的给目标，否则它自己（不在图上时加上）
func (r *serviceRouter) endpoint(key, namespace, name string) string {
	if dst, routed := r.targetOf(key); routed {
		return dst
	}
	r.g.AddNode(key, "service", entityNamespace(namespace), name, nil)
	return key
}
