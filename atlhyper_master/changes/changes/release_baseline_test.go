package changes

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

type fakeBaselines struct{ calls []string }

func (f *fakeBaselines) UsualAtRelease(_ context.Context, clusterID, workloadKey string) map[string][]model.ReleaseUsualRange {
	f.calls = append(f.calls, clusterID+" "+workloadKey)
	return map[string][]model.ReleaseUsualRange{"checkout": {{Metric: "p99Ms", High: 400}}}
}

// 发布那一刻记下工作负载背后各服务平时的范围（之后一直拿它判变没变坏）；扩缩容等别的种类不记
func TestRecorder_RolloutRecordsUsualAtRelease(t *testing.T) {
	src, repo, b := &fakeSource{}, &fakeRepo{}, &fakeBaselines{}
	r := NewChangeRecorder(src, repo).WithReleaseBaselines(b)
	for i, s := range []*cluster.ClusterSnapshot{
		{Deployments: []cluster.Deployment{deployment("checkout", "checkout:v1", 3)}},
		{Deployments: []cluster.Deployment{deployment("checkout", "checkout:v2", 3)}},
		{Deployments: []cluster.Deployment{deployment("checkout", "checkout:v2", 5)}},
	} {
		s.FetchedAt = t0.Add(time.Duration(i) * 10 * time.Second)
		src.snap = s
		r.OnSnapshot("c1")
	}
	if len(repo.events) != 2 {
		t.Fatalf("%+v", repo.events)
	}
	want := `"usualAtRelease":{"checkout":[{"metric":"p99Ms","high":400,"learning":false}]}`
	if repo.events[0].Kind != KindRollout || !strings.Contains(repo.events[0].Detail, want) {
		t.Errorf("发布的详情里应记下当时的平时范围：%s", repo.events[0].Detail)
	}
	if strings.Contains(repo.events[1].Detail, "usualAtRelease") || repo.events[1].ReleaseCheck != "" {
		t.Errorf("扩缩容不记、也不等着看有没有变差：%s %q", repo.events[1].Detail, repo.events[1].ReleaseCheck)
	}
	if repo.events[0].ReleaseCheck != model.ReleaseCheckPending {
		t.Errorf("发布标上等着看有没有变差：%q", repo.events[0].ReleaseCheck)
	}
	if len(b.calls) != 1 || b.calls[0] != "c1 shop/deployment/checkout" {
		t.Errorf("只为发布取一次：%v", b.calls)
	}
}

// Master 重启后按 ReplicaSet 补记的发布也记（这时的平时范围是重启前存下的基线）
func TestOnSnapshot_BackfilledRolloutRecordsUsualAtRelease(t *testing.T) {
	now := t0
	repo := &latestRepo{latest: map[string]time.Time{}}
	snap := &cluster.ClusterSnapshot{FetchedAt: now, Deployments: []cluster.Deployment{deployment("api", "api:v2", 1)},
		ReplicaSets: []cluster.ReplicaSet{rs("1", "api:v1", now.Add(-2*time.Hour)), rs("2", "api:v2", now.Add(-10*time.Minute))}}
	b := &fakeBaselines{}
	r := NewChangeRecorder(&fakeSource{snap: snap}, repo).WithReleaseBaselines(b)
	r.now = func() time.Time { return now }
	r.OnSnapshot("c1")
	if len(repo.events) != 1 || repo.events[0].ReleaseCheck != model.ReleaseCheckPending || !strings.Contains(repo.events[0].Detail, `"usualAtRelease":{"checkout"`) {
		t.Errorf("补记的发布也记下平时的范围：%+v", repo.events)
	}
}

// 没接上（如测试、或基线模块没启用）时什么也不记，发布照常
func TestRecorder_NoBaselinesRecordsNothing(t *testing.T) {
	rounds := feed(t,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "checkout:v1", 3)}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "checkout:v2", 3)}},
	)
	if len(rounds[1]) != 1 || strings.Contains(rounds[1][0], "usualAtRelease") {
		t.Errorf("%v", rounds[1])
	}
}
