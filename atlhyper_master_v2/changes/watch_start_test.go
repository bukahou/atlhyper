package changes

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

type watchStub struct {
	calls []time.Time
	fail  error
}

func (w *watchStub) Start(_ context.Context, _ string, at time.Time) error {
	w.calls = append(w.calls, at)
	return w.fail
}

// 第一次收到快照时记下「从这时开始看」，成功一次就不再写；没写成的下一份再试
func TestRecorder_WatchStart(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	w := &watchStub{fail: errors.New("database is locked")}
	r := NewChangeRecorder(&fakeSource{snap: &cluster.ClusterSnapshot{}}, &fakeRepo{}).WithWatchStart(w)
	r.now = func() time.Time { return at }
	r.OnSnapshot("c1")
	w.fail = nil
	at = at.Add(time.Minute)
	r.OnSnapshot("c1")
	at = at.Add(time.Minute)
	r.OnSnapshot("c1")
	if len(w.calls) != 2 || !w.calls[1].Equal(at.Add(-time.Minute)) {
		t.Errorf("失败的下一份再试、成功后不再写：%v", w.calls)
	}
}
