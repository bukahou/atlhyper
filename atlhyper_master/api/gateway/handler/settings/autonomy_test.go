package settings

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeAutonomy struct {
	got   model.AutonomyUpdate
	actor string
	err   error
}

func fullAutonomy() *model.AIAutonomy {
	return &model.AIAutonomy{Level: 3, Levels: model.AutonomyLevelViews(), TriggerMode: "schedule", UpdatedAt: "2026-12-01T05:00:00Z", UpdatedBy: "alice", ProtectedNamespaces: model.ProtectedNamespacesWith(), AllowedChanges: model.AutonomyChanges, AllowedTargets: model.AutonomyTargetsNow(),
		Allowlist: []model.AutonomyRule{{Change: model.ChangeRestart, TargetKinds: []string{"Deployment"}, Namespaces: []string{"web"}}},
		Limits:    model.AutonomyLimits{MaxRounds: 8, MaxToolsPerRound: 5, ToolTimeoutSeconds: 30, ChatMinLevel: 1, MaxTargetsPerRun: 1, WatchMinutes: 10}}
}

func (f *fakeAutonomy) GetAutonomy(context.Context) (*model.AIAutonomy, error) {
	return fullAutonomy(), nil
}
func (f *fakeAutonomy) SetAutonomy(_ context.Context, u model.AutonomyUpdate, actor string) (*model.AIAutonomy, error) {
	f.got, f.actor = u, actor
	if f.err != nil {
		return nil, f.err
	}
	return fullAutonomy(), nil
}

func TestAutonomy_Responses(t *testing.T) {
	f := &fakeAutonomy{}
	h := NewAutonomyHandler(f)
	rec := httptest.NewRecorder()
	h.Get(rec, httptest.NewRequest(http.MethodGet, "/api/v2/ai/autonomy", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("读：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/ai/autonomy", http.StatusOK, rec.Body.Bytes())

	rec = httptest.NewRecorder()
	h.Put(rec, httptest.NewRequest(http.MethodPut, "/api/v2/ai/autonomy", strings.NewReader(`{"level":2,"allowlist":[]}`)))
	if rec.Code != http.StatusOK || f.got.Level == nil || *f.got.Level != 2 || f.actor != "unknown" {
		t.Fatalf("改：%d %s %+v %q", rec.Code, rec.Body, f.got, f.actor)
	}
	contract.AssertResponse(t, http.MethodPut, "/api/v2/ai/autonomy", http.StatusOK, rec.Body.Bytes())

	for name, c := range map[string]struct {
		body string
		err  error
	}{
		"多了字段":    {`{"level":2,"extra":1}`, nil},
		"不是 JSON": {`level=2`, nil},
		"服务说不合格":  {`{"level":3}`, fmt.Errorf("%w：3 档要至少一条白名单", model.ErrAutonomyInvalid)},
	} {
		rec := httptest.NewRecorder()
		NewAutonomyHandler(&fakeAutonomy{err: c.err}).Put(rec, httptest.NewRequest(http.MethodPut, "/api/v2/ai/autonomy", strings.NewReader(c.body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s：期望 400，实际 %d", name, rec.Code)
		}
		contract.AssertResponse(t, http.MethodPut, "/api/v2/ai/autonomy", http.StatusBadRequest, rec.Body.Bytes())
	}
	rec = httptest.NewRecorder()
	NewAutonomyHandler(&fakeAutonomy{err: model.ErrAnalysisNotConfigured}).Put(rec, httptest.NewRequest(http.MethodPut, "/api/v2/ai/autonomy", strings.NewReader(`{"level":1}`)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"analysis_not_configured"`) {
		t.Errorf("深度分析没分配模型：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPut, "/api/v2/ai/autonomy", http.StatusConflict, rec.Body.Bytes())
	rec = httptest.NewRecorder()
	NewAutonomyHandler(nil).Get(rec, httptest.NewRequest(http.MethodGet, "/api/v2/ai/autonomy", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("没接上：%d", rec.Code)
	}
}

// 规格里「每一档怎么用模型」的码与档位清单都与代码同一份；0 档只在人发起时调模型，其余档自动调
func TestAutonomyLevelsSpec_MatchesCode(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	item := spec.Components.Schemas["AIAutonomy"].Value.Properties["levels"].Value.Items.Value
	var uses, levels []string
	for _, v := range item.Properties["modelUse"].Value.Enum {
		uses = append(uses, fmt.Sprint(v))
	}
	for _, v := range item.Properties["level"].Value.Enum {
		levels = append(levels, fmt.Sprint(v))
	}
	if want := []string{model.ModelUseOnRequest, model.ModelUseAutomatic}; !slices.Equal(uses, want) {
		t.Errorf("modelUse 规格 %v 代码 %v", uses, want)
	}
	var want []string
	for _, l := range model.AutonomyLevels {
		want = append(want, fmt.Sprint(l))
	}
	if !slices.Equal(levels, want) {
		t.Errorf("level 规格 %v 代码 %v", levels, want)
	}
	for _, v := range model.AutonomyLevelViews() {
		if wantUse := map[bool]string{true: model.ModelUseOnRequest, false: model.ModelUseAutomatic}[v.Level == model.AutonomyWatch]; v.ModelUse != wantUse {
			t.Errorf("%d 档 modelUse = %s，要 %s", v.Level, v.ModelUse, wantUse)
		}
	}
}
