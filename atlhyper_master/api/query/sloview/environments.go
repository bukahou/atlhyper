package sloview

import "AtlHyper/atlhyper_master/shared/model"

// Environments 入口属于哪一组环境（Of：按它背后的服务认，说不出来时为空串）；Only 非空时只要这一组的，
// 说不出是哪一组的一直列着（与事件、探测同一个规矩：藏起来就哪一组里都看不到它）
type Environments struct {
	Of   func(d model.DomainSLOResponseV2) string
	Only string
}

func (e Environments) label(domains []model.DomainSLOResponseV2) []model.DomainSLOResponseV2 {
	out := make([]model.DomainSLOResponseV2, 0, len(domains))
	for _, d := range domains {
		if e.Of != nil && d.EnvGroup == "" { // 只有探测的那几行已经写着
			d.EnvGroup = e.Of(d)
		}
		if e.Only == "" || d.EnvGroup == "" || d.EnvGroup == e.Only {
			out = append(out, d)
		}
	}
	return out
}

// apply 写上每个入口是哪一组环境；只要一组时列表与汇总都只算它们
func (e Environments) apply(a *assessment) {
	a.domains = e.label(a.domains)
	if e.Only == "" {
		return
	}
	a.summary = summarize(a.domains, nil)
	for _, d := range a.domains {
		a.summary.TotalServices += len(d.Services)
	}
}
