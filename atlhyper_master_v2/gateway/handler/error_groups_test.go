package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/codeframe"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

type fakeErrorGroups struct {
	list   errorgroups.ListQuery
	detail errorgroups.DetailQuery
	known  []string
	err    error
	edit   func(*model.ErrorGroupDetail) // 改详情的归纳部分（各种取值都要合规格）
}

func fullErrorItem() model.ErrorGroupItem {
	return model.ErrorGroupItem{Fingerprint: "0123456789abcdef", Service: "checkout", Namespace: "shop", Type: "TimeoutError", Operation: "POST /checkout", Class: model.ErrorClassServer,
		SampleMessage: "context deadline exceeded", Count: 40, Series: []int64{0, 40}, Affected: model.ErrorAffected{Count: 38, Pct: 9.5},
		FirstSeen: "2026-12-01T02:10:00Z", LastSeen: "2026-12-01T02:59:00Z", State: model.ErrorStateBack, Known: true, IncidentID: "inc-1",
		Related: []model.ErrorRelation{{Fingerprint: "fedcba9876543210", Service: "gateway", Namespace: "shop", Direction: model.ErrorRelatedUpstream}}}
}

func (f *fakeErrorGroups) List(_ context.Context, q errorgroups.ListQuery) (*model.ErrorGroupList, error) {
	f.list = q
	if f.err != nil {
		return nil, f.err
	}
	return &model.ErrorGroupList{
		Services:     []model.ErrorServiceCount{{Name: "checkout", Count: 40}},
		Environments: []model.EnvironmentFacet{{Name: "prod", Count: 1}, {Name: "", Count: 1}},
		From:         "2026-12-01T02:00:00Z", To: "2026-12-01T03:00:00Z", StepSeconds: 1800,
		Rules:   model.ErrorGroupRules{QuietHours: 24, RisingFactor: 3, BaselineDays: 7, RisingApplies: true},
		Summary: model.ErrorGroupSummary{Kinds: 1, Occurrences: 40, ErrorRequestPct: 9.5, TopService: "checkout", TopServiceCount: 40, TopServicePct: 100, ByState: model.ErrorStateCounts{Back: 1}},
		PerStep: model.ErrorStepCounts{Fresh: []int64{0, 40}, Old: []int64{0, 0}},
		Items:   []model.ErrorGroupItem{fullErrorItem()}, Truncated: false, ContentHidden: false,
		ClientRising: &model.ErrorClientRising{Kinds: 1, Occurrences: 60},
	}, nil
}

func (f *fakeErrorGroups) Detail(_ context.Context, q errorgroups.DetailQuery) (*model.ErrorGroupDetail, error) {
	f.detail = q
	if f.err != nil {
		return nil, f.err
	}
	out := &model.ErrorGroupDetail{
		Outside: &model.ServiceOutside{Machines: []string{"docker-01"}},
		Group:   fullErrorItem(), From: "2026-12-01T02:00:00Z", To: "2026-12-01T03:00:00Z", StepSeconds: 1800,
		SplitInto:  []model.ErrorGroupRef{{Fingerprint: "0123456789abcdef", Service: "checkout", Namespace: "shop", Environment: "prod", ErrorType: "Timeout"}},
		SplitBy:    model.ErrorSplitByExceptionType,
		Rules:      model.ErrorGroupRules{QuietHours: 24, RisingFactor: 3, BaselineDays: 7, RisingApplies: true},
		Kills:      []model.ErrorKill{{At: "2026-12-01T02:20:00Z", Pod: "inventory-db-0", Container: "db", Reason: "OOMKilled"}},
		Dimensions: []model.ErrorDimension{{Field: apm.ErrorDimPod, Value: "checkout-1", Count: 20, Pct: 50}}, DimensionsOnly: []model.ErrorDimensionValue{{Field: "version", Value: "v1.2.0"}},
		Stack: &model.ErrorStack{Frames: []model.ErrorStackFrame{{Function: "inventory.(*Client).Reserve", File: "/app/inventory/client.go", Line: 88, Class: "own"}},
			LibFrames: 0, Truncated: false, Source: "log_record", CallPath: codeframe.CallPath{Listed: []codeframe.CallPathStep{{Frame: 0}}, RestLib: 3}},
		// 真的响应里有堆栈时不给源码位置；这里两个都给，只为核对形状
		CodeLocation: &model.ErrorCodeLocation{File: "/app/inventory/client.go", Line: 88},
		Samples:      []model.ErrorSampleView{{TraceID: "t1", SpanID: "s1", At: "2026-12-01T02:31:52Z", DurationMs: 1920, Pod: "checkout-1", Message: "timeout", ErrorSource: "log_record"}},
		Logs:         []model.ErrorLogLine{{At: "2026-12-01T02:31:52Z", Service: "gateway", Severity: "ERROR", Level: "error", Body: "upstream timeout", TraceID: "t1"}},
		Episodes:     []model.ErrorEpisodeView{{StartedAt: "2026-11-26T19:05:00Z", EndedAt: "2026-11-26T19:22:00Z", Count: 96, IncidentID: "inc-0"}},
		Locks:        model.ErrorDetailLocks{Content: false, Logs: false},
		CodeWindow:   model.ErrorCodeWindowRange{From: "2026-11-26T19:05:00Z", To: "2026-11-26T20:05:00Z", Env: &codeEnv},

		Concentration: model.ErrorConcentration{Kind: model.ErrorAtOnePod, Pod: "checkout-1", Node: "node-a", Pods: 1},
		Recurrence:    model.ErrorRecurrence{Current: &model.ErrorEpisodeView{StartedAt: "2026-12-01T02:10:00Z", Count: 40}, Previous: &model.ErrorEpisodeView{StartedAt: "2026-11-26T19:05:00Z", EndedAt: "2026-11-26T19:22:00Z", Count: 96}, Earlier: 1},
		SampleCommon:  model.ErrorSampleCommon{SameMessage: true, Message: "timeout", SameRequest: true, RootService: "gateway", RootOperation: "GET /shop"},
		Incident:      &model.ErrorIncidentView{ID: "inc-1", SubjectName: "checkout", State: "incident", Investigation: model.InvestigationDone, ConfidencePct: 40, HasFix: true, CauseKind: model.CauseKindDirect, CausePct: 90},
	}
	if f.edit != nil {
		f.edit(out)
	}
	return out, nil
}

func (f *fakeErrorGroups) MarkKnown(_ context.Context, clusterID, fp, actor string) error {
	if f.err != nil {
		return f.err
	}
	f.known = []string{clusterID, fp, actor}
	return nil
}

func TestErrorGroups_Responses(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 17, 0, time.UTC)
	serve := func(svc errorgroups.ErrorGroups, method, path string) *httptest.ResponseRecorder {
		h := NewErrorGroupsHandler(svc)
		h.now = func() time.Time { return now }
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/errors", h.List)
		mux.HandleFunc("GET /api/v2/errors/{fingerprint}", h.Detail)
		mux.HandleFunc("POST /api/v2/errors/{fingerprint}/known", h.MarkKnown)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec
	}
	f := &fakeErrorGroups{}
	if rec := serve(f, http.MethodGet, "/api/v2/errors?cluster_id=c1&since=7d"); rec.Code != http.StatusOK {
		t.Fatalf("界面的「7 天」预设：%d %s", rec.Code, rec.Body)
	}
	rec := serve(f, http.MethodGet, "/api/v2/errors?cluster_id=c1&since=1h&state=back&service=checkout")
	if rec.Code != http.StatusOK {
		t.Fatalf("列表：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/errors", http.StatusOK, rec.Body.Bytes())
	if !f.list.To.Equal(time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)) || f.list.To.Sub(f.list.From) != time.Hour || f.list.State != "back" || f.list.Service != "checkout" || f.list.CanReadContent || !f.list.FreshFirst {
		t.Errorf("since 的终点对齐到 30 秒；访客不给内容；页面的清单新出现的在前：%+v", f.list)
	}
	if f.list.Env != nil {
		t.Errorf("不带 env = 全部环境：%v", *f.list.Env)
	}
	if rec := serve(f, http.MethodGet, "/api/v2/errors?cluster_id=c1&since=1h&env="); rec.Code != http.StatusOK || f.list.Env == nil || *f.list.Env != "" {
		t.Errorf("env= 是未标环境：%d %v", rec.Code, f.list.Env)
	}
	if rec := serve(f, http.MethodGet, "/api/v2/errors?cluster_id=c1&since=1h&env=prod"); rec.Code != http.StatusOK || f.list.Env == nil || *f.list.Env != "prod" {
		t.Errorf("env=prod：%d %v", rec.Code, f.list.Env)
	}

	rec = serve(f, http.MethodGet, "/api/v2/errors/0123456789abcdef?cluster_id=c1&from=2026-11-30T00:00:00Z&to=2026-11-30T06:00:00Z")
	if rec.Code != http.StatusOK || f.detail.Fingerprint != "0123456789abcdef" || f.detail.To.Sub(f.detail.From) != 6*time.Hour {
		t.Fatalf("详情：%d %s %+v", rec.Code, rec.Body, f.detail)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/errors/{fingerprint}", http.StatusOK, rec.Body.Bytes())

	rec = serve(f, http.MethodPost, "/api/v2/errors/0123456789abcdef/known?cluster_id=c1")
	if rec.Code != http.StatusNoContent || f.known[1] != "0123456789abcdef" || f.known[2] != "unknown" {
		t.Fatalf("标为已知：%d %+v", rec.Code, f.known)
	}

	for name, path := range map[string]string{
		"缺 cluster_id": "/api/v2/errors?since=1h",
		"since 不是时长":   "/api/v2/errors?cluster_id=c1&since=1",
		"超过 7 天":       "/api/v2/errors?cluster_id=c1&since=200h",
		"超过 7 天（整天写法）": "/api/v2/errors?cluster_id=c1&since=8d",
		"from 超过 7 天":  "/api/v2/errors?cluster_id=c1&from=2026-11-01T00:00:00Z&to=2026-11-30T00:00:00Z",
		"不认识的 state":   "/api/v2/errors?cluster_id=c1&state=hot",
	} {
		rec := serve(&fakeErrorGroups{}, http.MethodGet, path)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s：期望 400，实际 %d", name, rec.Code)
		}
		contract.AssertResponse(t, http.MethodGet, "/api/v2/errors", http.StatusBadRequest, rec.Body.Bytes())
	}

	cases := map[error]int{
		model.ErrErrorGroupNotFound: http.StatusNotFound,
		errorgroups.ErrAgentQuery:   http.StatusBadGateway,
		model.ErrClusterOffline:     http.StatusServiceUnavailable,
		context.DeadlineExceeded:    http.StatusGatewayTimeout,
	}
	for err, code := range cases {
		rec := serve(&fakeErrorGroups{err: err}, http.MethodGet, "/api/v2/errors/0123456789abcdef?cluster_id=c1")
		if rec.Code != code {
			t.Errorf("%v：期望 %d，实际 %d", err, code, rec.Code)
		}
		contract.AssertResponse(t, http.MethodGet, "/api/v2/errors/{fingerprint}", code, rec.Body.Bytes())
	}
	if rec := serve(&fakeErrorGroups{err: model.ErrErrorGroupNotFound}, http.MethodPost, "/api/v2/errors/0123456789abcdef/known?cluster_id=c1"); rec.Code != http.StatusNotFound {
		t.Errorf("标不存在的：%d", rec.Code)
	}
	if rec := serve(nil, http.MethodGet, "/api/v2/errors?cluster_id=c1"); rec.Code != http.StatusNotFound {
		t.Errorf("没接上：%d", rec.Code)
	}
}

var codeEnv = "dev"

// 归纳部分的各种取值都合规格；事件只在详情页要，按调用者的权限决定给不给查到哪一步
func TestErrorDetail_SummaryKindsMatchSpec(t *testing.T) {
	serve := func(f *fakeErrorGroups) {
		t.Helper()
		h := NewErrorGroupsHandler(f)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/errors/{fingerprint}", h.Detail)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/errors/0123456789abcdef?cluster_id=c1", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		contract.AssertValid(t, http.MethodGet, "/api/v2/errors/{fingerprint}", rec.Code, rec.Body.Bytes())
	}
	for _, kind := range []string{model.ErrorAtNothing, model.ErrorAtOnePod, model.ErrorAtOneNode, model.ErrorAtMostlyPod, model.ErrorAtEvenPods, model.ErrorAtSeveralPods, model.ErrorAtNoPattern, model.ErrorAtUnknown} {
		serve(&fakeErrorGroups{edit: func(d *model.ErrorGroupDetail) { d.Concentration = model.ErrorConcentration{Kind: kind} }})
	}
	for _, step := range []string{model.ErrorInvestigationHidden, model.InvestigationNone, model.InvestigationRunning, model.InvestigationDone, model.InvestigationFailed} {
		serve(&fakeErrorGroups{edit: func(d *model.ErrorGroupDetail) { d.Incident.Investigation = step }})
	}
	// 访客：没有堆栈、样例、事件与记下的回合
	f := &fakeErrorGroups{edit: func(d *model.ErrorGroupDetail) {
		d.Stack, d.CodeLocation, d.Incident, d.Recurrence, d.SampleCommon = nil, nil, nil, model.ErrorRecurrence{}, model.ErrorSampleCommon{}
		d.Samples, d.Logs, d.Locks = []model.ErrorSampleView{}, []model.ErrorLogLine{}, model.ErrorDetailLocks{Content: true, Logs: true}
	}}
	serve(f)
	if !f.detail.WithIncident || f.detail.CanReadInvestigation || f.detail.CanReadContent {
		t.Errorf("访客：要事件、不给查到哪一步：%+v", f.detail)
	}
}
