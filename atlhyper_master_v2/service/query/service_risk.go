package query

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// serviceRiskIndex 按服务取 AIOps 风险。引擎里一个服务只有一个实体：K8s Service 名与链路服务名不同时，
// K8s Service 的实体（选中的 Pod、入口转给它）并到链路名的实体上（ClusterSnapshot.TracedName）；
// 这里按同一个规则找那个实体，页面上用的是链路名还是 K8s 名都一样
type serviceRiskIndex struct {
	snap  *cluster.ClusterSnapshot
	risks map[string]*aiops.EntityRisk
}

func newServiceRiskIndex(snap *cluster.ClusterSnapshot, risks map[string]*aiops.EntityRisk) *serviceRiskIndex {
	return &serviceRiskIndex{snap: snap, risks: risks}
}

// of 服务（链路名或 K8s Service 名）的风险；没有这个实体时为 nil
func (x *serviceRiskIndex) of(namespace, name string) *aiops.EntityRisk {
	return x.risks[serviceEntityKey(x.snap, namespace, name)]
}

// serviceEntityKey 服务在 AIOps 引擎里的实体键（链路名或 K8s Service 名都按引擎的合并规则换成同一个）
func serviceEntityKey(snap *cluster.ClusterSnapshot, namespace, name string) string {
	if snap != nil {
		name = snap.TracedName(namespace, name)
	}
	return aiops.EntityKey(namespace, "service", name)
}
