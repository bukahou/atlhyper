package aiops

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/shared/aiops"
)

type fakeTrigger struct {
	running map[string]bool
	jobs    map[string]investigation.AnalysisJob
	last    investigation.AnalysisRequest
}

func (f *fakeTrigger) TriggerAnalysis(req investigation.AnalysisRequest) bool {
	f.last = req
	if f.running[req.IncidentID] {
		return false
	}
	f.running[req.IncidentID] = true
	return true
}

func (f *fakeTrigger) AnalysisStatus(id string) (investigation.AnalysisJob, bool) {
	j, ok := f.jobs[id]
	return j, ok
}

func newTriggerHandler(f *fakeTrigger) *AIOpsAIHandler {
	h := NewAIOpsAIHandler(nil)
	h.SetAnalyzeTrigger(f)
	return h
}

// 重复触发：不再启动第二个，告诉前端「已在进行」，前端照常轮询状态
func TestAnalyzeHandler_AlreadyRunning(t *testing.T) {
	f := &fakeTrigger{running: map[string]bool{}, jobs: map[string]investigation.AnalysisJob{}}
	h := newTriggerHandler(f)
	call := func() map[string]any {
		rec := httptest.NewRecorder()
		h.AnalyzeHandler(rec, httptest.NewRequest(http.MethodPost, "/api/v2/aiops/ai/analyze", strings.NewReader(`{"incidentId":"inc-1"}`)))
		var body map[string]any
		json.Unmarshal(rec.Body.Bytes(), &body)
		return body
	}
	if call()["alreadyRunning"] != false {
		t.Error("首次触发 alreadyRunning 应为 false")
	}
	if call()["alreadyRunning"] != true {
		t.Error("进行中再次触发 alreadyRunning 应为 true")
	}
}

// 补充说明后重新调查：说明去掉首尾空白后交给分析，带上登录的人（写进提示词，没有名字的是编号；审计里照旧写邮箱）；超长、多余字段、空编号一律 400，不起分析
func TestAnalyzeHandler_Note(t *testing.T) {
	serve := func(f *fakeTrigger, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v2/aiops/ai/analyze", strings.NewReader(body))
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 3, Name: "alice@example.com", OutsideName: "#3", Level: middleware.RoleOperator}))
		rec := httptest.NewRecorder()
		newTriggerHandler(f).AnalyzeHandler(rec, req)
		return rec
	}
	f := &fakeTrigger{running: map[string]bool{}, jobs: map[string]investigation.AnalysisJob{}}
	if rec := serve(f, `{"incidentId":"inc-1","note":"  这是测试对象，dd 是故意的  "}`); rec.Code != http.StatusOK {
		t.Fatalf("带说明：%d %s", rec.Code, rec.Body)
	}
	if f.last.Requester == nil || *f.last.Requester != toolbase.UserActor(3, "alice@example.com", middleware.RoleOperator) {
		t.Errorf("发起的人（下发者）：%+v", f.last.Requester)
	}
	f.last.Requester = nil
	if f.last != (investigation.AnalysisRequest{IncidentID: "inc-1", Trigger: aiops.TriggerManual, RequestedBy: "#3", Note: "这是测试对象，dd 是故意的"}) {
		t.Errorf("交给分析的：%+v", f.last)
	}
	ok := strings.Repeat("长", investigation.MaxAnalysisNote)
	if rec := serve(&fakeTrigger{running: map[string]bool{}}, `{"incidentId":"inc-2","note":"`+ok+`"}`); rec.Code != http.StatusOK {
		t.Errorf("正好 %d 字应接受：%d", investigation.MaxAnalysisNote, rec.Code)
	}
	for name, body := range map[string]string{
		"超长":   `{"incidentId":"inc-1","note":"` + ok + `长"}`,
		"多余字段": `{"incidentId":"inc-1","note":"x","force":true}`,
		"缺编号":  `{"note":"x"}`,
	} {
		f := &fakeTrigger{running: map[string]bool{}}
		rec := serve(f, body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_params") || f.last.IncidentID != "" {
			t.Errorf("%s：%d %s（不该起分析：%+v）", name, rec.Code, rec.Body, f.last)
		}
		contract.AssertValid(t, http.MethodPost, "/api/v2/aiops/ai/analyze", rec.Code, rec.Body.Bytes())
	}
}
