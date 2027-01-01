package errorgroups

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// serviceEntity 拿来与「出错的服务」比的一个对象（事件的主体、成员，或故障链的一环）
type serviceEntity struct {
	entityKey       string
	namespace, name string
	objectKey       string // 落到哪个 K8s 工作负载（「K8s 命名空间/类型/名字」）；认不出为空串
	resolved        bool
}

func serviceEntityOf(entityKey string) *serviceEntity {
	ns, _, name := aiops.SplitEntityKey(entityKey)
	return &serviceEntity{entityKey: entityKey, namespace: ns, name: name}
}

// workload 这个对象落到哪个 K8s 工作负载：它自己就是工作负载，或是一个服务（链路里的，或 K8s Service）按服务名对应规则认到的
func (e *serviceEntity) workload(snap *cluster.ClusterSnapshot) string {
	if e.resolved {
		return e.objectKey
	}
	e.resolved = true
	e.objectKey = subject.ObjectKey(e.entityKey)
	if _, kind, name := aiops.SplitEntityKey(e.entityKey); e.objectKey == "" && kind == "service" && snap != nil {
		e.objectKey = serviceresolve.Of(snap).ResolveService(e.namespace, name).ObjectKey()
	}
	return e.objectKey
}

// workloadOfService 链路里的一个服务落到哪个 K8s 工作负载（不分环境）；没有快照或认不出为空串
func workloadOfService(snap *cluster.ClusterSnapshot, namespace, service string) string {
	if snap == nil || namespace == "" {
		return ""
	}
	return serviceresolve.Of(snap).ResolveService(namespace, service).ObjectKey()
}

// peerServiceOf 调用别人那一段出错（不是调用方的问题）时，对端是哪个服务：按调用边同一个函数 serviceresolve.Resolver.ResolvePeer 认。
// 错误分组不带调用方的 K8s 命名空间：短主机名按服务命名空间认
func peerServiceOf(snap *cluster.ClusterSnapshot, g *apm.ErrorGroupStat) (serviceresolve.PeerTarget, bool) {
	if g.Peer == "" || g.Class == apm.ErrorClassClient || snap == nil {
		return serviceresolve.PeerTarget{}, false
	}
	return serviceresolve.Of(snap).ResolvePeer(serviceresolve.PeerCaller{Namespace: g.Namespace, K8sNamespace: g.Namespace}, g.Peer, g.Peer)
}

// isService 这个对象就是链路里的那个服务：同一个命名空间、同名，或按服务名对应规则（serviceresolve.Resolver.ResolveService）
// 认到同一个工作负载（落点的 K8s 命名空间、类型、名字都相同；对象是它的工作负载，或是名字不同的 K8s Service）；没有快照时只按同名。
// 对象是带环境的服务实体、而这个服务的环境不同时不算（同名服务的另一个环境）。
// workload 是这个服务的 workloadOfService（一个服务只认一次，不随比几个对象重算）
func (e *serviceEntity) isService(snap *cluster.ClusterSnapshot, namespace, service, env, workload string) bool {
	if namespace != "" && e.namespace != namespace {
		return false
	}
	if id, ok := aiops.ParseServiceKey(e.entityKey); ok && id.Env != "" && env != "" && id.Env != env {
		return false
	}
	if e.name == service {
		return true
	}
	return workload != "" && e.workload(snap) == workload
}
