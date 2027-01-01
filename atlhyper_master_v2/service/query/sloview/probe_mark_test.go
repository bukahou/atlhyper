package sloview

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 列表里写不写从外面打开的结果：有请求、说得出好坏的网址，只是没填检查地址就不写；一个请求都没有的照旧写
func TestProbeInList(t *testing.T) {
	probe := func(tag string) *model.ProbeItem { return &model.ProbeItem{Tag: tag} }
	for name, c := range map[string]struct {
		status string
		probe  *model.ProbeItem
		want   bool
	}{
		"没填检查地址、请求说得出好坏":    {"healthy", probe(model.ProbeTagUnverified), false},
		"没填检查地址、没达标的也说得出好坏": {"critical", probe(model.ProbeTagUnverified), false},
		"没填检查地址、没有请求":       {"unknown", probe(model.ProbeTagUnverified), true},
		"打不开的一律写":           {"healthy", probe(model.ProbeTagUnreachable), true},
		"刚失败的写":             {"healthy", probe(model.ProbeTagFailing), true},
		"证书快到期的写":           {"healthy", probe(model.ProbeTagCertExpiring), true},
		"从里面连不上的写":          {"healthy", probe(model.ProbeTagInsideBlocked), true},
		"打得开的不写":            {"healthy", probe(model.ProbeTagReachable), false},
		"没有探测的不写":           {"unknown", nil, false},
	} {
		if got := probeInList(&model.DomainSLOResponseV2{Status: c.status, Probe: c.probe}); got != c.want {
			t.Errorf("%s：得到 %v，应为 %v", name, got, c.want)
		}
	}
}
