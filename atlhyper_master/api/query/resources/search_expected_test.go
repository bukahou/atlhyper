package resources

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 搜索结果：进行中的计划内中断不标红、副标题里带「计划内」；转成正常故障后与别的事件一样
func TestExpected_SearchTone(t *testing.T) {
	overdue := time.Date(2026, 1, 5, 3, 12, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		expected *aiops.IncidentExpected
		tone     string
		planned  string
	}{
		"正常故障":   {nil, "crit", "false"},
		"计划内":    {&aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout}, "", "true"},
		"转成正常故障": {&aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout, OverdueAt: &overdue}, "crit", "false"},
	} {
		h := incidentHit(&aiops.Incident{ID: "inc-1", State: aiops.StateIncident, Severity: "critical", SubjectName: "web", Expected: c.expected})
		if h.Tone != c.tone || h.Subtitle.Params["expected"] != c.planned {
			t.Errorf("%s：颜色 %q、计划内 %q，要 %q、%q", name, h.Tone, h.Subtitle.Params["expected"], c.tone, c.planned)
		}
	}
}
