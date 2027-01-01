package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

const programWord = "placeholder-backup.py"

func (s *stubRouterSvc) GetIncidentPrograms(context.Context, string, time.Time) (*model.IncidentPrograms, error) {
	s.programsAsked++
	return &model.IncidentPrograms{Items: []model.IncidentUsage{{Host: "node-1", Programs: []model.IncidentProgram{{Kind: "service", Name: programWord}}}}}, nil
}

// 事件开始那会儿是哪个程序在用：0 级问不到，也不往下查；1 级起看得到
func TestIncidentPrograms_NeedProgramsRead(t *testing.T) {
	for level := middleware.RoleMember; level <= middleware.RoleAdmin; level++ {
		_, h, svc := testRouterWithStub(t)
		req := httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-1/programs", nil)
		req.Header.Set("Authorization", testBearer(int64(level+1)))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		allowed := level != middleware.RoleMember
		if got := rec.Code == http.StatusOK; got != allowed || strings.Contains(rec.Body.String(), programWord) != allowed || (svc.programsAsked > 0) != allowed {
			t.Errorf("%d 级：状态 %d，查了 %d 次，%s", level, rec.Code, svc.programsAsked, rec.Body)
		}
	}
	_, h, svc := testRouterWithStub(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-1/programs", nil))
	if rec.Code == http.StatusOK || svc.programsAsked > 0 || strings.Contains(rec.Body.String(), programWord) {
		t.Errorf("没有登录：状态 %d，查了 %d 次", rec.Code, svc.programsAsked)
	}
}

// 0 级就能看的那几份事件回答里放不进程序的用量：谁把它加进去，这里先红
func TestIncidentViews_HaveNoPlaceForProgramNames(t *testing.T) {
	names := []reflect.Type{reflect.TypeFor[model.IncidentProgram](), reflect.TypeFor[model.ProgramRow](), reflect.TypeFor[metrics.ProgramRow]()}
	var find func(at reflect.Type, seen map[reflect.Type]bool) bool
	find = func(at reflect.Type, seen map[reflect.Type]bool) bool {
		for _, name := range names {
			if at == name {
				return true
			}
		}
		if seen[at] {
			return false
		}
		seen[at] = true
		switch at.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			return find(at.Elem(), seen)
		case reflect.Struct:
			for i := range at.NumField() {
				if find(at.Field(i).Type, seen) {
					return true
				}
			}
		}
		return false
	}
	for _, view := range []reflect.Type{reflect.TypeFor[aiops.IncidentDetail](), reflect.TypeFor[aiops.Incident](), reflect.TypeFor[model.IncidentChain](), reflect.TypeFor[model.LaneEvidence](), reflect.TypeFor[model.IncidentsOverview](), reflect.TypeFor[metrics.NodeMetrics]()} {
		if find(view, map[reflect.Type]bool{}) {
			t.Errorf("%s 里有程序的用量", view)
		}
	}
	if !find(reflect.TypeFor[model.IncidentPrograms](), map[reflect.Type]bool{}) || !find(reflect.TypeFor[model.MachinePrograms](), map[reflect.Type]bool{}) {
		t.Error("对照：这两份里有，应当找得到")
	}
}
