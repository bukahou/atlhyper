package aiops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
)

type overviewStub struct {
	service.Query
	out *model.IncidentsOverview
	loc *time.Location
}

func (s *overviewStub) GetIncidentsOverview(_ context.Context, _ string, loc *time.Location, _ time.Time) (*model.IncidentsOverview, error) {
	s.loc = loc
	return s.out, nil
}

func TestIncidentsOverview_Responses(t *testing.T) {
	mttr, prev := 540.0, 720.0
	median := int64(360)
	full := &model.IncidentsOverview{TZ: "Asia/Tokyo", Active: 1, Known7d: 2, MedianSeconds: &median, Common: &model.CommonIncident{Kind: "slow", Count: 2},
		ActiveFirst: &model.IncidentRefSummary{ID: "inc-1", SubjectName: "checkout", Severity: "critical"},
		ActiveLead:  &model.ActiveLead{ID: "inc-0", SubjectName: "db", Severity: "high", Via: model.ActiveLeadViaRoot, Impacted: 2, ImpactedActive: 1, CoGroupOthers: 0},
		ActiveList:  []model.ActiveIncidentRef{{ID: "inc-1", SubjectName: "checkout", Clearing: true, RootIncidentID: "inc-0", RootSubjectName: "db"}},
		Last7d:      6, Last7dSevere: 1, SevereFrom: "high", MTTRSeconds: &mttr, MTTRPrevWeekSeconds: &prev,
		MTTR:         model.RecoveryBasis{WindowDays: 7, Measure: model.RecoveryMeasureToRecovery, Closed: 2, Recovering: 3, Ongoing: 1},
		MTTRPrevWeek: model.RecoveryBasis{WindowDays: 7, Measure: model.RecoveryMeasureToRecovery, Closed: 4},
		Recurring:    []model.SubjectCount{{EntityKey: "data/pod/inventory-db-0", Name: "inventory-db-0", Count: 3}},
		Daily:        []model.IncidentDay{{Day: "2026-11-30", Warning: 1, Critical: 1}}}
	for name, c := range map[string]struct {
		query string
		out   *model.IncidentsOverview
		code  int
	}{
		"成功":           {"cluster_id=c1&tz=Asia%2FTokyo", full, http.StatusOK},
		"时区不认识":        {"cluster_id=c1&tz=Mars%2FBase", full, http.StatusBadRequest},
		"缺 cluster_id": {"", full, http.StatusBadRequest},
		"AIOps 没开":     {"cluster_id=c1", nil, http.StatusNotFound},
	} {
		if c.out != nil {
			since := "2026-01-09T10:00:00Z"
			c.out.WatchedSince = &since
		}
		stub := &overviewStub{out: c.out}
		rec := httptest.NewRecorder()
		NewAIOpsIncidentHandler(stub).Overview(rec, httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/overview?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if name == "成功" {
			if stub.loc == nil || stub.loc.String() != "Asia/Tokyo" {
				t.Errorf("时区要交下去：%v", stub.loc)
			}
			contract.AssertResponse(t, http.MethodGet, "/api/v2/aiops/incidents/overview", http.StatusOK, rec.Body.Bytes())
		}
	}
}
