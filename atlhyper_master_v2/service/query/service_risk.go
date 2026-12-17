package query

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// serviceRiskIndex 按服务取 AIOps 风险。引擎里一个服务只有一个实体：K8s Service 名与链路服务名不同时，
// K8s Service 的实体（选中的 Pod、入口转给它）并到链路名的实体上（ClusterSnapshot.TracedName）；
// 这里按同一个规则找那个实体，页面上用的是链路名还是 K8s 名都一样。实体键带环境（aiops.ServiceID）
type serviceRiskIndex struct {
	snap  *cluster.ClusterSnapshot
	keys  *aiops.ServiceKeyIndex
	risks map[string]*aiops.EntityRisk
}

func newServiceRiskIndex(snap *cluster.ClusterSnapshot, risks map[string]*aiops.EntityRisk) *serviceRiskIndex {
	return &serviceRiskIndex{snap: snap, keys: serviceKeyIndexOf(snap), risks: risks}
}

// of 服务（链路名或 K8s Service 名）在环境 env 里的风险（env 为 nil = 不知道哪个环境：这一轮只有一个环境时就是它）；没有这个实体时为 nil
func (x *serviceRiskIndex) of(namespace, name string, env *string) *aiops.EntityRisk {
	return x.risks[serviceKeyWith(x.snap, x.keys, namespace, name, env)]
}

// serviceKeyIndexOf 快照的服务清单建的（命名空间，服务名）→ 环境的索引
func serviceKeyIndexOf(snap *cluster.ClusterSnapshot) *aiops.ServiceKeyIndex {
	var rows []apm.APMService
	if snap != nil && snap.OTel != nil {
		rows = snap.OTel.APMServices
	}
	return aiops.NewServiceKeyIndex(rows)
}

// serviceEntityKey 服务在 AIOps 引擎里的实体键（链路名或 K8s Service 名都按引擎的合并规则换成同一个；env 规则同 serviceRiskIndex.of）
func serviceEntityKey(snap *cluster.ClusterSnapshot, namespace, name string, env *string) string {
	return serviceKeyWith(snap, serviceKeyIndexOf(snap), namespace, name, env)
}

func serviceKeyWith(snap *cluster.ClusterSnapshot, keys *aiops.ServiceKeyIndex, namespace, name string, env *string) string {
	if snap != nil {
		name = snap.TracedName(namespace, name)
	}
	if env != nil {
		return aiops.ServiceKey(namespace, name, *env)
	}
	return keys.Key(namespace, name)
}
