package observe

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
	"AtlHyper/model_v3/middleware"
)

type listedMiddleware struct{ err error }

func (l listedMiddleware) ListMiddleware(context.Context, string) (*model.MiddlewareList, error) {
	return &model.MiddlewareList{Systems: []model.MiddlewareSystem{
		{ID: "redis/shop/cache", Namespace: "shop", Instances: []model.MiddlewareInstance{{Pod: "cache-1", Role: "redis"}, {Pod: "cache-0", Role: "redis"}, {Pod: "cache-0", Role: "sentinel"}}},
		{ID: "traces/mysql/1"},
	}}, l.err
}

func TestMiddlewareHistory(t *testing.T) {
	const path = "/api/v2/observe/middleware/history"
	points := []metrics.Point{{Timestamp: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Value: 5}}
	answers := &genaiOps{out: map[string]any{command.MetricsMiddlewareHistory: []middleware.Curve{{Key: "storage", Points: points}, {Pod: "cache-0", Key: "memory", Points: points}, {Pod: "cache-1", Key: "memory", Points: points}}}}
	for name, c := range map[string]struct {
		query string
		ops   *genaiOps
		err   error
		want  int
		curve string
	}{
		"主的在前，同一个 Pod 里的哨兵不重复": {"cluster_id=c1&id=redis/shop/cache&hours=6", answers, nil, 200, `"":"" "cache-1":"redis" "cache-0":"redis"`},
		"只从链路里看到的不去问":          {"cluster_id=c1&id=traces/mysql/1", &genaiOps{err: errors.New("不该问")}, nil, 200, ""},
		"没有这一套":                {"cluster_id=c1&id=redis/shop/x", answers, nil, 404, ""},
		"没有写哪一套":               {"cluster_id=c1", answers, nil, 400, ""},
		"还没有收到过":               {"cluster_id=c1&id=redis/shop/cache", answers, model.ErrSnapshotNotReady, 404, ""},
	} {
		rec := httptest.NewRecorder()
		NewMiddlewareHistoryHandler(listedMiddleware{err: c.err}, c.ops).Get(rec, httptest.NewRequest(http.MethodGet, path+"?"+c.query, nil))
		if rec.Code != c.want {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
			continue
		}
		contract.AssertValid(t, http.MethodGet, path, rec.Code, rec.Body.Bytes())
		var got []string
		for _, one := range strings.Split(rec.Body.String(), `{"pod":`)[1:] {
			parts := strings.SplitN(one, ",", 3)
			got = append(got, parts[0]+strings.TrimPrefix(parts[1], `"role"`))
		}
		if text := strings.Join(got, " "); text != c.curve {
			t.Errorf("%s：%s", name, text)
		}
	}
	old := httptest.NewRecorder() // 旧的 Station 不认这一种问法：说得出没有查成，不当成没有数
	NewMiddlewareHistoryHandler(listedMiddleware{}, &genaiOps{err: errors.New("unknown sub_action")}).Get(old, httptest.NewRequest(http.MethodGet, path+"?cluster_id=c1&id=redis/shop/cache", nil))
	if old.Code < 500 {
		t.Errorf("%d %s", old.Code, old.Body)
	}
}

// 写明起止的看那一段；旧的 Station 不认得起止、给到现在为止的，多给的去掉
func TestMiddlewareHistory_FixedSpan(t *testing.T) {
	ops := &genaiOps{out: map[string]any{command.MetricsMiddlewareHistory: []middleware.Curve{{Pod: "cache-0", Key: "memory", Points: []metrics.Point{
		{Timestamp: time.Date(2030, 1, 1, 0, 10, 0, 0, time.UTC), Value: 1}, {Timestamp: time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC), Value: 2}}}}}}
	rec := httptest.NewRecorder()
	NewMiddlewareHistoryHandler(listedMiddleware{}, ops).Get(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/middleware/history?cluster_id=c1&id=redis/shop/cache&start=2030-01-01T00:00:00Z&end=2030-01-01T01:00:00Z", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "2030-01-01T00:10") || strings.Contains(body, "2030-01-01T09:00") || !strings.Contains(body, `"start":"2030-01-01T00:00:00Z"`) {
		t.Errorf("%d %s", rec.Code, body)
	}
}
