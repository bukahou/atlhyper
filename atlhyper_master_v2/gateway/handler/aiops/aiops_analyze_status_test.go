package aiops

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops/enricher"
)

type fakeTrigger struct {
	running map[string]bool
	jobs    map[string]enricher.AnalysisJob
}

func (f *fakeTrigger) TriggerAnalysis(id, _ string) bool {
	if f.running[id] {
		return false
	}
	f.running[id] = true
	return true
}

func (f *fakeTrigger) AnalysisStatus(id string) (enricher.AnalysisJob, bool) {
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
	f := &fakeTrigger{running: map[string]bool{}, jobs: map[string]enricher.AnalysisJob{}}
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
