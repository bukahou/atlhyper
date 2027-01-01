package convert

import (
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// 资源抽屉：工作负载与 Pod 的详情。snap 用来找它名下的 Pod、选中它的 Service、同一个 CronJob 的其它 Job；
// now 用来判关联资源那几类这一轮采没采到（RelatedCollectionOf）

// ownedPodsCollection 工作负载名下的 Pod 那一节这一轮采没采到：PodsOwnedBy 用到的几类（Pod；Deployment 还经 ReplicaSet），
// 与 cluster.OwnedPodsCollected 同一组
func ownedPodsCollection(snap *cluster.ClusterSnapshot, ownerKind string, now time.Time) model.ListCollection {
	if ownerKind == "Deployment" {
		return RelatedCollectionOf(snap, now, cluster.StaleKindPods, cluster.StaleKindReplicaSets)
	}
	return RelatedCollectionOf(snap, now, cluster.StaleKindPods)
}

// DeploymentDetail Deployment 抽屉；updatedAt 为最近一次发布（变更记录，没有为 nil）
func DeploymentDetail(src *cluster.Deployment, snap *cluster.ClusterSnapshot, updatedAt *time.Time, now time.Time) model.DeploymentDetail {
	c := DeploymentCounts(src)
	pods, _ := serviceresolve.Of(snap).PodsOwnedBy(src.Summary.Namespace, "Deployment", src.Summary.Name)
	st := model.DetailStrategy{Type: "rolling_update"}
	if s := src.Spec.Strategy; s != nil {
		st.Type = strategyType(s.Type)
		if s.RollingUpdate != nil {
			st.MaxUnavailable, st.MaxSurge = s.RollingUpdate.MaxUnavailable, s.RollingUpdate.MaxSurge
		}
	}
	selector := src.Summary.Selector
	if src.Spec.Selector != nil && len(src.Spec.Selector.MatchLabels) > 0 {
		selector = formatSelector(src.Spec.Selector.MatchLabels)
	}
	own, _ := snap.OwnWorkload("Deployment", src.Summary.Namespace, src.Summary.Name)
	return model.DeploymentDetail{
		Name: src.Summary.Name, Namespace: src.Summary.Namespace, Status: c.Status,
		Replicas:       model.WorkloadReplicas{Desired: c.Desired, Ready: c.Ready, Available: src.Summary.Available, Updated: c.Updated},
		Strategy:       st,
		Selector:       selector,
		Paused:         src.Summary.Paused,
		CreatedAt:      stamp(src.Summary.CreatedAt),
		UpdatedAt:      stampPtr(updatedAt),
		Containers:     detailContainers(&src.Template),
		Pods:           detailPods(pods, cluster.FindReplacedPods(snap)),
		PodsCollection: ownedPodsCollection(snap, "Deployment", now),
		Services:       servicesSelecting(snap, src.Summary.Namespace, src.Template.Labels),
		OwnWorkload:    own,
	}
}

// servicesSelecting 选中这组 Pod 标签的 Service（规则见 serviceresolve.SelectorMatches）
func servicesSelecting(snap *cluster.ClusterSnapshot, namespace string, labels map[string]string) []model.DetailRef {
	out := []model.DetailRef{}
	for i := range snap.Services {
		s := &snap.Services[i]
		if s.Summary.Namespace == namespace && serviceresolve.SelectorMatches(s.Selector, labels) {
			out = append(out, model.DetailRef{Kind: "service", Namespace: namespace, Name: s.Summary.Name})
		}
	}
	return out
}

// StatefulSetDetail StatefulSet 抽屉
func StatefulSetDetail(src *cluster.StatefulSet, snap *cluster.ClusterSnapshot, now time.Time) model.StatefulSetDetail {
	c := StatefulSetCounts(src)
	pods, _ := serviceresolve.Of(snap).PodsOwnedBy(src.Summary.Namespace, "StatefulSet", src.Summary.Name)
	claims := make([]model.DetailVolumeClaim, 0, len(src.Spec.VolumeClaimTemplates))
	for _, v := range src.Spec.VolumeClaimTemplates {
		claims = append(claims, model.DetailVolumeClaim{Name: v.Name, Storage: v.Storage, StorageClass: v.StorageClass, AccessModes: nonNilStrings(v.AccessModes)})
	}
	svc := src.Spec.ServiceName
	if svc == "" {
		svc = src.Summary.ServiceName
	}
	return model.StatefulSetDetail{
		Name: src.Summary.Name, Namespace: src.Summary.Namespace, Status: c.Status,
		Replicas:       model.WorkloadReplicas{Desired: c.Desired, Ready: c.Ready, Available: src.Summary.Available, Updated: c.Updated},
		Strategy:       detailStrategy(src.Spec.UpdateStrategy),
		ServiceName:    svc,
		CreatedAt:      stamp(src.Summary.CreatedAt),
		VolumeClaims:   claims,
		Containers:     detailContainers(&src.Template),
		Pods:           detailPods(pods, cluster.FindReplacedPods(snap)),
		PodsCollection: ownedPodsCollection(snap, "StatefulSet", now),
	}
}

// DaemonSetDetail DaemonSet 抽屉
func DaemonSetDetail(src *cluster.DaemonSet, snap *cluster.ClusterSnapshot, now time.Time) model.DaemonSetDetail {
	c := DaemonSetCounts(src)
	sm := src.Summary
	pods, _ := serviceresolve.Of(snap).PodsOwnedBy(sm.Namespace, "DaemonSet", sm.Name)
	unscheduled := sm.DesiredNumberScheduled - sm.CurrentNumberScheduled
	if unscheduled < 0 {
		unscheduled = 0
	}
	return model.DaemonSetDetail{
		Name: sm.Name, Namespace: sm.Namespace, Status: c.Status,
		Desired: sm.DesiredNumberScheduled, Ready: sm.NumberReady, Available: sm.NumberAvailable, Updated: sm.UpdatedNumberScheduled,
		Unscheduled: unscheduled, Misscheduled: sm.NumberMisscheduled,
		Strategy:       detailStrategy(src.Spec.UpdateStrategy),
		CreatedAt:      stamp(sm.CreatedAt),
		Containers:     detailContainers(&src.Template),
		Pods:           detailPods(pods, cluster.FindReplacedPods(snap)),
		PodsCollection: ownedPodsCollection(snap, "DaemonSet", now),
	}
}

// JobDetail Job 抽屉
func JobDetail(src *cluster.Job, snap *cluster.ClusterSnapshot, now time.Time) model.JobDetail {
	pods, _ := serviceresolve.Of(snap).PodsOwnedBy(src.Namespace, "Job", src.Name)
	var owner *model.DetailRef
	var typical *int64
	if src.OwnerKind == "CronJob" {
		owner = &model.DetailRef{Kind: "cronjob", Namespace: src.Namespace, Name: src.OwnerName}
		typical = TypicalJobSeconds(snap.Jobs, src.Namespace, src.OwnerName, src.Name)
	}
	return model.JobDetail{
		Name: src.Name, Namespace: src.Namespace, Owner: owner,
		Result:          model.JobResult{Code: JobResult(src)},
		StartTime:       stampPtr(src.StartTime),
		EndTime:         stampPtr(src.FinishTime),
		DurationSeconds: jobDuration(src),
		TypicalSeconds:  typical,
		Active:          src.Active, Succeeded: src.Succeeded, Failed: src.Failed,
		Completions: src.Completions, Parallelism: src.Parallelism, BackoffLimit: src.BackoffLimit,
		CreatedAt:      stamp(src.CreatedAt),
		Containers:     detailContainers(&src.Template),
		Pods:           detailPods(pods, cluster.FindReplacedPods(snap)),
		PodsCollection: ownedPodsCollection(snap, "Job", now),
	}
}

// TypicalJobSeconds 同一个 CronJob 创建的、成功结束的其它 Job 用时的中位数；没有可比的为 nil
func TypicalJobSeconds(jobs []cluster.Job, namespace, cronJob, except string) *int64 {
	var ds []int64
	for i := range jobs {
		j := &jobs[i]
		if j.Namespace != namespace || j.OwnerKind != "CronJob" || j.OwnerName != cronJob || j.Name == except || !j.IsComplete() {
			continue
		}
		if d := jobDuration(j); d != nil {
			ds = append(ds, *d)
		}
	}
	if len(ds) == 0 {
		return nil
	}
	sort.Slice(ds, func(a, b int) bool { return ds[a] < ds[b] })
	m := ds[len(ds)/2]
	if len(ds)%2 == 0 {
		m = (ds[len(ds)/2-1] + ds[len(ds)/2]) / 2
	}
	return &m
}

// concurrencyCode K8s 的并发策略 → 代码
func concurrencyCode(p string) string {
	switch p {
	case "Forbid":
		return "forbid"
	case "Replace":
		return "replace"
	}
	return "allow"
}

// CronJobDetail CronJob 抽屉：最近几次取集群里还留着的它创建的 Job（最新的在前）
func CronJobDetail(src *cluster.CronJob, snap *cluster.ClusterSnapshot, now time.Time) model.CronJobDetail {
	var owned []*cluster.Job
	for i := range snap.Jobs {
		j := &snap.Jobs[i]
		if j.Namespace == src.Namespace && j.OwnerKind == "CronJob" && j.OwnerName == src.Name {
			owned = append(owned, j)
		}
	}
	sort.SliceStable(owned, func(a, b int) bool { return jobStart(owned[a]).After(jobStart(owned[b])) })
	runs := make([]model.CronJobRun, 0, len(owned))
	for _, j := range owned {
		runs = append(runs, model.CronJobRun{Job: j.Name, StartTime: stampPtr(j.StartTime), DurationSeconds: jobDuration(j), Result: model.JobResult{Code: JobResult(j)}})
	}
	return model.CronJobDetail{
		Name: src.Name, Namespace: src.Namespace, Schedule: src.Schedule, Suspend: src.Suspend,
		ConcurrencyPolicy:  concurrencyCode(src.ConcurrencyPolicy),
		SuccessfulKeep:     src.SuccessfulJobsHistoryLimit,
		FailedKeep:         src.FailedJobsHistoryLimit,
		LastScheduleTime:   stampPtr(src.LastScheduleTime),
		LastSuccessfulTime: stampPtr(src.LastSuccessfulTime),
		NextRunAt:          CronJobNextRun(src, now),
		Active:             src.ActiveJobs,
		Runs:               runs,
		RunsCollection:     RelatedCollectionOf(snap, now, cluster.StaleKindJobs),
		TypicalSeconds:     TypicalJobSeconds(snap.Jobs, src.Namespace, src.Name, ""),
		CreatedAt:          stamp(src.CreatedAt),
		Containers:         detailContainers(&src.Template),
	}
}

// PodDetail Pod 抽屉：属于哪个工作负载（ReplicaSet 换成它的 Deployment）、各容器的模板与现在的状态
func PodDetail(src *cluster.Pod, snap *cluster.ClusterSnapshot) model.PodDetail {
	cs := make([]model.PodDetailContainer, 0, len(src.Containers))
	for i := range src.Containers {
		c := &src.Containers[i]
		var last *model.PodTermination
		if c.LastTerminationReason != "" {
			last = &model.PodTermination{Reason: c.LastTerminationReason, At: c.LastTerminationTime}
		}
		envs := make([]model.DetailEnv, 0, len(c.Envs))
		for _, e := range c.Envs {
			envs = append(envs, model.DetailEnv{Name: e.Name, Value: e.Value, ValueFrom: e.ValueFrom, Withheld: e.Withheld})
		}
		cs = append(cs, model.PodDetailContainer{
			DetailContainer: model.DetailContainer{
				Name: c.Name, Sidecar: c.Sidecar, Image: c.Image, Requests: detailResources(c.Requests), Limits: detailResources(c.Limits),
				Ports: detailPorts(c.Ports), Readiness: detailProbe(c.ReadinessProbe), Liveness: detailProbe(c.LivenessProbe),
			},
			State: c.State, StateReason: c.StateReason, Ready: c.Ready, Restarts: c.RestartCount,
			LastTermination: last, Envs: envs,
		})
	}
	return model.PodDetail{
		Name: src.Summary.Name, Namespace: src.Summary.Namespace, Node: src.Summary.NodeName,
		PodIP: src.Status.PodIP, HostIP: src.Status.HostIP, QoSClass: src.Status.QoSClass, Phase: src.Status.Phase,
		StatusLevel: PodShownLevel(src, cluster.FindReplacedPods(snap)), StatusReason: PodStatusReason(src), Restarts: src.Status.Restarts,
		CreatedAt: stamp(src.Summary.CreatedAt), Owner: podOwner(src, snap), Usage: PodUsage(src), Containers: cs,
	}
}

// podOwner Pod 的上层工作负载；ReplicaSet 换成它所属的 Deployment
func podOwner(p *cluster.Pod, snap *cluster.ClusterSnapshot) *model.DetailRef {
	kind, name := p.Summary.OwnerKind, p.Summary.OwnerName
	if kind == "" {
		return nil
	}
	if kind == "ReplicaSet" {
		for i := range snap.ReplicaSets {
			r := &snap.ReplicaSets[i]
			if r.Namespace == p.Summary.Namespace && r.Name == name && r.OwnerKind == "Deployment" {
				kind, name = "Deployment", r.OwnerName
				break
			}
		}
	}
	return &model.DetailRef{Kind: strings.ToLower(kind), Namespace: p.Summary.Namespace, Name: name}
}
