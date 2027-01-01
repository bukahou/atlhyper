package capacity

import (
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// span 一段采样：Pod 的容器从 first 到 last 有读数
func span(ns, pod, ctr string, cpuP95, memP95MiB float64, first, last string) metrics.ContainerUsage {
	u := use(ns, pod, ctr, cpuP95, memP95MiB, first)
	u.LastAt = last
	return withSampled(u)
}

func itemOf(t *testing.T, rs model.CapacityRightsizing, name string) model.RightsizingItem {
	t.Helper()
	for _, it := range rs.Items {
		if it.Workload.Name == name {
			return it
		}
	}
	t.Fatalf("列表里没有 %s：%+v", name, rs.Items)
	return model.RightsizingItem{}
}

// 两个副本各只有 10 分钟的读数，一段在五天前、一段在最后：首尾跨度 120 小时，实际覆盖只有 20 分钟 ⇒ 不给调低申请的建议，写明覆盖了多少、要多少、差多少
func TestRightsize_LowerNeedsCoverage(t *testing.T) {
	p := model.DefaultCapacityParams()
	usage := []metrics.ContainerUsage{
		span("shop", "catalog-7d9f-aaaaa", "app", 0.15, 300, "2026-11-26T00:00:00Z", "2026-11-26T00:10:00Z"),
		span("shop", "catalog-7d9f-bbbbb", "app", 0.15, 300, "2026-11-30T23:50:00Z", "2026-12-01T00:00:00Z"),
	}
	got := rightsize(indexWorkloads(rightsizeSnapshot()), usage, p, func(string) bool { return true })
	catalog := itemOf(t, got, "catalog")
	if catalog.Suggestion != nil {
		t.Fatalf("覆盖只有 20 分钟，不给调低：%+v", catalog.Suggestion)
	}
	if catalog.Verdict != model.RightsizeOver {
		t.Fatalf("读到的 P95 仍不到申请的一半，判断照写：%s", catalog.Verdict)
	}
	// 按整点小时数：一段在 11-26 00 点那一小时，一段跨 11-30 23 点与 12-01 00 点两个小时 ⇒ 3 小时
	h := catalog.LowerHeld
	if h == nil || h.Reason != model.RightsizingHeldShort || h.CoverageHours != 3 || h.NeedHours != 24 || h.ShortHours != 21 ||
		h.Estimate == nil || h.Estimate.To != 448*mi {
		t.Fatalf("缺多少：%+v", h)
	}
	if catalog.DataHours != 120 {
		t.Fatalf("首尾跨度照旧：%v", catalog.DataHours)
	}
	if got.Rest.Fine != 0 {
		t.Fatalf("没给建议不等于合适：%+v", got.Rest)
	}
}

// 阳性对照：现在的两个副本五天里每个整点小时都有读数（其中一个空闲）⇒ 照旧建议降到 448 MiB；滚动发布时几个 Pod 前后接上，覆盖按并起来的小时算，同样给
func TestRightsize_LowerWithEnoughCoverage(t *testing.T) {
	p := model.DefaultCapacityParams()
	for name, usage := range map[string][]metrics.ContainerUsage{
		"两个副本都五天": {
			span("shop", "catalog-7d9f-aaaaa", "app", 0.15, 310, "2026-11-26T00:00:00Z", "2026-12-01T00:00:00Z"),
			span("shop", "catalog-7d9f-bbbbb", "app", 0.01, 200, "2026-11-26T00:00:00Z", "2026-12-01T00:00:00Z"), // 空闲的副本：读数一直在、用得少
		},
		"滚动发布前后接上": {
			span("shop", "catalog-5c4b-zzzzz", "app", 0.15, 310, "2026-11-26T00:00:00Z", "2026-11-28T00:05:00Z"),
			span("shop", "catalog-7d9f-aaaaa", "app", 0.15, 300, "2026-11-28T00:00:00Z", "2026-12-01T00:00:00Z"),
			span("shop", "catalog-7d9f-bbbbb", "app", 0.15, 300, "2026-11-28T00:00:00Z", "2026-12-01T00:00:00Z"),
		},
	} {
		got := rightsize(indexWorkloads(rightsizeSnapshot()), usage, p, func(string) bool { return true })
		catalog := itemOf(t, got, "catalog")
		if catalog.Suggestion == nil || catalog.Suggestion.Code != model.SuggestLowerRequest || catalog.Suggestion.To != 448*mi || catalog.LowerHeld != nil {
			t.Errorf("%s：%+v %+v", name, catalog.Suggestion, catalog.LowerHeld)
		}
	}
}

// 调高的建议不看覆盖（照旧只看首尾跨度）：CPU 比申请多的，两段各 10 分钟也照给
func TestRightsize_RaiseUnaffectedByCoverage(t *testing.T) {
	p := model.DefaultCapacityParams()
	usage := []metrics.ContainerUsage{
		span("shop", "checkout-6a1b-ccccc", "app", 0.34, 200, "2026-11-26T00:00:00Z", "2026-11-26T00:10:00Z"),
		span("shop", "checkout-6a1b-ddddd", "app", 0.34, 200, "2026-11-30T23:50:00Z", "2026-12-01T00:00:00Z"),
		span("data", "db-0", "db", 0.12, 498, "2026-11-26T00:00:00Z", "2026-11-26T00:10:00Z"),
		span("data", "db-1", "db", 0.12, 498, "2026-11-30T23:50:00Z", "2026-12-01T00:00:00Z"),
	}
	got := rightsize(indexWorkloads(rightsizeSnapshot()), usage, p, func(string) bool { return true })
	checkout := itemOf(t, got, "checkout")
	if checkout.Suggestion == nil || checkout.Suggestion.Code != model.SuggestRaiseRequest || checkout.Suggestion.To != 0.45 || checkout.LowerHeld != nil {
		t.Errorf("调高申请照旧：%+v %+v", checkout.Suggestion, checkout.LowerHeld)
	}
	db := itemOf(t, got, "db")
	if db.Suggestion == nil || db.Suggestion.Code != model.SuggestRaiseLimit {
		t.Errorf("调高上限照旧：%+v", db.Suggestion)
	}
}

// 改版前存下的结果没有 lowerHeld：读出来是空，与改前一样
func TestRightsize_OldStoredResultReadsSame(t *testing.T) {
	old := `{"items":[{"workload":{"kind":"Deployment","namespace":"shop","name":"catalog"},"pods":2,"containers":[],` +
		`"suggestion":{"code":"lower_request","container":"app","resource":"memory","from":1073741824,"to":469762048,"savings":1207959552},` +
		`"verdict":"over","planable":true,"planOpen":false,"dataHours":120}],"rest":{"fine":0,"noData":0},"computedAt":"2026-12-01T00:00:00Z"}`
	var rs model.CapacityRightsizing
	if err := json.Unmarshal([]byte(old), &rs); err != nil {
		t.Fatal(err)
	}
	it := rs.Items[0]
	if it.LowerHeld != nil || it.Suggestion == nil || it.Suggestion.To != 448*mi || it.DataHours != 120 {
		t.Fatalf("%+v", it)
	}
}
