package convert

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func detailSnap() *cluster.ClusterSnapshot {
	t0 := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	pod := func(name, ownerKind, owner, phase string, restarts int32) cluster.Pod {
		p := cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: "shop", OwnerKind: ownerKind, OwnerName: owner, NodeName: "node-1", CreatedAt: t0},
			Status: cluster.PodStatus{Phase: phase, Restarts: restarts}, Labels: map[string]string{"app": "api", "tier": "web"}}
		if phase == "Running" {
			p.Status.Conditions = []cluster.PodCondition{{Type: "Ready", Status: "True"}}
		}
		return p
	}
	job := func(name string, start time.Time, secs int, done bool) cluster.Job {
		end := start.Add(time.Duration(secs) * time.Second)
		j := cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: name, OwnerKind: "CronJob", OwnerName: "sync"}, StartTime: &start}
		if done {
			j.Complete, j.Succeeded, j.FinishTime = true, 1, &end
		} else {
			j.Active = 1
		}
		return j
	}
	return &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "api-abc", OwnerKind: "Deployment", OwnerName: "api"}}},
		Pods: []cluster.Pod{
			pod("api-abc-1", "ReplicaSet", "api-abc", "Running", 0),
			pod("api-abc-2", "ReplicaSet", "api-abc", "Pending", 0),
			pod("other", "ReplicaSet", "x", "Running", 0),
		},
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Name: "api", Namespace: "shop"}, Selector: map[string]string{"app": "api"}},
			{Summary: cluster.ServiceSummary{Name: "db", Namespace: "shop"}, Selector: map[string]string{"app": "db"}},
		},
		Jobs: []cluster.Job{job("sync-1", t0, 600, true), job("sync-2", t0.Add(time.Hour), 720, true), job("sync-3", t0.Add(2*time.Hour), 900, true), job("sync-4", t0.Add(3*time.Hour), 0, false)},
	}
}

func TestDeploymentDetail_PodsServicesStrategy(t *testing.T) {
	snap := detailSnap()
	d := cluster.Deployment{
		Summary:  cluster.DeploymentSummary{Name: "api", Namespace: "shop", Replicas: 2, Ready: 1, Updated: 2},
		Spec:     cluster.DeploymentSpec{Strategy: &cluster.DeploymentStrategy{Type: "RollingUpdate", RollingUpdate: &cluster.RollingUpdateStrategy{MaxUnavailable: "1", MaxSurge: "25%"}}, Selector: &cluster.LabelSelector{MatchLabels: map[string]string{"tier": "web", "app": "api"}}},
		Template: cluster.PodTemplate{Labels: map[string]string{"app": "api", "tier": "web"}, Containers: []cluster.ContainerDetail{{Name: "app", Image: "api:v2", Requests: map[string]string{"cpu": "200m", "memory": "256Mi"}, ReadinessProbe: &cluster.Probe{Type: "httpGet", Path: "/healthz", Port: 8080}, LivenessProbe: &cluster.Probe{Type: "tcpSocket", Port: 8080}}}},
	}
	got := DeploymentDetail(&d, snap, nil, relatedNow)
	if len(got.Pods) != 2 || got.Pods[0].Name != "api-abc-2" {
		t.Errorf("Pod（经 ReplicaSet 找、有问题的在前）：%+v", got.Pods)
	}
	if len(got.Services) != 1 || got.Services[0].Name != "api" {
		t.Errorf("选中它的 Service：%+v", got.Services)
	}
	if got.Strategy.Type != "rolling_update" || got.Strategy.MaxSurge != "25%" || got.Selector != "app=api,tier=web" || got.UpdatedAt != nil {
		t.Errorf("更新方式 / 选择器：%+v %s", got.Strategy, got.Selector)
	}
	c := got.Containers[0]
	if *c.Requests.CPUCores != 0.2 || *c.Requests.MemoryBytes != 256<<20 || c.Limits.CPUCores != nil || c.Readiness.Type != "http" || c.Liveness.Type != "tcp" {
		t.Errorf("容器 %+v", c)
	}
	if got.Status.Code != model.WorkloadDegraded {
		t.Errorf("状态 %+v", got.Status)
	}
}

func TestJobAndCronJobDetail(t *testing.T) {
	snap := detailSnap()
	running := &snap.Jobs[3]
	j := JobDetail(running, snap, relatedNow)
	if j.Owner == nil || j.Owner.Kind != "cronjob" || j.TypicalSeconds == nil || *j.TypicalSeconds != 720 || j.Result.Code != model.JobRunning {
		t.Errorf("Job：%+v", j)
	}
	cj := CronJobDetail(&cluster.CronJob{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "sync"}, Schedule: "30 13 * * *", ConcurrencyPolicy: "Forbid"}, snap, relatedNow)
	if len(cj.Runs) != 4 || cj.Runs[0].Job != "sync-4" || cj.ConcurrencyPolicy != "forbid" || *cj.TypicalSeconds != 720 {
		t.Errorf("CronJob：%+v", cj)
	}
}

func TestPodDetail_OwnerAndContainers(t *testing.T) {
	snap := detailSnap()
	p := snap.Pods[0]
	p.Containers = []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: true, RestartCount: 2, LastTerminationReason: "OOMKilled", LastTerminationTime: "2026-12-01T05:10:00Z",
		Envs: []cluster.EnvVar{{Name: "MODE", Value: "prod"}, {Name: "PASS", ValueFrom: "secret:db/password"}}}}
	got := PodDetail(&p, snap)
	if got.Owner == nil || got.Owner.Kind != "deployment" || got.Owner.Name != "api" {
		t.Errorf("Pod 的上层（ReplicaSet 换成 Deployment）：%+v", got.Owner)
	}
	c := got.Containers[0]
	if c.LastTermination == nil || c.LastTermination.Reason != "OOMKilled" || len(c.Envs) != 2 || c.Envs[1].ValueFrom != "secret:db/password" {
		t.Errorf("容器 %+v", c)
	}
}

// 资源抽屉：工作负载模板里的 sidecar 与 Pod 里的 sidecar 都标出来
func TestDetail_SidecarsMarked(t *testing.T) {
	tpl := cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: "app:v1"}},
		Sidecars: []cluster.ContainerDetail{{Name: "store", Image: "store:v1", Limits: map[string]string{"memory": "4Gi"}}}}
	snap := &cluster.ClusterSnapshot{}
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	for name, got := range map[string][]model.DetailContainer{
		"Deployment":  DeploymentDetail(&cluster.Deployment{Template: tpl}, snap, nil, now).Containers,
		"StatefulSet": StatefulSetDetail(&cluster.StatefulSet{Template: tpl}, snap, now).Containers,
		"DaemonSet":   DaemonSetDetail(&cluster.DaemonSet{Template: tpl}, snap, now).Containers,
	} {
		if len(got) != 2 || got[0].Name != "app" || got[0].Sidecar || got[1].Name != "store" || !got[1].Sidecar || got[1].Limits.MemoryBytes == nil || *got[1].Limits.MemoryBytes != 4<<30 {
			t.Errorf("%s：%+v", name, got)
		}
	}
	pod := PodDetail(&cluster.Pod{Containers: []cluster.PodContainerDetail{{Name: "app"}, {Name: "store", Sidecar: true}}}, snap).Containers
	if len(pod) != 2 || pod[0].Sidecar || !pod[1].Sidecar {
		t.Errorf("Pod：%+v", pod)
	}
}
