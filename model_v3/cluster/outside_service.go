package cluster

import (
	"time"

	"AtlHyper/model_v3/apm"
)

// OutsideService 跑在外面的机器上的一个服务（命名空间见 machine.OutsideNamespaceOf）。主控按收到过的记着，闲下来的也在
type OutsideService struct {
	apm.ServiceRef
	Machines []string  // 最近跑在哪几台上，按名字排；主控重启之后、还没有新请求时不知道，为空
	LastSeen time.Time // 最近一次有请求
	// MachineQuiet 它跑着的机器里有没有声音了的：请求没了是那台机器的事，不另说这个服务
	MachineQuiet bool
}

// OutsideServiceOf 外面的机器上的这个服务；不是外面的、没见过的为 nil
func (o *OTelSnapshot) OutsideServiceOf(ref apm.ServiceRef) *OutsideService {
	if o == nil {
		return nil
	}
	for i := range o.OutsideServices {
		if o.OutsideServices[i].ServiceRef == ref {
			return &o.OutsideServices[i]
		}
	}
	return nil
}
