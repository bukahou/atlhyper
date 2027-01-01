package insight

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// 最近 7 天有失联关闭的：不说「都已恢复」，说其中几起因失联关闭、不知道有没有恢复；平均恢复时间只数已恢复的
func TestIncidentsInsight_LostClosed(t *testing.T) {
	mttr := 540.0
	got := incidentsInsight(&model.IncidentsOverview{Last7d: 4, MTTRSeconds: &mttr, MTTR: model.RecoveryBasis{Closed: 2, Recovering: 1, Lost: 1}})
	if got.Headline.Code != phrases.CodeIncidentsCalmLost || got.Headline.Params["count"] != 4 || got.Headline.Params["lost"] != 1 {
		t.Errorf("有失联关闭的：%+v", got.Headline)
	}
	if len(got.Detail) != 1 || got.Detail[0].Code != phrases.CodeIncidentsMTTR || got.Detail[0].Params["count"] != 3 {
		t.Errorf("平均恢复只数已恢复的 3 起：%+v", got.Detail)
	}
	// 只有失联关闭的：没有平均恢复时间那一句
	if only := incidentsInsight(&model.IncidentsOverview{Last7d: 1, MTTR: model.RecoveryBasis{Lost: 1}}); only.Headline.Code != phrases.CodeIncidentsCalmLost || len(only.Detail) != 0 {
		t.Errorf("只有失联关闭的：%+v", only)
	}
	// 对照：没有失联关闭的与改前相同
	if calm := incidentsInsight(&model.IncidentsOverview{Last7d: 3, MTTRSeconds: &mttr, MTTR: model.RecoveryBasis{Closed: 3}}); calm.Headline.Code != phrases.CodeIncidentsCalm || calm.Headline.Params["count"] != 3 {
		t.Errorf("没有失联关闭的：%+v", calm.Headline)
	}
}
