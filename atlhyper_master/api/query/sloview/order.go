package sloview

import (
	"cmp"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
)

// sortDomains 要紧的在前：从外面打不开的、没达标的、达标的（各按错误预算剩得少的在前）、数据还太少的、这一轮没采到的、目标窗口里没有请求的；同样的按域名
func sortDomains(domains []model.DomainSLOResponseV2) {
	rank := func(d model.DomainSLOResponseV2) int {
		switch {
		case d.Probe != nil && d.Probe.State == model.ProbeStateDown:
			return 0
		case d.TargetSummary == nil && d.TargetWindowCollected:
			return 5
		case d.TargetSummary == nil:
			return 4
		case d.Status == statusUnknown:
			return 3
		case d.Status == statusHealthy:
			return 2
		}
		return 1
	}
	left := func(d model.DomainSLOResponseV2) float64 {
		if d.ErrorBudgetRemaining == nil {
			return 100
		}
		return *d.ErrorBudgetRemaining
	}
	slices.SortStableFunc(domains, func(a, b model.DomainSLOResponseV2) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(left(a), left(b)), cmp.Compare(a.Domain, b.Domain))
	})
}
