package handler

import "AtlHyper/model_v3/cluster"

// ServiceSeen 快照里见没见过这个链路服务名：最近 15 分钟的服务清单、7 天里在链路里见过的（服务 → 工作负载、服务的环境）、
// 接入体检查过的，任一处有就算。按服务名下发 Agent 现查的接口先核对它，没见过的名字不下发（每个新名字都是一条新指令）
func ServiceSeen(otel *cluster.OTelSnapshot, name string) bool {
	if otel == nil || name == "" {
		return false
	}
	for _, s := range otel.APMServices {
		if s.Name == name {
			return true
		}
	}
	for _, s := range otel.ServiceWorkloads {
		if s.Service == name {
			return true
		}
	}
	for _, s := range otel.KnownServiceEnvs {
		if s.Name == name {
			return true
		}
	}
	if otel.Conformance != nil {
		for _, s := range otel.Conformance.Services {
			if s.Name == name {
				return true
			}
		}
	}
	return false
}
