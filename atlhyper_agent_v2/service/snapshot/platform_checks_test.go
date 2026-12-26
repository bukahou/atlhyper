package snapshot

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/cluster"
)

type fakePlatform struct {
	latest *cluster.PlatformChecks
	pods   int
}

func (f *fakePlatform) UpdateTargets(s *cluster.ClusterSnapshot) { f.pods = len(s.Pods) }
func (f *fakePlatform) CheckOnce(context.Context)                {}
func (f *fakePlatform) Latest() *cluster.PlatformChecks          { return f.latest }

// 每份快照都带上最近一轮的结果（不等资源变化），并把刚采好的交给检查去更新目标；没接上时不带这一段
func TestCollect_PlatformChecks(t *testing.T) {
	checks := &fakePlatform{latest: &cluster.PlatformChecks{CheckedAt: time.Now(), FromNode: "node-1"}}
	svc := newTestService(func(s *snapshotService) {
		s.podRepo = &mock.PodRepository{ListFn: func(context.Context, string, model.ListOptions) ([]cluster.Pod, error) {
			return []cluster.Pod{{Summary: cluster.PodSummary{Name: "a", Namespace: "shop"}}}, nil
		}}
	}, WithPlatformChecks(checks))
	for range 2 {
		snap, err := svc.Collect(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if snap.Platform != checks.latest || checks.pods != 1 {
			t.Errorf("快照带的 %+v，交给检查的 Pod %d 个", snap.Platform, checks.pods)
		}
		checks.latest = &cluster.PlatformChecks{CheckedAt: time.Now().Add(time.Minute)}
	}
	snap, err := newTestService().Collect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(snap); snap.Platform != nil || strings.Contains(string(raw), `"platform"`) {
		t.Error("没接上检查时不该带这一段")
	}
}
