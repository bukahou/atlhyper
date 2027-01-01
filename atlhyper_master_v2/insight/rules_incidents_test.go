package insight

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

func TestIncidentsInsight(t *testing.T) {
	mttr := 540.0
	active := incidentsInsight(&model.IncidentsOverview{Active: 1, ActiveFirst: &model.IncidentRefSummary{ID: "inc-1", SubjectName: "checkout"}, Recurring: []model.SubjectCount{{Name: "inventory-db-0", Count: 3}}})
	if active.Headline.Code != phrases.CodeIncidentsActive || active.Tone != model.ToneCrit || len(active.Actions) != 1 || active.Actions[0].Target.Ref != "inc-1" || len(active.Detail) != 1 {
		t.Errorf("有进行中的：%+v", active)
	}
	calm := incidentsInsight(&model.IncidentsOverview{Last7d: 6, MTTRSeconds: &mttr, MTTR: model.RecoveryBasis{Closed: 2, Recovering: 3}, Recurring: []model.SubjectCount{{Name: "x", Count: 1}}})
	// 平均恢复时间带上算了几起（已关闭的 + 恢复观察中的）
	// 还有 3 起在恢复观察：不说「都已恢复」，说风险都已回落、几起还在观察
	if calm.Headline.Code != phrases.CodeIncidentsCalmRecovering || calm.Headline.Params["recovering"] != 3 || calm.Tone != model.ToneOK || len(calm.Detail) != 1 || calm.Detail[0].Params["mttrSeconds"] != 540.0 || calm.Detail[0].Params["count"] != 5 {
		t.Errorf("没有进行中的（只出现一次的不提）：%+v", calm)
	}
	// 对照：都已关闭（观察期满）时照旧说都已恢复
	if closed := incidentsInsight(&model.IncidentsOverview{Last7d: 2, MTTRSeconds: &mttr, MTTR: model.RecoveryBasis{Closed: 2}}); closed.Headline.Code != phrases.CodeIncidentsCalm {
		t.Errorf("都已关闭：%+v", closed.Headline)
	}
	if quiet := incidentsInsight(&model.IncidentsOverview{}); quiet.Headline.Code != phrases.CodeIncidentsQuietWeek {
		t.Errorf("7 天没有事件：%+v", quiet)
	}
}

// 进行中的每一起都有一个「查看」按钮（写主体名）；挂在源头下的说一句在哪一起下面；有几起已回落在确认也说一句
func TestIncidentsInsight_EveryActiveLinked(t *testing.T) {
	ov := &model.IncidentsOverview{Active: 2, ActiveFirst: &model.IncidentRefSummary{ID: "inc-2", SubjectName: "gateway"},
		ActiveList: []model.ActiveIncidentRef{
			{ID: "inc-2", SubjectName: "gateway", RootIncidentID: "inc-1", RootSubjectName: "favorite"},
			{ID: "inc-3", SubjectName: "media", Clearing: true},
		}}
	got := incidentsInsight(ov)
	if len(got.Actions) != 2 {
		t.Fatalf("每一起一个按钮：%+v", got.Actions)
	}
	for i, want := range []struct{ ref, name string }{{"inc-2", "gateway"}, {"inc-3", "media"}} {
		if a := got.Actions[i]; a.Code != phrases.ActionViewIncident || a.Target.Ref != want.ref || a.Target.Name != want.name {
			t.Errorf("第 %d 个按钮：%+v", i, a)
		}
	}
	codes := map[string]map[string]any{}
	for _, p := range got.Detail {
		codes[p.Code] = p.Params
	}
	if p := codes[phrases.CodeIncidentsMember]; p == nil || p["subject"] != "gateway" || p["root"] != "favorite" {
		t.Errorf("挂在源头下：%+v", got.Detail)
	}
	if p := codes[phrases.CodeIncidentsClearing]; p == nil || p["count"] != 1 {
		t.Errorf("已回落在确认：%+v", got.Detail)
	}
}
