package observe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

const seriesPath = "/api/v2/observe/traces/services/{name}/series"

// storedServices 存着的历史里有哪个服务
type storedServices struct {
	otelQueryStub
	has   *model.ServiceHistory
	err   error
	asked *[]serviceAsked
}

type serviceAsked struct {
	service  string
	scope    apm.ServiceScope
	from, to time.Time
}

func (q storedServices) ServiceHistory(_ context.Context, _, service string, scope apm.ServiceScope, from, to time.Time) (*model.ServiceHistory, error) {
	*q.asked = append(*q.asked, serviceAsked{service, scope, from, to})
	return q.has, q.err
}

func getSeries(q ObserveQuery, ops ObserveOps, name, query string) *httptest.ResponseRecorder {
	mux, rec := http.NewServeMux(), httptest.NewRecorder()
	mux.HandleFunc("GET "+seriesPath, NewObserveHandler(ops, q).APMServiceSeries)
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, strings.ReplaceAll(seriesPath, "{name}", name)+"?cluster_id=c1&"+query, nil))
	return rec
}

// 早于 8 天的由存着的回答：快照里已经没有的服务也给，范围照请求的，不下发
func TestServiceSeries_Stored(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	history := &model.ServiceHistory{}
	contract.Fill(history)
	history.Source, history.StepSeconds, history.Points[0].Hours = model.HistoryStored, 86400, 5
	var asked []serviceAsked
	ops := &paramsOps{}
	q := storedServices{has: history, asked: &asked}
	rec := getSeries(q, ops, "retired", spanQuery(now.Add(-300*24*time.Hour), now)+"&namespace=shop&env=")
	if rec.Code != http.StatusOK || len(ops.sent) > 0 {
		t.Fatalf("%d %s，下发 %d 次", rec.Code, rec.Body, len(ops.sent))
	}
	contract.AssertResponse(t, http.MethodGet, seriesPath, http.StatusOK, rec.Body.Bytes())
	if a := asked[0]; a.service != "retired" || a.scope.Namespace != "shop" || a.scope.Env == nil || *a.scope.Env != "" || !a.from.Equal(now.Add(-300*24*time.Hour)) || !a.to.Equal(now) {
		t.Errorf("问的是 %+v", a)
	}
	// 没有请求的那一格不给延迟，⛔ 不是 0
	history.Points = []model.ServiceHistoryPoint{{Timestamp: now}}
	if rec = getSeries(q, ops, "retired", "minutes=20160"); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"p95Ms":0`) || !strings.Contains(rec.Body.String(), `"requests":0`) {
		t.Errorf("最近 14 天、一格没有请求：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, seriesPath, http.StatusOK, rec.Body.Bytes())
	if asked[1].scope.Env != nil || asked[1].to.Sub(asked[1].from) != 14*24*time.Hour {
		t.Errorf("问的是 %+v", asked[1])
	}
}

// 存着的里没有它：快照里有的是还没有历史（空的），快照里也没有的 404
func TestServiceSeries_NotStored(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	var asked []serviceAsked
	q := storedServices{asked: &asked, otelQueryStub: otelQueryStub{otel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "new", Namespace: "shop"}}}}}
	query := spanQuery(now.Add(-20*24*time.Hour), now)
	rec := getSeries(q, &paramsOps{}, "new", query)
	var body serviceHistoryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK || body.Data.Points == nil || len(body.Data.Points) != 0 || body.Data.Source != model.HistoryStored || body.Data.Namespace != "shop" {
		t.Errorf("快照里有、还没有历史：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, seriesPath, http.StatusOK, rec.Body.Bytes())
	if rec = getSeries(q, &paramsOps{}, "nobody", query); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "not_found") {
		t.Errorf("哪里都没有：%d %s", rec.Code, rec.Body)
	}
	q.err = errors.New("disk I/O error")
	if rec = getSeries(q, &paramsOps{}, "new", query); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "disk I/O") {
		t.Errorf("库读不出来：%d %s", rec.Code, rec.Body)
	}
}

// 8 天以内照旧现查；写明起止的把起止带给 Station，响应除了写明来源没有多别的
func TestServiceSeries_Live(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	snap := otelQueryStub{otel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "gateway", Namespace: "shop"}}}}
	var asked []serviceAsked
	for query, want := range map[string]map[string]any{
		"minutes=10080": {"since": "10080m"},
		"":              {"since": "60m"},
		spanQuery(now.Add(-50*time.Hour), now.Add(-20*time.Hour)): {"since": "51h0m0s", "start_time": now.Add(-50 * time.Hour).Format(time.RFC3339), "end_time": now.Add(-20 * time.Hour).Format(time.RFC3339)},
	} {
		ops := &paramsOps{}
		rec := getSeries(storedServices{otelQueryStub: snap, asked: &asked}, ops, "gateway", query)
		if rec.Code != http.StatusOK || len(ops.sent) != 1 || len(asked) > 0 {
			t.Fatalf("%q：%d %s，下发 %d 次", query, rec.Code, rec.Body, len(ops.sent))
		}
		for _, key := range []string{"since", "start_time", "end_time"} {
			if ops.sent[0][key] != want[key] {
				t.Errorf("%q 带给 Station 的 %s 是 %v，应为 %v", query, key, ops.sent[0][key], want[key])
			}
		}
		if body := rec.Body.String(); !strings.Contains(body, `"source":"live"`) || strings.Contains(body, "total") || strings.Contains(body, "stepSeconds") {
			t.Errorf("%q：%s", query, body)
		}
	}
	for query, says := range map[string]string{
		spanQuery(now.Add(-366*24*time.Hour), now): "365 天",
		"start=" + now.Format(time.RFC3339):        "成对",
	} {
		if rec := getSeries(storedServices{otelQueryStub: snap, asked: &asked}, &paramsOps{}, "gateway", query); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), says) || len(asked) > 0 {
			t.Errorf("%s：%d %s", query, rec.Code, rec.Body)
		}
	}
}
