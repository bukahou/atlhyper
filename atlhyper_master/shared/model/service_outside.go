package model

import (
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
)

// ServiceOutside 一个服务跑在外面的哪几台机器上
type ServiceOutside struct {
	Machines []string `json:"machines"` // 登记的名字，按名字排；闲着、主控刚重启时可能不知道，为空数组
}

// OutsideOf 服务列表的这一行跑在外面的哪几台机器上；集群里的为 nil
func OutsideOf(a *apm.APMService, namespace string) *ServiceOutside {
	if !machine.IsOutside(namespace) {
		return nil
	}
	out := &ServiceOutside{Machines: []string{}}
	if a != nil {
		out.Machines = append(out.Machines, a.Machines...)
	}
	return out
}

// OutsideInSnapshot 同 OutsideOf，a 为空或没带的按主控记下的
func OutsideInSnapshot(otel *cluster.OTelSnapshot, a *apm.APMService, ref apm.ServiceRef) *ServiceOutside {
	out := OutsideOf(a, ref.Namespace)
	if out != nil && len(out.Machines) == 0 {
		if known := otel.OutsideServiceOf(ref); known != nil {
			out.Machines = append(out.Machines, known.Machines...)
		}
	}
	return out
}
