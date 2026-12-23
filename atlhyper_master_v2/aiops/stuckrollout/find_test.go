package stuckrollout

import (
	"math"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

var now = time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)

func ago(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }

func podOf(owner, name string, created time.Time, ready bool, c cluster.PodContainerDetail) cluster.Pod {
	c.Name, c.Ready = "app", ready
	p := cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name, OwnerKind: "ReplicaSet", OwnerName: owner, CreatedAt: created}, Containers: []cluster.PodContainerDetail{c}}
	status := map[bool]string{true: "True", false: "False"}[ready]
	p.Status.Conditions = []cluster.PodCondition{{Type: "Ready", Status: status, LastTransitionTime: created.Add(time.Minute).Format(time.RFC3339)}}
	return p
}

// rolling 一次两个副本的发布：旧的都在，新的一个在起；change 再改样子
func rolling(change func(*cluster.ClusterSnapshot, *cluster.Deployment)) *cluster.ClusterSnapshot {
	two, running := int32(2), cluster.PodContainerDetail{State: "running"}
	snap := &cluster.ClusterSnapshot{FetchedAt: now,
		ReplicaSets: []cluster.ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-1", OwnerKind: "Deployment", OwnerName: "checkout", CreatedAt: ago(900)}, Replicas: 2, AvailableReplicas: 2, Revision: "1"},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-2", OwnerKind: "Deployment", OwnerName: "checkout", CreatedAt: ago(12)}, Replicas: 1, Revision: "2"}},
		Pods: []cluster.Pod{podOf("checkout-1", "a", ago(900), true, running), podOf("checkout-1", "b", ago(900), true, running), podOf("checkout-2", "c", ago(12), false, running)}}
	snap.Deployments = []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 2, Updated: 1, Ready: 2, Available: 2, Generation: 2},
		Spec: cluster.DeploymentSpec{Replicas: &two}, Status: cluster.DeploymentStatus{ObservedGeneration: 2, Replicas: 3, UpdatedReplicas: 1,
			Conditions: []cluster.DeploymentCondition{{Type: "Progressing", Status: "False", Reason: "ProgressDeadlineExceeded", LastUpdateTime: ago(2)}}}}}
	if change != nil {
		change(snap, &snap.Deployments[0])
	}
	return snap
}

func conditions(list ...cluster.DeploymentCondition) func(*cluster.ClusterSnapshot, *cluster.Deployment) {
	return func(_ *cluster.ClusterSnapshot, d *cluster.Deployment) { d.Status.Conditions = list }
}

func newPod(c cluster.PodContainerDetail) func(*cluster.ClusterSnapshot, *cluster.Deployment) {
	return func(snap *cluster.ClusterSnapshot, _ *cluster.Deployment) {
		snap.Pods[2] = podOf("checkout-2", "c", ago(12), false, c)
	}
}

func TestFindDeployment(t *testing.T) {
	for _, c := range []struct {
		name  string
		snap  *cluster.ClusterSnapshot
		words string // 空 = 不算卡住
	}{
		{"K8s 说过了期限", rolling(nil), "新版本 12 分钟没起来，旧版本还在接请求；容器 app 在运行，就绪检查一直没过"},
		{"拉不到镜像", rolling(newPod(cluster.PodContainerDetail{State: "waiting", StateReason: "ImagePullBackOff"})), "新版本 12 分钟没起来，旧版本还在接请求；容器 app 拉不到镜像"},
		{"反复崩", rolling(newPod(cluster.PodContainerDetail{State: "running", RestartCount: 4})), "新版本 12 分钟没起来，旧版本还在接请求；容器 app 起来就退出"},
		{"配置有误", rolling(newPod(cluster.PodContainerDetail{State: "waiting", StateReason: "CreateContainerConfigError"})), "新版本 12 分钟没起来，旧版本还在接请求；容器 app 建不起来"},
		{"排不上节点", rolling(func(s *cluster.ClusterSnapshot, _ *cluster.Deployment) {
			s.Pods[2].Status.Conditions = []cluster.PodCondition{{Type: "PodScheduled", Status: "False", Reason: "Unschedulable"}}
		}), "新版本 12 分钟没起来，旧版本还在接请求；新的 Pod 排不上节点"},
		{"配额不够，建不出 Pod", rolling(func(s *cluster.ClusterSnapshot, d *cluster.Deployment) {
			s.Pods = s.Pods[:2]
			d.Status.Conditions = append(d.Status.Conditions, cluster.DeploymentCondition{Type: "ReplicaFailure", Status: "True", Reason: "FailedCreate"})
		}), "新版本 12 分钟没起来，旧版本还在接请求；建不出新的 Pod"},
		{"一个能用的都没有", rolling(func(_ *cluster.ClusterSnapshot, d *cluster.Deployment) { d.Summary.Available = 0 }), "新版本 12 分钟没起来，现在没有能接请求的副本；容器 app 在运行，就绪检查一直没过"},
		{"期限写成不设：按最近一次有进展算", rolling(func(_ *cluster.ClusterSnapshot, d *cluster.Deployment) {
			never := int32(math.MaxInt32)
			d.Spec.ProgressDeadlineSeconds = &never
			d.Status.Conditions = []cluster.DeploymentCondition{{Type: "Progressing", Status: "True", Reason: "ReplicaSetUpdated", LastUpdateTime: ago(11)}}
		}), "新版本 11 分钟没起来，旧版本还在接请求；容器 app 在运行，就绪检查一直没过"},
		{"快照里没有条件：按新 Pod 建出来算", rolling(conditions()), "新版本 12 分钟没起来，旧版本还在接请求；容器 app 在运行，就绪检查一直没过"},

		{"早就没人管了", rolling(conditions(cluster.DeploymentCondition{Type: "Progressing", Status: "False", Reason: "ProgressDeadlineExceeded", LastUpdateTime: ago(60 * 24 * 40)})), "新版本 40 天没起来，旧版本还在接请求；容器 app 在运行，就绪检查一直没过"},
		{"还没到期限", rolling(conditions(cluster.DeploymentCondition{Type: "Progressing", Status: "True", Reason: "ReplicaSetUpdated", LastUpdateTime: ago(9)})), ""},
		{"期限写了半小时", rolling(func(_ *cluster.ClusterSnapshot, d *cluster.Deployment) {
			half := int32(1800)
			d.Spec.ProgressDeadlineSeconds = &half
			d.Status.Conditions = nil
		}), ""},
		{"发布完了", rolling(conditions(cluster.DeploymentCondition{Type: "Progressing", Status: "True", Reason: "NewReplicaSetAvailable", LastUpdateTime: ago(300)})), ""},
		{"被人暂停", rolling(func(_ *cluster.ClusterSnapshot, d *cluster.Deployment) { d.Summary.Paused = true }), ""},
		{"缩到 0", rolling(func(_ *cluster.ClusterSnapshot, d *cluster.Deployment) { zero := int32(0); d.Spec.Replicas = &zero }), ""},
		{"控制器还没看到新的改动", rolling(func(_ *cluster.ClusterSnapshot, d *cluster.Deployment) { d.Summary.Generation = 3 }), ""},
		{"没有条件，节点断了少了副本", rolling(func(_ *cluster.ClusterSnapshot, d *cluster.Deployment) {
			d.Status.Conditions, d.Status.Replicas, d.Summary.Updated = nil, 1, 1
		}), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			found := Find(c.snap, now.Add(time.Hour)) // 时刻取快照自己的
			switch {
			case c.words == "" && len(found) > 0:
				t.Errorf("不该算卡住：%s", found[0].Words(now))
			case c.words != "" && len(found) != 1:
				t.Errorf("该算卡住，没找到：%v", found)
			case c.words != "" && (found[0].Words(now) != c.words || found[0].SubjectKey != "shop/deployment/checkout"):
				t.Errorf("说成了 %s %s\n应为 %s", found[0].SubjectKey, found[0].Words(now), c.words)
			}
		})
	}
}

func TestFindOneByOne(t *testing.T) {
	build := func(ready bool, created time.Time, strategy string) *cluster.ClusterSnapshot {
		snap := &cluster.ClusterSnapshot{FetchedAt: now}
		for i, name := range []string{"db-0", "db-1"} {
			p := podOf("db", name, ago(900), true, cluster.PodContainerDetail{State: "running"})
			if i == 1 {
				p = podOf("db", name, created, ready, cluster.PodContainerDetail{State: "running"})
			}
			p.Summary.OwnerKind = "StatefulSet"
			snap.Pods = append(snap.Pods, p)
		}
		snap.StatefulSets = []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "db", Replicas: 2, Available: 1}, Spec: cluster.StatefulSetSpec{UpdateStrategy: &cluster.UpdateStrategy{Type: strategy}},
			Status: cluster.StatefulSetStatus{CurrentRevision: "db-1", UpdateRevision: "db-2"}}}
		return snap
	}
	for _, c := range []struct {
		name string
		snap *cluster.ClusterSnapshot
		want int
	}{
		{"换第一个就卡住", build(false, ago(13), "RollingUpdate"), 1},
		{"刚换不久", build(false, ago(6), "RollingUpdate"), 0},
		{"都就绪，在等下一个", build(true, ago(13), "RollingUpdate"), 0},
		{"要人自己删 Pod 的", build(false, ago(13), "OnDelete"), 0},
	} {
		if got := Find(c.snap, now); len(got) != c.want {
			t.Errorf("%s：找到 %v", c.name, got)
		} else if c.want == 1 && (got[0].SubjectKey != "shop/statefulset/db" || got[0].Reason != aiops.RolloutNotReady || !got[0].OldServing) {
			t.Errorf("%s：%+v", c.name, got[0])
		}
	}
}
