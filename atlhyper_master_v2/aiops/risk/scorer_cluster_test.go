// atlhyper_master_v2/aiops/risk/scorer_cluster_test.go
// 首次异常计时按集群分开：一个集群的上报不改另一个集群的计时
package risk

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/statemachine"
	"AtlHyper/atlhyper_master_v2/aiops/subject"
)

type discardTransitions struct{}

func (discardTransitions) NoteTransition(*aiops.IncidentTransition) {}

func (discardTransitions) OnTransition(context.Context, aiops.IncidentTransition, *aiops.SubjectRisk) {
}

const clusterTestPod = "shop/pod/checkout-1"

func singlePodGraph(clusterID string, extra ...string) *aiops.DependencyGraph {
	g := aiops.NewDependencyGraph(clusterID)
	g.AddNode(clusterTestPod, "pod", "shop", "checkout-1", nil)
	for _, key := range extra {
		g.AddNode(key, "pod", "shop", key, nil)
	}
	g.RebuildIndex()
	return g
}

func breach(key string) []*aiops.AnomalyResult {
	return []*aiops.AnomalyResult{{EntityKey: key, MetricName: "probe_failed", IsAnomaly: true, Score: 1, AbsoluteBreach: true}}
}

// clusterRun cluster-a 的某个对象一直异常、每 10 秒评一次；other 在每轮 cluster-a 之前给 cluster-b 上报一次（nil 表示没有）。
// 返回 cluster-a 每轮的分、首次异常时刻（相对第一轮的秒数），以及第一次进入 incident 的轮次（-1 = 没进）
type clusterRun struct {
	scores      []float64
	firstTimes  []int64
	incidentAt  int
	finalStatus string
}

func runClusterA(t *testing.T, before func(s *Scorer), other func(s *Scorer)) clusterRun {
	t.Helper()
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { return now }
	s := NewScorer(nil)
	s.SetClock(clock)
	m := statemachine.NewStateMachine(discardTransitions{}, func(time.Time) string { return "incident-1" })
	m.SetClock(clock)
	if before != nil {
		before(s)
		now = now.Add(10 * time.Minute)
	}
	gA := singlePodGraph("cluster-a")
	start := now.Unix()
	out := clusterRun{incidentAt: -1}
	for i := 0; i <= 60; i++ {
		if other != nil {
			other(s)
		}
		s.Calculate("cluster-a", gA, breach(clusterTestPod), nil)
		r := s.GetEntityRisk("cluster-a", clusterTestPod)
		out.scores = append(out.scores, r.RFinal)
		out.firstTimes = append(out.firstTimes, r.FirstAnomaly-start)
		m.Evaluate(context.Background(), "cluster-a", subject.AggregateBySubject(s.GetEntityRiskMap("cluster-a"), nil))
		if out.incidentAt < 0 && m.GetEntry("cluster-a", clusterTestPod).CurrentState == aiops.StateIncident {
			out.incidentAt = i
		}
		now = now.Add(10 * time.Second)
	}
	out.finalStatus = string(m.GetEntry("cluster-a", clusterTestPod).CurrentState)
	return out
}

func TestScorer_FirstAnomalyIsolatedPerCluster(t *testing.T) {
	gB := singlePodGraph("cluster-b", "shop/pod/gateway-1")
	alone := runClusterA(t, nil, nil)
	if alone.incidentAt < 0 {
		t.Fatalf("single cluster never escalated: final state %s", alone.finalStatus)
	}
	cases := map[string]struct {
		before func(s *Scorer)
		other  func(s *Scorer)
	}{
		"other cluster healthy, same name": {other: func(s *Scorer) {
			s.Calculate("cluster-b", gB, []*aiops.AnomalyResult{{EntityKey: clusterTestPod, MetricName: "probe_failed"}}, nil)
		}},
		"other cluster, different entity anomalous": {other: func(s *Scorer) {
			s.Calculate("cluster-b", gB, breach("shop/pod/gateway-1"), nil)
		}},
		"other cluster, no anomalies at all": {other: func(s *Scorer) {
			s.Calculate("cluster-b", gB, nil, nil)
		}},
		"same name anomalous in other cluster 10 minutes earlier": {before: func(s *Scorer) {
			s.Calculate("cluster-b", gB, breach(clusterTestPod), nil)
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := runClusterA(t, c.before, c.other)
			if got.incidentAt != alone.incidentAt {
				t.Errorf("escalated at round %d, single cluster at round %d", got.incidentAt, alone.incidentAt)
			}
			for i := range alone.scores {
				if got.scores[i] != alone.scores[i] || got.firstTimes[i] != alone.firstTimes[i] {
					t.Fatalf("round %d: score %.4f first %d, single cluster score %.4f first %d",
						i, got.scores[i], got.firstTimes[i], alone.scores[i], alone.firstTimes[i])
				}
			}
		})
	}
}

// 同名对象在两个集群各自计时：cluster-b 恢复只清 cluster-b 的计时
func TestScorer_RecoveryClearsOnlyOwnCluster(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := NewScorer(nil)
	s.SetClock(func() time.Time { return now })
	g := singlePodGraph("x")
	s.Calculate("cluster-a", g, breach(clusterTestPod), nil)
	firstA := s.GetEntityRisk("cluster-a", clusterTestPod).FirstAnomaly
	now = now.Add(time.Minute)
	s.Calculate("cluster-b", g, breach(clusterTestPod), nil)
	firstB := s.GetEntityRisk("cluster-b", clusterTestPod).FirstAnomaly
	if firstB == firstA {
		t.Fatalf("cluster-b reused cluster-a's first anomaly time %d", firstA)
	}
	now = now.Add(time.Minute)
	s.Calculate("cluster-b", g, nil, nil) // cluster-b 恢复
	if got := s.GetEntityRisk("cluster-b", clusterTestPod).FirstAnomaly; got != 0 {
		t.Errorf("cluster-b first anomaly after recovery = %d, want 0", got)
	}
	now = now.Add(time.Minute)
	s.Calculate("cluster-a", g, breach(clusterTestPod), nil)
	if got := s.GetEntityRisk("cluster-a", clusterTestPod).FirstAnomaly; got != firstA {
		t.Errorf("cluster-a first anomaly = %d, want %d (unchanged)", got, firstA)
	}
}
