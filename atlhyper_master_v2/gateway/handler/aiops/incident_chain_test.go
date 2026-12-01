package aiops

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service"
)

type chainStub struct {
	service.Query
	out *model.IncidentChain
	err error
	id  string
}

func (s *chainStub) GetIncidentChain(_ context.Context, id string, _ time.Time) (*model.IncidentChain, error) {
	s.id = id
	return s.out, s.err
}

func TestIncidentChain_Responses(t *testing.T) {
	var full model.IncidentChain
	contract.Fill(&full)
	// 枚举字段换成规格里的取值
	lane := &full.Lanes[0]
	lane.Type, lane.Role, lane.Status, lane.Reason = "service", model.ChainRoleRoot, "ok", ""
	lane.Metric.Key, lane.Metric.Unit = "service.p95", "ms"
	lane.Marks[0].Kind = "backoff"
	full.Timestamps = []string{"2026-11-30T05:00:00Z"}
	full.Window.From, full.Window.To = "2026-11-30T05:00:00Z", "2026-11-30T05:00:00Z"
	for name, c := range map[string]struct {
		stub *chainStub
		code int
	}{
		"成功":     {&chainStub{out: &full}, http.StatusOK},
		"没有这起事件": {&chainStub{err: model.ErrIncidentNotFound}, http.StatusNotFound},
		"读取失败":   {&chainStub{err: errors.New("db down")}, http.StatusInternalServerError},
	} {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/aiops/incidents/{id}/chain", NewAIOpsIncidentHandler(c.stub).Chain)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-7/chain", nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if c.stub.id != "inc-7" {
			t.Errorf("%s：编号要交下去，拿到 %q", name, c.stub.id)
		}
		if name == "成功" {
			contract.AssertResponse(t, http.MethodGet, "/api/v2/aiops/incidents/{id}/chain", http.StatusOK, rec.Body.Bytes())
		}
	}
}
