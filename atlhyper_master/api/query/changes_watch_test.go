package query

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
)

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
			q.watch = querytest.WatchStub{At: tc.started}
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
				if querytest.Deref(got) != tc.want {
					t.Errorf("%s：%q，应为 %q", which, querytest.Deref(got), tc.want)
				}
			}
		})
	}
}

func TestListChanges_WatchUnreadable(t *testing.T) {
	q := NewChangeQuery(&fakeChangeEvents{}, &fakeCommands{}, nil)
	q.watch = querytest.WatchStub{Err: errors.New("disk")}
	if _, err := q.ListChanges(context.Background(), model.ChangeListQuery{ClusterID: "c1", Limit: 10}); err == nil {
		t.Error("读不到开始看的时刻：不能照样说成一直在看")
	}
}
