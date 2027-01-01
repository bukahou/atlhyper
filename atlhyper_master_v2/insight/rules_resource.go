package insight

import (
	"context"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
)

// ResourceSource 资源抽屉的数据：最新快照与进行中的事件（service.Query 满足）
type ResourceSource interface {
	GetSnapshot(ctx context.Context, clusterID string) (*cluster.ClusterSnapshot, error)
	GetAIOpsIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error)
}

var resourceLog = logger.Module("ResourceInsight")

// jobIncidentWindow Job 开始与事件出事相差多久以内算「时间吻合」
const jobIncidentWindow = 15 * time.Minute

// resourceKey key = kind:namespace/name（集群级对象 kind:name）
type resourceKey struct{ kind, namespace, name string }

func parseResourceKey(key string) (resourceKey, bool) {
	kind, rest, ok := strings.Cut(key, ":")
	if !ok || kind == "" || rest == "" {
		return resourceKey{}, false
	}
	ns, name, hasNS := strings.Cut(rest, "/")
	if !hasNS {
		return resourceKey{kind: kind, name: rest}, true
	}
	if ns == "" || name == "" {
		return resourceKey{}, false
	}
	return resourceKey{kind: kind, namespace: ns, name: name}, true
}

// buildResource 资源抽屉顶上那句：Pod 看容器状态；三类工作负载看副本（与清单同一套状态）并指出有问题的那个 Pod；Job 看结果；其余类型不做判断
func buildResource(ctx context.Context, src ResourceSource, req Request) (*model.Insight, error) {
	k, ok := parseResourceKey(req.Key)
	if !ok {
		return nil, ErrNotFound
	}
	snap, err := src.GetSnapshot(ctx, req.ClusterID)
	if err != nil {
		return nil, err
	}
	if snap == nil {
		return nil, model.ErrSnapshotNotReady
	}
	var active []*aiops.Incident
	if k.kind == "job" {
		// Job 要和进行中的事件对照时间（E20），计划内的中断不对照：它的原因已经知道；读不到就不对照，其余照常
		list, _, err := src.GetAIOpsIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: req.ClusterID, Phase: aiops.PhaseActive, Grouped: true, Expected: aiops.ExpectedExclude, Limit: 50})
		if err != nil {
			resourceLog.Warn("读进行中的事件失败，Job 不对照事件", "cluster", req.ClusterID, "err", err)
		}
		active = list
	}
	return resourceInsight(snap, k, active, time.Now())
}

func resourceInsight(snap *cluster.ClusterSnapshot, k resourceKey, active []*aiops.Incident, now time.Time) (*model.Insight, error) {
	switch k.kind {
	case "pod":
		for i := range snap.Pods {
			p := &snap.Pods[i]
			if p.Summary.Namespace == k.namespace && p.Summary.Name == k.name {
				return podInsight(p, now), nil
			}
		}
	case "deployment":
		for i := range snap.Deployments {
			d := &snap.Deployments[i]
			if d.Summary.Namespace == k.namespace && d.Summary.Name == k.name {
				return workloadInsight(convert.DeploymentCounts(d), ownedPods(snap, k.namespace, "Deployment", k.name), now), nil
			}
		}
	case "statefulset":
		for i := range snap.StatefulSets {
			s := &snap.StatefulSets[i]
			if s.Summary.Namespace == k.namespace && s.Summary.Name == k.name {
				return workloadInsight(convert.StatefulSetCounts(s), ownedPods(snap, k.namespace, "StatefulSet", k.name), now), nil
			}
		}
	case "daemonset":
		for i := range snap.DaemonSets {
			ds := &snap.DaemonSets[i]
			if ds.Summary.Namespace == k.namespace && ds.Summary.Name == k.name {
				return workloadInsight(convert.DaemonSetCounts(ds), ownedPods(snap, k.namespace, "DaemonSet", k.name), now), nil
			}
		}
	case "job":
		for i := range snap.Jobs {
			j := &snap.Jobs[i]
			if j.Namespace == k.namespace && j.Name == k.name {
				return jobInsightWith(j, snap, active, now), nil
			}
		}
	case "cronjob":
		for i := range snap.CronJobs {
			c := &snap.CronJobs[i]
			if c.Namespace == k.namespace && c.Name == k.name {
				return cronJobInsight(c, snap), nil
			}
		}
	case "service":
		for i := range snap.Services {
			if s := snap.Services[i]; s.Summary.Namespace == k.namespace && s.Summary.Name == k.name {
				s.Backends = serviceresolve.Of(snap).SelectedBackends(&s)
				return statusInsight(k.kind, convert.ServiceStatus(&s)), nil
			}
		}
	case "ingress":
		for i := range snap.Ingresses {
			if ing := &snap.Ingresses[i]; ing.Summary.Namespace == k.namespace && ing.Summary.Name == k.name {
				services := append([]cluster.Service(nil), snap.Services...)
				for j := range services {
					services[j].Backends = serviceresolve.Of(snap).SelectedBackends(&services[j])
				}
				return statusInsight(k.kind, convert.IngressDetail(ing, services).Status), nil
			}
		}
	case "persistentvolume":
		for i := range snap.PersistentVolumes {
			if p := &snap.PersistentVolumes[i]; p.Name == k.name {
				return statusInsight(k.kind, convert.PVStatus(p.Phase)), nil
			}
		}
	case "persistentvolumeclaim":
		for i := range snap.PersistentVolumeClaims {
			if p := &snap.PersistentVolumeClaims[i]; p.Namespace == k.namespace && p.Name == k.name {
				return statusInsight(k.kind, convert.PVCStatus(p.Phase)), nil
			}
		}
	case "resourcequota":
		for i := range snap.ResourceQuotas {
			if q := &snap.ResourceQuotas[i]; q.Namespace == k.namespace && q.Name == k.name {
				return statusInsight(k.kind, convert.ResourceQuotaItem(q).Status), nil
			}
		}
	default:
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(phrases.CodeResourceNoJudgement, nil)}, nil
	}
	return nil, ErrNotFound
}

// statusInsight 没有更细规则的类：照清单同一套状态说一句
func statusInsight(kind string, st model.ViewStatus) *model.Insight {
	return &model.Insight{Tone: st.Tone, Headline: model.NewPhrase(phrases.CodeResourceStatus, map[string]any{"kind": kind, "state": st.Code})}
}

// jobInsightWith Job：结果；还在跑时比平时慢一倍以上要说；开始时间和进行中的事件只差几分钟要点名（E20）
func jobInsightWith(j *cluster.Job, snap *cluster.ClusterSnapshot, active []*aiops.Incident, now time.Time) *model.Insight {
	result := convert.JobResult(j)
	out := jobInsight(result)
	if result == model.JobRunning && j.StartTime != nil && j.OwnerKind == "CronJob" {
		elapsed := int64(now.Sub(*j.StartTime) / time.Second)
		if typical := convert.TypicalJobSeconds(snap.Jobs, j.Namespace, j.OwnerName, j.Name); typical != nil && *typical > 0 && elapsed > 2**typical {
			out.Tone = model.ToneWarn
			out.Headline = model.NewPhrase(phrases.CodeResourceJobSlow, map[string]any{"elapsedSeconds": elapsed, "typicalSeconds": *typical})
		}
	}
	if j.StartTime == nil {
		return out
	}
	var near *aiops.Incident
	for _, inc := range active {
		d := inc.StartedAt.Sub(*j.StartTime).Abs()
		if d <= jobIncidentWindow && (near == nil || d < near.StartedAt.Sub(*j.StartTime).Abs()) {
			near = inc
		}
	}
	if near != nil {
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeResourceJobNearIncident, withSubject(map[string]any{
			"at": j.StartTime.UTC().Format(time.RFC3339), "incidentAt": near.StartedAt.UTC().Format(time.RFC3339),
			"minutes": int(near.StartedAt.Sub(*j.StartTime).Abs().Minutes()),
		}, near.SubjectType, near.SubjectName)))
		out.Actions = append(out.Actions, model.InsightAction{Code: phrases.ActionViewIncident, Target: model.InsightTarget{Kind: "incident", Ref: near.ID}})
	}
	return out
}

// cronJobInsight CronJob：暂停了、上一次失败、其余正常（上一次 = 集群里留着的它创建的 Job 里开始最晚的）
func cronJobInsight(c *cluster.CronJob, snap *cluster.ClusterSnapshot) *model.Insight {
	if c.Suspend {
		return &model.Insight{Tone: model.ToneWarn, Headline: model.NewPhrase(phrases.CodeResourceCronJobSuspended, nil)}
	}
	items := convert.CronJobItemsWithJobs([]cluster.CronJob{*c}, snap.Jobs)
	if len(items) == 1 && items[0].LastRun != nil && items[0].LastRun.Result.Code == model.JobFailed {
		return &model.Insight{Tone: model.ToneCrit, Headline: model.NewPhrase(phrases.CodeResourceCronJobLastFailed, nil)}
	}
	return &model.Insight{Tone: model.ToneOK, Headline: model.NewPhrase(phrases.CodeResourceCronJobOK, nil)}
}

// podIssue 一个 Pod 最要紧的问题（按 拉不到镜像 > 内存超限被终止 > 反复退出 > 还没起来 > 没就绪 > 重启过 的顺序取第一个）
type podIssue struct {
	issue     string // 与 IssueXxx 一致；空串 = 没问题
	tone      model.Tone
	container *cluster.PodContainerDetail
}

func podIssueOf(p *cluster.Pod, now time.Time) podIssue {
	cs := p.Containers
	for i := range cs {
		if r := cs[i].StateReason; r == "ImagePullBackOff" || r == "ErrImagePull" {
			return podIssue{phrases.IssueImagePull, model.ToneCrit, &cs[i]}
		}
	}
	for i := range cs {
		if cs[i].LastTerminationReason == "OOMKilled" && cs[i].RestartCount > 0 && !oomBefore(&cs[i], now.Add(-RecentTerminationWindow)) {
			return podIssue{phrases.IssueOOM, model.ToneCrit, &cs[i]}
		}
	}
	for i := range cs {
		if cs[i].StateReason == "CrashLoopBackOff" {
			return podIssue{phrases.IssueCrashLoop, model.ToneCrit, &cs[i]}
		}
	}
	if p.IsPending() {
		return podIssue{phrases.IssuePending, model.ToneWarn, nil}
	}
	if p.IsSucceeded() {
		return podIssue{}
	}
	for i := range cs {
		if !cs[i].Ready {
			return podIssue{phrases.IssueNotReady, model.ToneWarn, &cs[i]}
		}
	}
	for i := range cs {
		if cs[i].LastTerminationReason == "OOMKilled" && cs[i].RestartCount > 0 {
			return podIssue{phrases.IssueOOMEarlier, model.ToneWarn, &cs[i]} // 走到这里的都早于 RecentTerminationWindow
		}
	}
	for i := range cs {
		if cs[i].RestartCount > 0 {
			return podIssue{phrases.IssueRestarted, model.ToneWarn, &cs[i]}
		}
	}
	return podIssue{}
}

// oomBefore 上一次结束的时刻已知且早于 cutoff；时刻不知道的不算早（照近期的处理）
func oomBefore(c *cluster.PodContainerDetail, cutoff time.Time) bool {
	at, ok := c.LastTerminatedAt()
	return ok && at.Before(cutoff)
}

func podInsight(p *cluster.Pod, now time.Time) *model.Insight {
	pi := podIssueOf(p, now)
	out := &model.Insight{Tone: pi.tone}
	c := pi.container
	switch pi.issue {
	case "":
		out.Tone = model.ToneOK
		out.Headline = model.NewPhrase(phrases.CodeResourceOK, nil)
	case phrases.IssueImagePull:
		out.Headline = model.NewPhrase(phrases.CodeResourcePodImagePull, map[string]any{"container": c.Name, "image": c.Image})
	case phrases.IssueOOM:
		out.Headline = model.NewPhrase(phrases.CodeResourcePodOOM, map[string]any{"container": c.Name, "restarts": c.RestartCount})
		if limit := c.Limits["memory"]; limit != "" {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeResourceMemoryLimit, map[string]any{"limit": limit}))
		}
	case phrases.IssueOOMEarlier:
		at, _ := c.LastTerminatedAt() // 走到这一类的时刻都已知
		out.Headline = model.NewPhrase(phrases.CodeResourcePodOOMEarlier, map[string]any{"container": c.Name, "at": at.UTC().Format(time.RFC3339), "restarts": c.RestartCount})
		if limit := c.Limits["memory"]; limit != "" {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeResourceMemoryLimit, map[string]any{"limit": limit}))
		}
	case phrases.IssueCrashLoop:
		out.Headline = model.NewPhrase(phrases.CodeResourcePodCrashLoop, map[string]any{"container": c.Name, "restarts": c.RestartCount})
		if c.LastTerminationReason != "" {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeResourceLastExit, map[string]any{"reason": c.LastTerminationReason}))
		}
	case phrases.IssuePending:
		out.Headline = model.NewPhrase(phrases.CodeResourcePodPending, nil)
	case phrases.IssueNotReady:
		out.Headline = model.NewPhrase(phrases.CodeResourcePodNotReady, map[string]any{"container": c.Name})
	case phrases.IssueRestarted:
		out.Headline = model.NewPhrase(phrases.CodeResourcePodRestarted, map[string]any{"container": c.Name, "restarts": c.RestartCount})
		if c.LastTerminationReason != "" {
			out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeResourceLastExit, map[string]any{"reason": c.LastTerminationReason}))
		}
	}
	return out
}

func workloadInsight(c convert.WorkloadCounts, pods []*cluster.Pod, now time.Time) *model.Insight {
	out := &model.Insight{Tone: c.Status.Tone}
	switch c.Status.Code {
	case model.WorkloadStopped:
		out.Headline = model.NewPhrase(phrases.CodeResourceWorkloadStopped, nil)
	case model.WorkloadUpdating:
		out.Headline = model.NewPhrase(phrases.CodeResourceWorkloadUpdating, map[string]any{"updated": c.Updated, "desired": c.Desired})
	case model.WorkloadDown:
		out.Headline = model.NewPhrase(phrases.CodeResourceWorkloadDown, map[string]any{"desired": c.Desired})
	case model.WorkloadDegraded:
		out.Headline = model.NewPhrase(phrases.CodeResourceWorkloadDegraded, map[string]any{"ready": c.Ready, "desired": c.Desired})
	default:
		out.Headline = model.NewPhrase(phrases.CodeResourceOK, nil)
	}
	// 有问题的 Pod（只看会让服务受影响的几种，重启过但现在正常的、早先因内存超限被终止但现在正常的不算）
	for _, p := range pods {
		pi := podIssueOf(p, now)
		if pi.issue == "" || pi.issue == phrases.IssueRestarted || pi.issue == phrases.IssueOOMEarlier {
			continue
		}
		ref := p.Summary.Namespace + "/" + p.Summary.Name
		out.Detail = append(out.Detail, model.NewPhrase(phrases.CodeResourceBadPod, map[string]any{"pod": p.Summary.Name, "issue": pi.issue}))
		out.Actions = append(out.Actions, model.InsightAction{Code: phrases.ActionViewPod, Target: model.InsightTarget{Kind: "pod", Ref: ref}})
		if out.Tone == model.ToneOK {
			out.Tone = pi.tone
		}
		break
	}
	return out
}

func jobInsight(result string) *model.Insight {
	switch result {
	case model.JobFailed:
		return &model.Insight{Tone: model.ToneCrit, Headline: model.NewPhrase(phrases.CodeResourceJobFailed, nil)}
	case model.JobRunning:
		return &model.Insight{Tone: model.ToneOK, Headline: model.NewPhrase(phrases.CodeResourceJobRunning, nil)}
	case model.JobSucceeded:
		return &model.Insight{Tone: model.ToneOK, Headline: model.NewPhrase(phrases.CodeResourceJobSucceeded, nil)}
	}
	return &model.Insight{Tone: model.ToneWarn, Headline: model.NewPhrase(phrases.CodeResourceJobPending, nil)}
}

func ownedPods(snap *cluster.ClusterSnapshot, ns, kind, name string) []*cluster.Pod {
	pods, _ := serviceresolve.Of(snap).PodsOwnedBy(ns, kind, name)
	return pods
}
