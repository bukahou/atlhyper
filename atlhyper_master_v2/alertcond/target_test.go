package alertcond

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakeBriefs map[string]*model.ErrorGroupBrief

func (f fakeBriefs) GroupBrief(_ context.Context, _, fp string) (*model.ErrorGroupBrief, bool, error) {
	b, ok := f[fp]
	return b, ok, nil
}

// 条件盯一种错误：写出是哪一种（服务、类型、操作）；条件删除后是 Deleted，不是条件开的为 nil
func TestDescribeTargetErrorGroup(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.svc.SetErrorBriefs(fakeBriefs{fpTimeout: {Fingerprint: fpTimeout, Service: "checkout", Namespace: "shop", Type: "TimeoutError", Operation: "POST /api/pay"}})
	c, err := h.svc.Create(ctx, errorInput("error_group.count_15m", 3), "alice")
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.svc.DescribeTarget(ctx, c.ID)
	if err != nil || v.Kind != model.ConditionTargetErrorGroup || v.Name != fpTimeout || v.ErrorGroup == nil ||
		v.ErrorGroup.Service != "checkout" || v.ErrorGroup.Operation != "POST /api/pay" || v.ErrorGroup.Type != "TimeoutError" {
		t.Fatalf("盯的错误：%+v %+v %v", v, v.ErrorGroup, err)
	}
	if got := DescribeIncidentTarget(ctx, h.svc, database.IncidentSourceDetected, c.ID); got != nil {
		t.Errorf("不是条件开的：%+v", got)
	}
	if err := h.svc.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.DescribeTarget(ctx, c.ID); !errors.Is(err, model.ErrConditionNotFound) {
		t.Errorf("删除后：%v", err)
	}
	if got := DescribeIncidentTarget(ctx, h.svc, database.IncidentSourceCondition, c.ID); got == nil || !got.Deleted {
		t.Errorf("条件已删除：%+v", got)
	}
}

// 错误分组反查「哪起事件在盯它」：盯这个指纹的条件开的、还没关闭的事件
func TestWatchingIncidents(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	c, err := h.svc.Create(ctx, errorInput("error_group.count_15m", 3), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.sink.open = append(h.sink.open, &aiops.Incident{ID: "inc-0000000000000009", ClusterID: "c1", Source: database.IncidentSourceCondition, ConditionID: c.ID, State: aiops.StateIncident})
	got, err := h.svc.WatchingIncidents(ctx, "c1")
	if err != nil || got[fpTimeout] != "inc-0000000000000009" {
		t.Errorf("反查：%v %v", got, err)
	}
}
