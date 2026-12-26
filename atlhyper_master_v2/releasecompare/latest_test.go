package releasecompare

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// nowSnap 与 fakeSnap 同一个工作负载，另带现在（快照那一段）的服务统计
type nowSnap struct{ services []apm.APMService }

func (s nowSnap) GetSnapshot(ctx context.Context, id string) (*cluster.ClusterSnapshot, error) {
	snap, _ := fakeSnap{}.GetSnapshot(ctx, id)
	snap.OTel = &cluster.OTelSnapshot{APMServices: s.services}
	return snap, nil
}

// 只看最近一次：判成变坏时再拿现在的数比当时的上沿，还高着是 still_worse，回来了是 recovered，现在没有请求说不出
func TestLatestRelease_NowVersusRangeAtRelease(t *testing.T) {
	at, older := now.Add(-2*time.Hour), now.Add(-5*time.Hour)
	usual := `{"usualAtRelease":{"web":[{"metric":"errorPct","high":3,"learning":false},{"metric":"p99Ms","high":400,"learning":false}]}}`
	cases := []struct {
		name     string
		after    apm.APMService
		services []apm.APMService
		verdict  string
		want     string
	}{
		{"变坏了，现在还高", svc99(500, 0.99, 193, 900), []apm.APMService{svc99(200, 0.99, 180, 850)}, model.ReleaseVerdictWorse, model.ReleaseStillWorse},
		{"变坏过，现在回来了", svc99(500, 0.99, 193, 900), []apm.APMService{svc99(200, 0.99, 60, 200)}, model.ReleaseVerdictWorse, model.ReleaseRecovered},
		{"变坏过，现在没有请求", svc99(500, 0.99, 193, 900), nil, model.ReleaseVerdictWorse, ""},
		{"没有变坏", svc99(500, 0.99, 60, 200), []apm.APMService{svc99(200, 0.99, 180, 850)}, model.ReleaseVerdictNormal, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fa := &fakeAPM{stats: map[string]apm.APMService{stamp(at.Add(-Side)): svc99(600, 0.99, 52, 150), stamp(at): c.after}}
			cmp := NewReleaseComparer(Deps{Snapshots: nowSnap{c.services}, Changes: changesWithDetails{[]model.ChangeItem{rollout("old", older, usual), rollout("new", at, usual)}},
				APM: fa, Now: func() time.Time { return now }})
			got, err := cmp.LatestRelease(context.Background(), "c1", "shop", "web", now.Add(-24*time.Hour), now)
			if err != nil || got == nil {
				t.Fatalf("%+v %v", got, err)
			}
			if got.Change.ID != "new" || got.Compare.Verdict.Status != c.verdict || got.Now != c.want {
				t.Errorf("%s verdict=%s now=%q", got.Change.ID, got.Compare.Verdict.Status, got.Now)
			}
			if len(fa.calls) != 2 {
				t.Errorf("只比最近一次的前后两段：%d 次查询", len(fa.calls))
			}
		})
	}
}

// 这段时间没有发布：没有可说的，不是出错
func TestLatestRelease_None(t *testing.T) {
	c := NewReleaseComparer(Deps{Snapshots: fakeSnap{}, Changes: changesWithDetails{}, APM: &fakeAPM{}, Now: func() time.Time { return now }})
	if got, err := c.LatestRelease(context.Background(), "c1", "shop", "web", now.Add(-time.Hour), now); got != nil || err != nil {
		t.Errorf("%+v %v", got, err)
	}
}
