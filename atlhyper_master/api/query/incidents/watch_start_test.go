package incidents

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 事件页的汇总：开始看的时刻落在最近 7 天里才带上
func TestIncidentsOverview_WatchedSince(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		started time.Time
		want    string
	}{
		"昨天装的":  {now.Add(-26 * time.Hour), "2026-01-09T10:00:00Z"},
		"两周前装的": {now.AddDate(0, 0, -14), "<nil>"},
	} {
		q := NewAIOpsQuery(nil, emptyEngine{}, nil, nil)
		q.Watch = querytest.WatchStub{At: tc.started}
		ov, err := q.GetIncidentsOverview(context.Background(), "c1", time.UTC, now)
		if err != nil {
			t.Fatal(err)
		}
		if querytest.Deref(ov.WatchedSince) != tc.want {
			t.Errorf("%s：%q，应为 %q", name, querytest.Deref(ov.WatchedSince), tc.want)
		}
	}
}

// emptyEngine 一起事件都没有
type emptyEngine struct{ aiops.Engine }

func (emptyEngine) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return nil, 0, nil
}
func (emptyEngine) GetIncidentStats(context.Context, string, time.Time) *aiops.IncidentStats {
	return nil
}
