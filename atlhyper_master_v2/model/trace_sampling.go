package model

import (
	"math"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// TraceSampling 应用只送来一部分链路时的说明
type TraceSampling struct {
	Percent float64 `json:"percent"` // 送来约百分之几
	// Scaled 比例写在链路里：请求数、失败数已经乘回去了。为假 = 是与应用自己数的请求对出来的，页面上的请求数是收到的，比真的少
	Scaled bool `json:"scaled"`
}

// SamplingOf 一个服务的链路是不是只送来一部分；全送的、看不出来的为 nil。weight 见 apm.APMService.Weight
func SamplingOf(weight float64, metered *apm.MeteredRequests) *TraceSampling {
	if weight > 1 {
		return &TraceSampling{Percent: roundPercent(100 / weight), Scaled: true}
	}
	if percent, partly := metered.PartlySent(); partly {
		return &TraceSampling{Percent: roundPercent(percent)}
	}
	return nil
}

// roundPercent 十以上的取整，小的留一位
func roundPercent(v float64) float64 {
	if v >= 10 {
		return math.Round(v)
	}
	return max(math.Round(v*10)/10, 0.1)
}

// MeteredIndex 各服务自己数的请求与收到的链路（接入体检那一份里的）
type MeteredIndex map[apm.ServiceRef]*apm.MeteredRequests

func MeteredIndexOf(otel *cluster.OTelSnapshot) MeteredIndex {
	out := MeteredIndex{}
	if otel == nil || otel.Conformance == nil {
		return out
	}
	for i := range otel.Conformance.Services {
		s := &otel.Conformance.Services[i]
		out[apm.ServiceRef{Namespace: s.Namespace, Name: s.Name, Environment: s.Environment}] = s.Metered
	}
	return out
}

// SamplingOf 这一行的链路是不是只送来一部分
func (m MeteredIndex) SamplingOf(a *apm.APMService) *TraceSampling {
	if a == nil {
		return nil
	}
	return SamplingOf(a.Weight, m[a.Ref()])
}

// TimesOf 送来百分之几 → 真的是收到的几倍；十倍以上取整
func TimesOf(percent float64) float64 {
	times := 100 / max(percent, 0.01)
	if times >= 10 {
		return math.Round(times)
	}
	return math.Round(times*10) / 10
}
