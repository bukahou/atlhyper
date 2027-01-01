package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/onboard/envcheck"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeEnvironment struct {
	err       error
	dismissed []string
}

func (f *fakeEnvironment) Check(context.Context, string) (*model.EnvironmentCheck, error) {
	at, say := "2026-01-01T00:00:00Z", model.NewPhrase(model.EnvLogsOff, nil)
	item := model.EnvironmentItem{Key: model.EnvironmentLogs, About: map[string]any{}, Tag: say, Tone: model.ToneWarn, Why: say, Missing: &say,
		How: &model.EnvironmentHow{Kind: model.EnvironmentHowCommand, Code: "helm upgrade", Hosts: []string{}}}
	row := model.EnvironmentRow{Key: model.EnvironmentLogs, Text: say}
	return &model.EnvironmentCheck{ClusterID: "c1", CheckedAt: &at, Summary: say, Tags: []model.Phrase{say}, Todo: []model.EnvironmentItem{item}, Attention: []model.EnvironmentItem{item},
		Fine: []model.EnvironmentRow{row}, Absent: []model.EnvironmentRow{row}, Unknown: []model.EnvironmentRow{row}}, f.err
}

func (f *fakeEnvironment) Brief(_ context.Context, _ string, userID int64) (*model.EnvironmentBrief, error) {
	reason := model.EnvironmentReason{Text: model.NewPhrase(model.EnvLogsOff, nil), Steps: true}
	return &model.EnvironmentBrief{Notice: &model.EnvironmentNotice{Items: []string{model.EnvironmentLogs}, CanDismiss: userID != 0},
		Reasons: map[string]model.EnvironmentReason{model.EnvironmentPageLogs: reason, model.EnvironmentPageSLO: reason, model.EnvironmentPageServices: reason}}, f.err
}

func (f *fakeEnvironment) Clusters(context.Context) ([]model.EnvironmentCluster, error) {
	return []model.EnvironmentCluster{{ClusterID: "c1", Todo: 2, Text: model.NewPhrase(model.EnvRowTodo, map[string]any{"todo": 2})}}, f.err
}

func (f *fakeEnvironment) Dismiss(_ context.Context, _ int64, _ string, items []string) error {
	f.dismissed = items
	return f.err
}

func TestEnvironment_Responses(t *testing.T) {
	const root = "/api/v2/environment"
	serve := func(svc envcheck.Checker, method, path, body string) *httptest.ResponseRecorder {
		h, rec := NewEnvironmentHandler(svc), httptest.NewRecorder()
		call := map[string]http.HandlerFunc{root: h.Check, root + "/brief": h.Brief, root + "/clusters": h.Clusters, root + "/dismissed": h.Dismiss}[strings.Split(path, "?")[0]]
		call(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	ok, missing, bad := &fakeEnvironment{}, &fakeEnvironment{err: envcheck.ErrNoCluster}, &fakeEnvironment{err: envcheck.ErrInvalidItems}
	const good = `{"clusterId":"c1","items":["logs"]}`
	for _, tc := range []struct {
		name         string
		svc          envcheck.Checker
		method, path string
		body         string
		status       int
	}{
		{"整页", ok, http.MethodGet, root + "?cluster_id=c1", "", 200},
		{"没给集群", ok, http.MethodGet, root, "", 400},
		{"没有这个集群", missing, http.MethodGet, root + "?cluster_id=c9", "", 404},
		{"没有接上", nil, http.MethodGet, root + "?cluster_id=c1", "", 404},
		{"别的页面用的", ok, http.MethodGet, root + "/brief?cluster_id=c1", "", 200},
		{"别的页面用的，没给集群", ok, http.MethodGet, root + "/brief", "", 400},
		{"各个集群", ok, http.MethodGet, root + "/clusters", "", 200},
		{"各个集群，没有接上", nil, http.MethodGet, root + "/clusters", "", 404},
		{"先不管", ok, http.MethodPut, root + "/dismissed", good, 204},
		{"先不管，没写集群", ok, http.MethodPut, root + "/dismissed", `{"items":["logs"]}`, 400},
		{"先不管，多写了", ok, http.MethodPut, root + "/dismissed", `{"clusterId":"c1","items":["logs"],"userId":3}`, 400},
		{"先不管，不认识的一样", bad, http.MethodPut, root + "/dismissed", good, 400},
		{"先不管，没有这个集群", missing, http.MethodPut, root + "/dismissed", good, 404},
		{"先不管，没有接上", nil, http.MethodPut, root + "/dismissed", good, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(tc.svc, tc.method, tc.path, tc.body)
			if rec.Code != tc.status {
				t.Fatalf("状态码 %d，应为 %d：%s", rec.Code, tc.status, rec.Body)
			}
			if tc.status != http.StatusNoContent {
				contract.AssertResponse(t, tc.method, strings.Split(tc.path, "?")[0], tc.status, rec.Body.Bytes())
			}
		})
	}
	if !slices.Equal(ok.dismissed, []string{"logs"}) {
		t.Errorf("先不管的是 %v", ok.dismissed)
	}
	if rec := serve(&fakeEnvironment{err: errors.New("库读不了")}, http.MethodGet, root+"?cluster_id=c1", ""); rec.Code != 500 || strings.Contains(rec.Body.String(), "库读不了") {
		t.Errorf("别的错误：%d %s", rec.Code, rec.Body)
	}
}

// 规格里的说法代码、各样东西的键与代码里的是同一组
func TestEnvironmentCodes_MatchSpec(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	for schema, want := range map[string][]string{"EnvironmentCode": model.EnvironmentCodes(), "EnvironmentKey": model.EnvironmentKeys()} {
		var got []string
		for _, v := range spec.Components.Schemas[schema].Value.Enum {
			got = append(got, v.(string))
		}
		slices.Sort(got)
		if want = slices.Sorted(slices.Values(want)); !slices.Equal(got, want) {
			t.Errorf("%s：规格 %v\n代码 %v", schema, got, want)
		}
	}
}
