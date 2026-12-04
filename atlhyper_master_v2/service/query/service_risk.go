package query

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// serviceRiskIndex 按服务取 AIOps 风险。AIOps 的服务实体有两种来源：K8s Service 名与链路服务名，名字不同时是两个实体
// （K8s Service 那个连着 Pod，链路名那个带着请求的指标）。这里按 ClusterSnapshot.ResolveService 把认到同一个工作负载的
// K8s Service 实体与服务自己的实体一起看，取风险最高的那个（一样高时取有自己异常信号的）
type serviceRiskIndex struct {
	snap       *cluster.ClusterSnapshot
	risks      map[string]*aiops.EntityRisk
	byWorkload map[string][]string // 命名空间/类型/名字 → 认到这个工作负载的 K8s Service 实体键
}

func newServiceRiskIndex(snap *cluster.ClusterSnapshot, risks map[string]*aiops.EntityRisk) *serviceRiskIndex {
	x := &serviceRiskIndex{snap: snap, risks: risks, byWorkload: map[string][]string{}}
	if snap == nil {
		return x
	}
	for i := range snap.Services {
		s := &snap.Services[i]
		if !isK8sService(s) {
			continue
		}
		ns, name := s.Summary.Namespace, s.Summary.Name
		if k := snap.ResolveService(ns, name).WorkloadKey(); k != "" {
			x.byWorkload[ns+"/"+k] = append(x.byWorkload[ns+"/"+k], aiops.EntityKey(ns, "service", name))
		}
	}
	return x
}

// of 服务（链路名或 K8s Service 名）的风险；两种实体都没有时为 nil
func (x *serviceRiskIndex) of(namespace, name string) *aiops.EntityRisk {
	best := x.risks[aiops.EntityKey(namespace, "service", name)]
	if x.snap == nil {
		return best
	}
	k := x.snap.ResolveService(namespace, name).WorkloadKey()
	if k == "" {
		return best
	}
	for _, key := range x.byWorkload[namespace+"/"+k] {
		if r := x.risks[key]; r != nil && riskBefore(r, best) {
			best = r
		}
	}
	return best
}

// riskBefore a 比 b 更要紧：b 为空、风险更高、一样高时 a 有自己的异常信号而 b 没有
func riskBefore(a, b *aiops.EntityRisk) bool {
	if b == nil {
		return true
	}
	if a.RFinal != b.RFinal {
		return a.RFinal > b.RFinal
	}
	return len(a.Signals) > 0 && len(b.Signals) == 0
}
