package sloview

import (
	"context"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	slomodel "AtlHyper/model_v3/slo"
)

// 从外面打不开的、没达标的在最前（预算剩得少的在前），达标的里预算快用完的在前；数据还太少的不混在没达标的里；没有数据的在最后，其中没采到的在没有请求的前面
func TestSortDomains_WorstFirst(t *testing.T) {
	left := func(v float64) *float64 { return &v }
	seen := &model.SLOMetrics{TotalRequests: 10}
	entry := func(host, status string, m *model.SLOMetrics, collected bool, remaining *float64) model.DomainSLOResponseV2 {
		return model.DomainSLOResponseV2{Domain: host, Status: status, TargetSummary: m, TargetWindowCollected: collected, ErrorBudgetRemaining: remaining}
	}
	domains := []model.DomainSLOResponseV2{
		entry("a-quiet", statusUnknown, nil, true, nil),
		entry("b-full", "healthy", seen, true, left(100)),
		entry("c-missing", statusUnknown, nil, false, nil),
		entry("d-tight", "healthy", seen, true, left(24)),
		entry("e-over", "critical", seen, true, left(-40)),
		entry("f-warning", "warning", seen, true, left(12)),
		entry("g-slow", "critical", seen, true, left(80)), // 预算还多，延迟没达标
		entry("h-full", "healthy", seen, true, left(100)),
		entry("i-early", statusUnknown, seen, true, nil), // 数据还太少，不下结论
		entry("j-down", "healthy", seen, true, left(100)),
	}
	domains[len(domains)-1].Probe = &model.ProbeItem{State: model.ProbeStateDown} // 从外面打不开
	domains[0].Probe = &model.ProbeItem{State: model.ProbeStateFailing}           // 刚失败一次，还不算
	sortDomains(domains)
	got := []string{}
	for _, d := range domains {
		got = append(got, d.Domain)
	}
	if want := []string{"j-down", "e-over", "f-warning", "g-slow", "d-tight", "b-full", "h-full", "i-early", "c-missing", "a-quiet"}; !slices.Equal(got, want) {
		t.Errorf("顺序 %v\nwant %v", got, want)
	}
}

// 接口给出去的就是排好的：有请求的在前，没有请求的在最后（按域名排是反过来的）
func TestDomains_Sorted(t *testing.T) {
	resp, err := Domains(context.Background(), fallbackSource(), "c1", slomodel.DefaultWindow, Environments{})
	if err != nil || len(resp.Domains) != 2 || resp.Domains[0].Domain != "shop.example.com" || resp.Domains[1].Domain != "quiet.example.com" {
		t.Fatalf("%+v %v", resp.Domains, err)
	}
}
