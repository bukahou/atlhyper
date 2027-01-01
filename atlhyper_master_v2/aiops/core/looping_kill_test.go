package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 反复重启的容器，最近一次是内存到了上限被终止的：说清为什么，不当成又一次新的事；别的原因退出的、很久以前被终止过的不说
func TestLoopingKill(t *testing.T) {
	at := time.Date(2000, 1, 3, 10, 10, 0, 0, time.UTC)
	began := at.Add(-8 * time.Minute)
	for _, c := range []struct {
		name, reason, ended string
		endedAt             time.Time
		want                bool
	}{
		{"反复重启，刚被终止", "CrashLoopBackOff", "OOMKilled", at.Add(-time.Minute), true},
		{"起来了还没就绪，坏起的那一刻被终止", "NotReady", "OOMKilled", began.Add(-30 * time.Second), true},
		{"自己出错退出的", "CrashLoopBackOff", "Error", at.Add(-time.Minute), false},
		{"昨天被终止过，这次是别的事", "NotReady", "OOMKilled", at.Add(-26 * time.Hour), false},
	} {
		e := newIncidentEngine(nil)
		snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "cart-0"}, Containers: []cluster.PodContainerDetail{
			{Name: "app", State: "waiting", RestartCount: 6, LastTerminationReason: c.ended, LastTerminationTime: c.endedAt.Format(time.RFC3339), Limits: map[string]string{"memory": "512Mi"}}}}}}
		e.store = replicaSnapStore{snap: snap}
		risk := &aiops.SubjectRisk{Members: []*aiops.EntityRisk{{EntityKey: "shop/pod/cart-0", EntityType: "pod", Signals: []aiops.RiskSignal{{Metric: containerAnomalyMetric, Reason: c.reason, Score: 0.9}}}}}
		tr := aiops.IncidentTransition{Kind: aiops.TransitionEscalated, IncidentID: "inc-1", ClusterID: "c1", SubjectKey: "shop/deployment/cart", ToState: aiops.StateIncident, EpisodeStartedAt: began, At: at}
		got := e.memoryKillOf(context.Background(), tr, risk)
		if (got != nil) != c.want || got != nil && (!got.Looping || got.First || got.Told || got.Limit != "512Mi" || got.Restarts != 6) {
			t.Errorf("%s：得 %+v", c.name, got)
		}
	}
}
