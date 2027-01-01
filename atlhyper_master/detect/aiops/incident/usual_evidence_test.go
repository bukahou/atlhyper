package incident

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 同一类证据里既有「比平时差」又有硬线的：几个数与原因留着，主证据也带着；请求少了是单独一类
func TestBuildEvidence_KeepsUsualNumbers(t *testing.T) {
	at := time.Date(2026, 12, 20, 2, 30, 0, 0, time.UTC)
	now := 21.0
	usual := &aiops.WorseThanUsual{Unit: aiops.UsualPercent, Now: &now, Days: 7, Since: at.Add(-20 * time.Minute)}
	rows := []*database.AIOpsIncidentSignal{
		{EntityKey: "shop/service/checkout", Metric: aiops.MetricAPMHighErrorRate, FirstSeen: at, LastSeen: at, Hits: 1, MaxScore: 0.75, Detail: "错误率 21.0%"},
		{EntityKey: "shop/service/checkout", Metric: aiops.MetricSustainedErrorRate, FirstSeen: at, LastSeen: at, Hits: 1, MaxScore: 0.72, Reason: aiops.ReasonAboveUsual, UsualJSON: usual.JSON()},
		{EntityKey: "shop/service/checkout", Metric: aiops.MetricSustainedRequestDrop, FirstSeen: at, LastSeen: at, Hits: 1, MaxScore: 0.6, Reason: aiops.ReasonNoRequests},
	}
	got := BuildEvidence(rows)
	if len(got) != 2 || got[0].Signal != aiops.SignalAPMErrors || got[0].Reason != aiops.ReasonAboveUsual || got[0].Usual == nil || *got[0].Usual.Now != 21 || got[0].Hits != 2 {
		t.Fatalf("证据：%+v", got)
	}
	if got[1].Signal != aiops.SignalRequestDrop || got[1].Reason != aiops.ReasonNoRequests || got[1].Usual != nil {
		t.Errorf("请求少了：%+v", got[1])
	}
	risk := &aiops.SubjectRisk{Members: []*aiops.EntityRisk{{EntityKey: "shop/service/checkout", RLocal: 0.6, Signals: []aiops.RiskSignal{
		{Metric: aiops.MetricSustainedErrorRate, Score: 0.6, Reason: aiops.ReasonAboveUsual, Usual: usual}}}}}
	if p := ProblemOf(risk); p == nil || p.Usual == nil || aiops.ProblemLabel(p.Signal, p.Reason) != "链路错误率升高（比平时高很多，一直没降）" {
		t.Errorf("问题：%+v", p)
	}
}
