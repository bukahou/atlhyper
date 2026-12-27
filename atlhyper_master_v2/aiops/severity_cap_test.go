package aiops

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

// 工作负载的严重度按可用副本封顶：可用不少于期望（期望 > 0）时风险到了「严重」也只到「高」；别的情况照风险映射
func TestSubjectRisk_SeverityCap(t *testing.T) {
	serving := func(desired, available, updated int) *WorkloadReplicas {
		return &WorkloadReplicas{Desired: desired, Available: available, Updated: updated}
	}
	cases := []struct {
		name    string
		risk    float64
		serving *WorkloadReplicas
		want    string
		reason  string // 空 = 不封顶
	}{
		{"可用 2/2、新版本 1 个起不来", 1.0, serving(2, 2, 1), "high", SeverityCapOldVersionServing},
		{"可用 2/2、都已是新版本", 0.95, serving(2, 2, 2), "high", SeverityCapReplicasAvailable},
		{"滚动中可用多于期望 3/2", 1.0, serving(2, 3, 1), "high", SeverityCapOldVersionServing},
		{"可用 1/2", 1.0, serving(2, 1, 1), "critical", ""},
		{"可用 0/2", 1.0, serving(2, 0, 0), "critical", ""},
		{"没采到（不挂副本数）", 1.0, nil, "critical", ""},
		{"期望 0 个", 1.0, serving(0, 0, 0), "critical", ""},
		{"风险只到「高」：不算封住", 0.8, serving(2, 2, 1), "high", ""},
		{"风险只到「中」", 0.6, serving(2, 2, 1), "medium", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &SubjectRisk{SubjectKey: "shop/deployment/checkout", RFinal: c.risk, Serving: c.serving}
			got, capped := r.Severity()
			if got != c.want {
				t.Fatalf("严重度 %s，want %s", got, c.want)
			}
			if c.reason == "" {
				if capped != nil {
					t.Fatalf("不该封顶：%+v", capped)
				}
				return
			}
			if capped == nil || capped.Reason != c.reason || capped.RiskSeverity != "critical" || capped.Ceiling != "high" ||
				capped.Available != c.serving.Available || capped.Desired != c.serving.Desired {
				t.Fatalf("封顶：%+v", capped)
			}
		})
	}
}

// 坏的只是没起来的新版本、请求没有变差：停在「中」；请求变差了、旧的不够数了照原来的
func TestSubjectRisk_NewVersionCeiling(t *testing.T) {
	for _, c := range []struct {
		name            string
		available       int
		worse           bool
		want, ceilingAt string
	}{
		{"旧的都在接", 2, false, "medium", "medium"},
		{"旧的都在接，可是请求变差了", 2, true, "high", "high"},
		{"旧的断了一个", 1, false, "critical", ""},
	} {
		r := &SubjectRisk{SubjectKey: "shop/deployment/checkout", RFinal: 0.95, RequestsWorse: c.worse, Serving: &WorkloadReplicas{Desired: 2, Available: c.available, Updated: 1, OldServing: c.available == 2, NewVersionDown: c.available == 2}}
		got, capped := r.Severity()
		if got != c.want || (capped != nil) != (c.ceilingAt != "") || capped != nil && (capped.Ceiling != c.ceilingAt || capped.Reason != SeverityCapOldVersionServing) {
			t.Errorf("%s：%s %+v", c.name, got, capped)
		}
	}
}

// 只按新证据算的风险是依据：全部风险到了「严重」、新证据只到「高」时不算封住
func TestSubjectRisk_SeverityUsesFreshBasis(t *testing.T) {
	r := &SubjectRisk{RFinal: 1.0, Evidence: &SubjectEvidence{FreshRFinal: 0.75}, Serving: &WorkloadReplicas{Desired: 2, Available: 2}}
	if got, capped := r.Severity(); got != "high" || capped != nil {
		t.Fatalf("%s %+v", got, capped)
	}
}

func replicaSnapshot() *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{}
	snap.Deployments = []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 2, Available: 2, Updated: 1}}}
	snap.StatefulSets = []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "db", Replicas: 3, Available: 1, Updated: 3}}}
	snap.DaemonSets = []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Namespace: "infra", Name: "agent", DesiredNumberScheduled: 4, NumberAvailable: 4, UpdatedNumberScheduled: 4}}}
	return snap
}

// 副本数只认这一轮真采到的：这一类沿用上一轮或没采到时不给；不是工作负载、快照里没有这个对象时不给
func TestFreshWorkloadReplicas(t *testing.T) {
	snap := replicaSnapshot()
	for key, want := range map[string]WorkloadReplicas{
		"shop/deployment/checkout": {Desired: 2, Available: 2, Updated: 1},
		"shop/statefulset/db":      {Desired: 3, Available: 1, Updated: 3},
		"infra/daemonset/agent":    {Desired: 4, Available: 4, Updated: 4},
	} {
		if got, ok := FreshWorkloadReplicas(key, snap); !ok || got != want {
			t.Errorf("%s：%+v %v，want %+v", key, got, ok, want)
		}
	}
	for _, key := range []string{"shop/service/checkout", "shop/deployment/gone", "_cluster/node/node-a"} {
		if _, ok := FreshWorkloadReplicas(key, snap); ok {
			t.Errorf("%s 不该有副本数", key)
		}
	}
	for name, stale := range map[string]cluster.StaleKind{
		"沿用上一轮": {Kind: cluster.StaleKindDeployments},
		"没采到":   {Kind: cluster.StaleKindDeployments, Unavailable: true},
	} {
		s := replicaSnapshot()
		s.StaleKinds = []cluster.StaleKind{stale}
		if _, ok := FreshWorkloadReplicas("shop/deployment/checkout", s); ok {
			t.Errorf("%s：不该给副本数", name)
		}
		if _, ok := FreshWorkloadReplicas("shop/statefulset/db", s); !ok {
			t.Errorf("%s：只断了 Deployment，StatefulSet 照给", name)
		}
		if _, ok := WorkloadReplicasOf("shop/deployment/checkout", s); !ok {
			t.Errorf("%s：不看新鲜度的照给（事件详情用）", name)
		}
	}
}

// 给模型读的那一句：两种原因各自的说法，带副本数
func TestSeverityCapText(t *testing.T) {
	old := SeverityCapText(&SeverityCap{Reason: SeverityCapOldVersionServing, RiskSeverity: "critical", Ceiling: "high", Available: 2, Desired: 2})
	if old != "风险已到「严重」的程度，严重度停在「高」：新版本起不来，旧版本还在服务（可用 2 / 2）" {
		t.Errorf("%s", old)
	}
	ok := SeverityCapText(&SeverityCap{Reason: SeverityCapReplicasAvailable, RiskSeverity: "critical", Ceiling: "high", Available: 3, Desired: 3})
	if ok != "风险已到「严重」的程度，严重度停在「高」：可用副本够数（可用 3 / 3）" {
		t.Errorf("%s", ok)
	}
}
