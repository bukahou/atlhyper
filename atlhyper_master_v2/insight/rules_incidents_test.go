package insight

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
)

func TestIncidentsInsight(t *testing.T) {
	mttr := 540.0
	active := incidentsInsight(&model.IncidentsOverview{Active: 1, ActiveFirst: &model.IncidentRefSummary{ID: "inc-1", SubjectName: "checkout"}, Recurring: []model.SubjectCount{{Name: "inventory-db-0", Count: 3}}})
	if active.Headline.Code != CodeIncidentsActive || active.Tone != model.ToneCrit || len(active.Actions) != 1 || active.Actions[0].Target.Ref != "inc-1" || len(active.Detail) != 1 {
		t.Errorf("有进行中的：%+v", active)
	}
	calm := incidentsInsight(&model.IncidentsOverview{Last7d: 6, MTTRSeconds: &mttr, Recurring: []model.SubjectCount{{Name: "x", Count: 1}}})
	if calm.Headline.Code != CodeIncidentsCalm || calm.Tone != model.ToneOK || len(calm.Detail) != 1 || calm.Detail[0].Params["minutes"] != 9.0 {
		t.Errorf("没有进行中的（只出现一次的不提）：%+v", calm)
	}
	if quiet := incidentsInsight(&model.IncidentsOverview{}); quiet.Headline.Code != CodeIncidentsQuietWeek {
		t.Errorf("7 天没有事件：%+v", quiet)
	}
}
