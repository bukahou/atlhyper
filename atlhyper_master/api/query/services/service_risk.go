package services

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model/cluster"
)

// serviceRiskIndex 按服务取 AIOps 风险。引擎里一个服务只有一个实体：K8s Service 名与链路服务名不同时，
// K8s Service 的实体（选中的 Pod、入口转给它）并到链路名的实体上（ClusterSnapshot.TracedName）；
// 这里按同一个规则找那个实体，页面上用的是链路名还是 K8s 名都一样。实体键带环境（aiops.ServiceID）
type serviceRiskIndex struct {
	resolver serviceresolve.Resolver // 一个页面里每个服务都要反查一次：落点只算一遍
	keys     *aiops.ServiceKeyIndex
	risks    map[string]*aiops.EntityRisk
}

func newServiceRiskIndex(snap *cluster.ClusterSnapshot, risks map[string]*aiops.EntityRisk) *serviceRiskIndex {
	return &serviceRiskIndex{resolver: serviceresolve.Of(snap).ForMany(), keys: serviceKeyIndexOf(snap), risks: risks}
}

// of 服务（链路名或 K8s Service 名）在环境 env 里的风险（env 为 nil = 不知道哪个环境：这一轮只有一个环境时就是它）；没有这个实体时为 nil
func (x *serviceRiskIndex) of(namespace, name string, env *string) *aiops.EntityRisk {
	return x.risks[serviceKeyWith(x.resolver, x.keys, namespace, name, env)]
}

// serviceKeyIndexOf 快照的服务清单建的（命名空间，服务名）→ 环境的索引
func serviceKeyIndexOf(snap *cluster.ClusterSnapshot) *aiops.ServiceKeyIndex {
	if snap == nil {
		return aiops.ServiceKeyIndexOf(nil)
	}
	return aiops.ServiceKeyIndexOf(snap.OTel)
}

// serviceEntityKey 服务在 AIOps 引擎里的实体键（链路名或 K8s Service 名都按引擎的合并规则换成同一个；env 规则同 serviceRiskIndex.of）
func serviceEntityKey(snap *cluster.ClusterSnapshot, namespace, name string, env *string) string {
	return serviceKeyWith(serviceresolve.Of(snap), serviceKeyIndexOf(snap), namespace, name, env)
}

// serviceKeyWith 见 serviceEntityKey：K8s Service 名按 K8s 落点反查成链路里的服务身份（服务的命名空间可以与 K8s 命名空间不同，
// 与引擎并实体的 ServiceKeyIndex.K8sServiceKey 同一条：反查认出了环境就用它，否则按这一轮的环境、几个时按 K8s 落点认）；
// 本来就是链路服务的（反查回它自己）照旧按这一轮的环境认
func serviceKeyWith(resolver serviceresolve.Resolver, keys *aiops.ServiceKeyIndex, namespace, name string, env *string) string {
	names := aiops.ServiceEntityNames{}
	if resolver.ClusterSnapshot != nil {
		if id, ok := resolver.TracedIdentityOf(namespace, name); ok && (id.Namespace != namespace || id.Name != name) {
			names[namespace+"/"+name] = id
		}
	}
	if env != nil {
		id := names.IdentityOf(namespace, name)
		return aiops.ServiceKey(id.Namespace, id.Name, *env)
	}
	if len(names) == 0 {
		return keys.Key(namespace, name)
	}
	return keys.K8sServiceKey(names, namespace, name)
}
