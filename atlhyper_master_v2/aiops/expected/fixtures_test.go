package expected

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// 固定时钟：一次真实发布的时刻，t0 = 新 ReplicaSet 建立
var t0 = time.Date(2026, 1, 5, 3, 34, 8, 0, time.UTC)

func at(seconds int) time.Time { return t0.Add(time.Duration(seconds) * time.Second) }

func i32(n int32) *int32 { return &n }

type fakeSnaps struct {
	snap *cluster.ClusterSnapshot
	err  error
}

func (f *fakeSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return f.snap, f.err }

// fakeRollouts 变更记录：工作负载键 → 发布时刻
type fakeRollouts struct {
	at  map[string]time.Time
	err error
}

func (f *fakeRollouts) LastRolloutAt(_ context.Context, _, key string, from, to time.Time) (time.Time, bool, error) {
	if f.err != nil {
		return time.Time{}, false, f.err
	}
	got, ok := f.at[key]
	if !ok || got.Before(from) || got.After(to) {
		return time.Time{}, false, nil
	}
	return got, true, nil
}

var errRead = errors.New("读库失败")

func rs(owner, name, revision string, created time.Time, replicas, available int32) cluster.ReplicaSet {
	return cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Name: name, Namespace: "shop", OwnerKind: "Deployment", OwnerName: owner, CreatedAt: created},
		Revision: revision, Replicas: replicas, AvailableReplicas: available}
}

func pod(ownerKind, owner, name string, created time.Time) cluster.Pod {
	app := map[string]string{"app": "checkout"}
	return cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: "shop", OwnerKind: ownerKind, OwnerName: owner, CreatedAt: created}, Labels: app}
}

func ready(p cluster.Pod, since time.Time) cluster.Pod {
	p.Status.Conditions = []cluster.PodCondition{{Type: "Ready", Status: "True", LastTransitionTime: since.Format(time.RFC3339)}}
	return p
}

// deleting 正在删除：requested 发起，宽限 30 秒
func deleting(p cluster.Pod, requested time.Time) cluster.Pod {
	grace := int64(30)
	due := requested.Add(30 * time.Second)
	p.Summary.DeletionTimestamp, p.Summary.DeletionGracePeriodSeconds = &due, &grace
	return p
}

func progressing(reason string, updated time.Time) cluster.DeploymentCondition {
	status := "True"
	if reason == reasonDeadlineExceeded {
		status = "False"
	}
	// lastTransitionTime 在发布之间不变：拿它当完成时刻会差几个月
	return cluster.DeploymentCondition{Type: conditionProgressing, Status: status, Reason: reason, LastUpdateTime: updated, LastTransitionTime: t0.AddDate(0, -3, 0)}
}

func deployment(name, strategy string, conditions ...cluster.DeploymentCondition) cluster.Deployment {
	return cluster.Deployment{
		Summary:  cluster.DeploymentSummary{Name: name, Namespace: "shop", Generation: 7},
		Spec:     cluster.DeploymentSpec{Replicas: i32(1), Strategy: &cluster.DeploymentStrategy{Type: strategy}, ProgressDeadlineSeconds: i32(600)},
		Template: cluster.PodTemplate{Labels: map[string]string{"app": name}},
		Status:   cluster.DeploymentStatus{ObservedGeneration: 7, Conditions: conditions},
	}
}

func service(name string) cluster.Service {
	return cluster.Service{Summary: cluster.ServiceSummary{Name: name, Namespace: "shop"}, Selector: map[string]string{"app": name}}
}

// released 停旧起新的 checkout 已经发布完：新 ReplicaSet 在 t0 建立，17 秒后全部可用；快照取在 fetched
func released(fetched time.Time) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		FetchedAt:   fetched,
		Routes:      []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/checkout"}}},
		Services:    []cluster.Service{service("checkout")},
		Deployments: []cluster.Deployment{deployment("checkout", strategyRecreate, progressing(reasonNewRSAvailable, at(17)))},
		ReplicaSets: []cluster.ReplicaSet{rs("checkout", "checkout-old", "318", t0.Add(-time.Hour), 0, 0), rs("checkout", "checkout-new", "319", t0, 1, 1)},
		Pods:        []cluster.Pod{ready(pod("ReplicaSet", "checkout-new", "checkout-new-a", t0), at(17))},
	}
}

// inProgress 同一次发布还没完成：新 Pod 没就绪，条件写着正在推进
func inProgress(fetched time.Time) *cluster.ClusterSnapshot {
	snap := released(fetched)
	snap.Deployments[0].Status.Conditions = []cluster.DeploymentCondition{progressing("ReplicaSetUpdated", at(1))}
	snap.ReplicaSets[1].AvailableReplicas = 0
	snap.Pods = []cluster.Pod{pod("ReplicaSet", "checkout-new", "checkout-new-a", t0)}
	return snap
}

// unreachable 从外面打不开 shop.example.com，从 broke 开始、到 now 还断着
func unreachable(broke, now time.Time) aiops.InterruptionQuery {
	return aiops.InterruptionQuery{ClusterID: "c1", Subject: "shop/ingress/checkout", Host: "shop.example.com", Signal: aiops.SignalUnreachable,
		BrokeAt: broke, State: aiops.InterruptionDown, Now: now}
}

func with(q aiops.InterruptionQuery, state aiops.InterruptionState) aiops.InterruptionQuery {
	q.State = state
	return q
}
