package convert

import (
	"cmp"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// maxFailingOperations 服务详情里失败最多的接口列几个
const maxFailingOperations = 5

// ServiceOperations 一个服务的接口：按 P95 从慢到快的全部，与失败次数最多的几个。
// 收到的请求不够判延迟的（与判服务慢不慢同一个数，按真正收到的算）排在后面：只来过一两次的，P95 就是那一两次
func ServiceOperations(rows []apm.OperationStats) (all, failing []model.ServiceOperation) {
	all, failing = make([]model.ServiceOperation, 0, len(rows)), []model.ServiceOperation{}
	for i := range rows {
		o := &rows[i]
		row := model.ServiceOperation{Name: o.OperationName, Requests: apm.Estimated(o.SpanCount, o.Weight), Failed: apm.Estimated(o.ErrorCount, o.Weight),
			RPS: o.RPS, ErrorPct: errorPercent(1 - o.SuccessRate), P50Ms: o.P50Ms, P95Ms: o.P95Ms, P99Ms: o.P99Ms,
			FewRequests: o.SpanCount < aiops.MinServiceRequests}
		all = append(all, row)
		if row.Failed > 0 {
			failing = append(failing, row)
		}
	}
	slices.SortStableFunc(all, func(a, b model.ServiceOperation) int {
		if a.FewRequests != b.FewRequests {
			if a.FewRequests {
				return 1
			}
			return -1
		}
		return cmp.Compare(b.P95Ms, a.P95Ms)
	})
	slices.SortStableFunc(failing, func(a, b model.ServiceOperation) int {
		return cmp.Or(cmp.Compare(b.Failed, a.Failed), cmp.Compare(b.ErrorPct, a.ErrorPct), strings.Compare(a.Name, b.Name))
	})
	return all, failing[:min(len(failing), maxFailingOperations)]
}
