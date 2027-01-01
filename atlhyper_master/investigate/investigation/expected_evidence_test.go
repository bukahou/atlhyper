package investigation

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 给模型看的材料：以前出过的事件不含计划内的；同时段的照列、标明是计划内的中断
func TestExpected_InEvidence(t *testing.T) {
	inc := makeTestIncident()
	overdueAt := inc.StartedAt
	list := []*database.AIOpsIncident{
		{ID: "old-planned", ExpectedKind: aiops.ExpectedKindRollout, ExpectedLabel: "web"},
		{ID: "old-overdue", ExpectedKind: aiops.ExpectedKindRollout, ExpectedOverdueAt: &overdueAt},
		{ID: "old-normal"},
	}
	repo := &mockIncidentRepo{incident: inc, entities: makeTestEntities(), timeline: makeTestTimeline(), byEntity: list}
	e := &sources{incidentRepo: repo, reportRepo: &reportsByIncident{}}
	ev, err := e.assembleIncidentContext(context.Background(), inc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.historical) != 2 || ev.historical[0].ID != "old-overdue" || len(list) != 3 || list[0].ID != "old-planned" {
		t.Errorf("历史去掉计划内的、不动原来的列表：%d", len(ev.historical))
	}
	if got := concurrentLine(list[0]); !strings.Contains(got, "计划内的中断（正在发布 web），不是故障") {
		t.Errorf("同时段的标明：%s", got)
	}
	if got := concurrentLine(list[1]); strings.Contains(got, "计划内") {
		t.Errorf("转过的不标：%s", got)
	}
}
