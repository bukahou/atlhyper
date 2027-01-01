package handler

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakePostmortems struct {
	err   error
	actor string
	upd   model.PostmortemUpdate
	// replace 起草时带没带「换掉人改过的」
	replace bool
}

func fullPostmortem() *model.Postmortem {
	n, owner := int64(120), int64(7)
	return &model.Postmortem{IncidentID: "inc-1", ClusterID: "c1", Status: model.PostmortemDraft, Required: true, Ready: true,
		Times:       model.PostmortemTimes{DetectSeconds: &n, NotifySeconds: &n, AckSeconds: nil, RecoverSeconds: &n},
		Sections:    model.PostmortemSections{Summary: "s", Impact: "i", RootCause: "r", Recovery: "rc", Improvements: []string{"早点告警"}},
		ActionItems: []model.PostmortemActionItem{{Text: "加条件", OwnerUserID: &owner, OwnerName: "王", Link: &model.PostmortemLink{Kind: "alert_condition", Ref: "cond-1"}}, {Text: "看日志"}},
		DraftedBy:   &model.PostmortemDraftSource{Model: "m1", At: "2026-12-01T05:00:00Z", EvidenceAt: "2026-12-01T04:58:00Z", ReportID: 7}, DraftStale: true,
		DraftStaleBy: []string{model.PostmortemStaleInvestigation, model.PostmortemStaleRecurred}, Edited: true, DraftError: "", ConfirmedBy: "", ConfirmedAt: "", UpdatedAt: "2026-12-01T05:00:00Z",
		AutoSkipped: &model.PostmortemAutoSkip{Reason: model.PostmortemSkipShortSelfRecovered, LimitSeconds: model.PostmortemQuickRecoverySeconds}}
}

func (f *fakePostmortems) Get(context.Context, string) (*model.Postmortem, error) {
	return fullPostmortem(), f.err
}
func (f *fakePostmortems) Update(_ context.Context, _ string, u model.PostmortemUpdate) (*model.Postmortem, error) {
	f.upd = u
	return fullPostmortem(), f.err
}
func (f *fakePostmortems) Draft(_ context.Context, _ string, _ toolbase.Actor, replaceEdited bool) (*model.Postmortem, error) {
	f.replace = replaceEdited
	return fullPostmortem(), f.err
}
func (f *fakePostmortems) Confirm(_ context.Context, _ string, actor string) (*model.Postmortem, error) {
	f.actor = actor
	return fullPostmortem(), f.err
}
func (f *fakePostmortems) Skip(context.Context, string, string) (*model.Postmortem, error) {
	return fullPostmortem(), f.err
}

func TestPostmortem_Responses(t *testing.T) {
	serve := func(f *fakePostmortems, method, path, body string) *httptest.ResponseRecorder {
		h := NewPostmortemHandler(f)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/aiops/incidents/{id}/postmortem", h.Get)
		mux.HandleFunc("PUT /api/v2/aiops/incidents/{id}/postmortem", h.Update)
		mux.HandleFunc("POST /api/v2/aiops/incidents/{id}/postmortem/draft", h.Draft)
		mux.HandleFunc("POST /api/v2/aiops/incidents/{id}/postmortem/confirm", h.Confirm)
		mux.HandleFunc("POST /api/v2/aiops/incidents/{id}/postmortem/skip", h.Skip)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	ok := &fakePostmortems{}
	base := "/api/v2/aiops/incidents/inc-1/postmortem"
	spec := "/api/v2/aiops/incidents/{id}/postmortem"
	for _, c := range []struct{ method, path, specPath, body string }{
		{http.MethodGet, base, spec, ""},
		{http.MethodPut, base, spec, `{"sections":{"summary":"s","impact":"","rootCause":"","recovery":"","improvements":[]},"actionItems":[{"text":"x","ownerUserId":null,"ownerName":"","link":null}]}`},
		{http.MethodPost, base + "/draft", spec + "/draft", ""},
		{http.MethodPost, base + "/confirm", spec + "/confirm", ""},
		{http.MethodPost, base + "/skip", spec + "/skip", ""},
	} {
		rec := serve(ok, c.method, c.path, c.body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s：%d %s", c.method, c.path, rec.Code, rec.Body)
		}
		contract.AssertResponse(t, c.method, c.specPath, http.StatusOK, rec.Body.Bytes())
	}
	if ok.replace {
		t.Error("不带请求体时不换掉人改过的")
	}
	if rec := serve(ok, http.MethodPost, base+"/draft", `{"replaceEdited":true}`); rec.Code != http.StatusOK || !ok.replace {
		t.Errorf("确认换掉要传到：%d %v", rec.Code, ok.replace)
	}
	if ok.actor != "unknown" || ok.upd.Sections == nil || ok.upd.Sections.Summary != "s" {
		t.Errorf("确认人与请求体：%q %+v", ok.actor, ok.upd)
	}
	for name, c := range map[string]struct {
		err    error
		method string
		path   string
		body   string
		code   int
	}{
		"多了字段":   {nil, http.MethodPut, base, `{"x":1}`, 400},
		"不合格":    {model.ErrPostmortemInvalid, http.MethodPut, base, `{"sections":{"summary":"","impact":"","rootCause":"","recovery":"","improvements":[]},"actionItems":[]}`, 400},
		"没有事件":   {model.ErrPostmortemNotFound, http.MethodGet, base, "", 404},
		"还没恢复":   {model.ErrPostmortemState, http.MethodPost, base + "/confirm", "", 409},
		"正在起草":   {model.ErrPostmortemDrafting, http.MethodPost, base + "/draft", "", 409},
		"有人改过":   {model.ErrPostmortemEdited, http.MethodPost, base + "/draft", "{}", 409},
		"起草多了字段": {nil, http.MethodPost, base + "/draft", `{"x":1}`, 400},
	} {
		rec := serve(&fakePostmortems{err: c.err}, c.method, c.path, c.body)
		if rec.Code != c.code {
			t.Errorf("%s：期望 %d，实际 %d %s", name, c.code, rec.Code, rec.Body)
			continue
		}
		sp := spec + strings.TrimPrefix(c.path, base)
		contract.AssertResponse(t, c.method, sp, c.code, rec.Body.Bytes())
	}
}
