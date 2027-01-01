package query

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

type watchStub struct {
	at  time.Time
	err error
}

func (w watchStub) StartedAt(context.Context, string) (time.Time, error) { return w.at, w.err }

// 装之前那一段没在看：问的时间段盖住了开始看的那一刻，就带上它；一直在看的不带
func TestListChanges_RecordedSince(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-24 * time.Hour)
	for name, tc := range map[string]struct {
		started time.Time
		want    string
	}{
		"刚装好":       {now.Add(-10 * time.Minute), "2026-01-10T11:50:00Z"},
		"正好从窗口起点开始": {from, "<nil>"},
		"早就在看":      {now.AddDate(0, -3, 0), "<nil>"},
		"不知道":       {time.Time{}, "<nil>"},
	} {
		t.Run(name, func(t *testing.T) {
			q := NewChangeQuery(&fakeChangeEvents{}, &fakeCommands{}, nil)
			q.watch = watchStub{at: tc.started}
			in := model.ChangeListQuery{ClusterID: "c1", From: from, To: now, Limit: 10}
			flat, err := q.ListChanges(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			rows, err := q.ListChangeRows(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			for which, got := range map[string]*string{"逐条": flat.RecordedSince, "按行": rows.RecordedSince} {
				if deref(got) != tc.want {
					t.Errorf("%s：%q，应为 %q", which, deref(got), tc.want)
				}
			}
		})
	}
}

func TestListChanges_WatchUnreadable(t *testing.T) {
	q := NewChangeQuery(&fakeChangeEvents{}, &fakeCommands{}, nil)
	q.watch = watchStub{err: errors.New("disk")}
	if _, err := q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", Limit: 10}); err == nil {
		t.Error("读不到开始看的时刻：不能照样说成一直在看")
	}
}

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
		q.watch = watchStub{at: tc.started}
		ov, err := q.GetIncidentsOverview(context.Background(), "c1", time.UTC, now)
		if err != nil {
			t.Fatal(err)
		}
		if deref(ov.WatchedSince) != tc.want {
			t.Errorf("%s：%q，应为 %q", name, deref(ov.WatchedSince), tc.want)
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
