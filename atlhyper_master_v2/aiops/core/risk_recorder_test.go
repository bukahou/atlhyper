package core

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type fakeRiskRepo struct {
	mu       sync.Mutex
	recorded []database.RiskPoint
	deletes  []time.Time
	fail     bool
}

func (f *fakeRiskRepo) Record(_ context.Context, _ string, at time.Time, score float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("db locked")
	}
	f.recorded = append(f.recorded, database.RiskPoint{At: at, Score: score})
	return nil
}
func (f *fakeRiskRepo) ListSince(context.Context, string, time.Time) ([]database.RiskPoint, error) {
	return nil, nil
}
func (f *fakeRiskRepo) DeleteBefore(_ context.Context, before time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, before)
	return 0, nil
}

// 每分钟只记第一份；写失败的那一分钟下一份快照重试；第一次写与满一天后各清理一次
func TestRiskHistoryRecorder_OncePerMinute(t *testing.T) {
	repo := &fakeRiskRepo{}
	r := newRiskHistoryRecorder(context.Background(), repo)
	base := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)

	r.Observe("c1", 10, base.Add(5*time.Second))
	r.wait()
	r.Observe("c1", 11, base.Add(15*time.Second))
	r.wait()
	r.Observe("c1", 20, base.Add(65*time.Second))
	r.wait()
	if len(repo.recorded) != 2 || repo.recorded[0].Score != 10 || repo.recorded[1].Score != 20 || !repo.recorded[1].At.Equal(base.Add(time.Minute)) {
		t.Fatalf("每分钟一点：%+v", repo.recorded)
	}

	repo.fail = true
	r.Observe("c1", 30, base.Add(125*time.Second))
	r.wait()
	repo.fail = false
	r.Observe("c1", 31, base.Add(130*time.Second))
	r.wait()
	if len(repo.recorded) != 3 || repo.recorded[2].Score != 31 {
		t.Errorf("写失败后重试：%+v", repo.recorded)
	}

	r.Observe("c1", 5, base.Add(25*time.Hour))
	r.wait()
	if len(repo.deletes) != 2 || !repo.deletes[1].Equal(base.Add(25*time.Hour).Add(-riskRetention)) {
		t.Errorf("清理：%v", repo.deletes)
	}
}
