package model

import logmodel "AtlHyper/model_v3/log"

// LogServiceFacet 日志页左侧服务分布的一行：一个（服务，环境）这段时间、这组筛选下的条数
type LogServiceFacet struct {
	Service string `json:"service"`
	// Environment 这一行的环境（空串 = 没报环境；旧版 Agent 不分环境，一律空串）
	Environment string `json:"environment"`
	Count       int64  `json:"count"`
	// DistinguishBy 同名的服务在几个环境各一行时这一行靠什么分开（DistinguishSameNames：名字唯一为空串，否则 environment）
	DistinguishBy string `json:"distinguishBy"`
}

// LogServiceFacetsOf Agent 给的服务分布（同序）带上同名时怎么分开；nil 时为空列表
func LogServiceFacetsOf(src []logmodel.ServiceEnvCount) []LogServiceFacet {
	out := make([]LogServiceFacet, len(src))
	ids := make([]ServiceIdentity, len(src))
	for i, c := range src {
		out[i] = LogServiceFacet{Service: c.Service, Environment: c.Environment, Count: c.Count}
		ids[i] = ServiceIdentity{Name: c.Service, Environment: c.Environment}
	}
	for i, d := range DistinguishSameNames(ids) {
		out[i].DistinguishBy = d
	}
	return out
}
