package convert

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

func operationNames(rows []model.ServiceOperation) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Name)
	}
	return out
}

// 最慢的看 P95，请求不到 aiops.MinServiceRequests 个的不参与、排在后面；失败最多的看失败了几次，不看占比；没有失败的不列。数与链路页的接口清单一样
func TestServiceOperations(t *testing.T) {
	row := func(name string, count, failed int64, p95 float64) apm.OperationStats {
		return apm.OperationStats{ServiceName: "shop-api", OperationName: name, SpanCount: count, ErrorCount: failed, SuccessRate: 1 - float64(failed)/float64(count), P95Ms: p95}
	}
	rows := []apm.OperationStats{row("GET /a", 1000, 30, 20), row("GET /b", 10, 5, 90), row("GET /c", 500, 0, 300), row("GET /d", 90_000, 1, 5)}
	rows[1].Weight = 2
	all, failing := ServiceOperations(rows)
	if got := operationNames(all); !slices.Equal(got, []string{"GET /c", "GET /a", "GET /d", "GET /b"}) {
		t.Errorf("最慢的在前，请求太少的在后面：%v", got)
	}
	for _, o := range all {
		if o.FewRequests != (o.Name == "GET /b") { // 看真正收到的 10 个，不看按比例折算出来的 20 个
			t.Errorf("请求太少的标记：%+v", o)
		}
	}
	if got := operationNames(failing); !slices.Equal(got, []string{"GET /a", "GET /b", "GET /d"}) {
		t.Errorf("失败次数多的在前：%v", got)
	}
	if b := failing[1]; b.Requests != 20 || b.Failed != 10 || b.ErrorPct != 50 {
		t.Errorf("按比例折算：%+v", b)
	}
	listed := TraceOperations(rows, apm.ServiceScope{}, nil, nil, "p95").Operations
	for _, o := range listed {
		i := slices.IndexFunc(all, func(a model.ServiceOperation) bool { return a.Name == o.Name })
		if i < 0 || o.Requests != all[i].Requests || o.ErrorPct != all[i].ErrorPct || o.P95Ms != all[i].P95Ms {
			t.Errorf("与链路页不一样：%+v %+v", o, all)
		}
	}
	if d := failing[2]; d.ErrorPct == 0 {
		t.Errorf("失败过就不能写成 0：%+v", d)
	}
	var many []apm.OperationStats
	for _, n := range []string{"1", "2", "3", "4", "5", "6"} {
		many = append(many, row(n, 10, 1, 1))
	}
	if _, failing = ServiceOperations(many); len(failing) != maxFailingOperations {
		t.Errorf("列了 %d 个", len(failing))
	}
}
