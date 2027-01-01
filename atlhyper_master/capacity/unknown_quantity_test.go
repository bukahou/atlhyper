package capacity

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 申请的写法认不出：这一项判不了（no_data），不当成「没写申请」，也不当 0 去算；K8s 认的写法（65536k）照常算
func TestResourceUse_UnknownQuantity(t *testing.T) {
	p := model.DefaultCapacityParams()
	used := &usedAmount{p95: 60e6, max: 62e6}
	if u := resourceUse(container("app", "", "", "64GB", ""), resourceMemory, used, p); u.Verdict != model.RightsizeNoData || u.Request != nil {
		t.Errorf("认不出的申请：%+v", u)
	}
	if u := resourceUse(container("app", "", "", "", ""), resourceMemory, used, p); u.Verdict != model.RightsizeNoRequest {
		t.Errorf("没写申请：%+v", u)
	}
	if u := resourceUse(container("app", "", "", "65536k", ""), resourceMemory, used, p); u.Request == nil || *u.Request != 65_536_000 || u.Verdict != model.RightsizeFine {
		t.Errorf("65536k 是 65.536 MB：%+v", u)
	}
}

// 全部申请的内存占可分配的比例：有一项认不出时合计不知道，不少算
func TestMemoryRequested_UnknownQuantity(t *testing.T) {
	snap := capacitySnapshot()
	if _, allocatable, known := memoryRequested(snap); !known || allocatable <= 0 {
		t.Fatalf("对照：都认得出（可分配 %d、known %v）", allocatable, known)
	}
	snap.Nodes[0].Allocatable.Memory = "64GB"
	if _, _, known := memoryRequested(snap); known {
		t.Error("有一个节点的可分配量认不出，合计应不知道")
	}
	if live := liveOf(snap, model.CapacityForecast{Kind: model.CapacityKindPodSlots}); live != nil {
		t.Errorf("合计不知道时不给实时读数：%+v", live)
	}
}
