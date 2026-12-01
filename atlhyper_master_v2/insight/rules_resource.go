package insight

import (
	"context"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

// ResourceSource 资源抽屉的数据：最新快照（service.Query 满足）
type ResourceSource interface {
	GetSnapshot(ctx context.Context, clusterID string) (*cluster.ClusterSnapshot, error)
}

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
	return resourceInsight(snap, k)
}

func resourceInsight(snap *cluster.ClusterSnapshot, k resourceKey) (*model.Insight, error) {
	switch k.kind {
	case "pod":
		for i := range snap.Pods {
			p := &snap.Pods[i]
			if p.Summary.Namespace == k.namespace && p.Summary.Name == k.name {
				return podInsight(p), nil
			}
		}
	case "deployment":
		for i := range snap.Deployments {
			d := &snap.Deployments[i]
			if d.Summary.Namespace == k.namespace && d.Summary.Name == k.name {
				return workloadInsight(convert.DeploymentCounts(d), ownedPods(snap, k.namespace, "Deployment", k.name)), nil
			}
		}
	case "statefulset":
		for i := range snap.StatefulSets {
			s := &snap.StatefulSets[i]
			if s.Summary.Namespace == k.namespace && s.Summary.Name == k.name {
				return workloadInsight(convert.StatefulSetCounts(s), ownedPods(snap, k.namespace, "StatefulSet", k.name)), nil
			}
		}
	case "daemonset":
		for i := range snap.DaemonSets {
			ds := &snap.DaemonSets[i]
			if ds.Summary.Namespace == k.namespace && ds.Summary.Name == k.name {
				return workloadInsight(convert.DaemonSetCounts(ds), ownedPods(snap, k.namespace, "DaemonSet", k.name)), nil
			}
		}
	case "job":
		for i := range snap.Jobs {
			j := &snap.Jobs[i]
			if j.Namespace == k.namespace && j.Name == k.name {
				return jobInsight(convert.JobResult(j)), nil
			}
		}
	default:
		return &model.Insight{Tone: model.ToneUnknown, Headline: model.NewPhrase(CodeResourceNoJudgement, nil)}, nil
	}
	return nil, ErrNotFound
}

// podIssue 一个 Pod 最要紧的问题（按 拉不到镜像 > 内存超限被终止 > 反复退出 > 还没起来 > 没就绪 > 重启过 的顺序取第一个）
type podIssue struct {
	issue     string // 与 IssueXxx 一致；空串 = 没问题
	tone      model.Tone
	container *cluster.PodContainerDetail
}

func podIssueOf(p *cluster.Pod) podIssue {
	cs := p.Containers
	for i := range cs {
		if r := cs[i].StateReason; r == "ImagePullBackOff" || r == "ErrImagePull" {
			return podIssue{IssueImagePull, model.ToneCrit, &cs[i]}
		}
	}
	for i := range cs {
		if cs[i].LastTerminationReason == "OOMKilled" && cs[i].RestartCount > 0 {
			return podIssue{IssueOOM, model.ToneCrit, &cs[i]}
		}
	}
	for i := range cs {
		if cs[i].StateReason == "CrashLoopBackOff" {
			return podIssue{IssueCrashLoop, model.ToneCrit, &cs[i]}
		}
	}
	if p.IsPending() {
		return podIssue{IssuePending, model.ToneWarn, nil}
	}
	if p.IsSucceeded() {
		return podIssue{}
	}
	for i := range cs {
		if !cs[i].Ready {
			return podIssue{IssueNotReady, model.ToneWarn, &cs[i]}
		}
	}
	for i := range cs {
		if cs[i].RestartCount > 0 {
			return podIssue{IssueRestarted, model.ToneWarn, &cs[i]}
		}
	}
	return podIssue{}
}

func podInsight(p *cluster.Pod) *model.Insight {
	pi := podIssueOf(p)
	out := &model.Insight{Tone: pi.tone}
	c := pi.container
	switch pi.issue {
	case "":
		out.Tone = model.ToneOK
		out.Headline = model.NewPhrase(CodeResourceOK, nil)
	case IssueImagePull:
		out.Headline = model.NewPhrase(CodeResourcePodImagePull, map[string]any{"container": c.Name, "image": c.Image})
	case IssueOOM:
		out.Headline = model.NewPhrase(CodeResourcePodOOM, map[string]any{"container": c.Name, "restarts": c.RestartCount})
		if limit := c.Limits["memory"]; limit != "" {
			out.Detail = append(out.Detail, model.NewPhrase(CodeResourceMemoryLimit, map[string]any{"limit": limit}))
		}
	case IssueCrashLoop:
		out.Headline = model.NewPhrase(CodeResourcePodCrashLoop, map[string]any{"container": c.Name, "restarts": c.RestartCount})
		if c.LastTerminationReason != "" {
			out.Detail = append(out.Detail, model.NewPhrase(CodeResourceLastExit, map[string]any{"reason": c.LastTerminationReason}))
		}
	case IssuePending:
		out.Headline = model.NewPhrase(CodeResourcePodPending, nil)
	case IssueNotReady:
		out.Headline = model.NewPhrase(CodeResourcePodNotReady, map[string]any{"container": c.Name})
	case IssueRestarted:
		out.Headline = model.NewPhrase(CodeResourcePodRestarted, map[string]any{"container": c.Name, "restarts": c.RestartCount})
		if c.LastTerminationReason != "" {
			out.Detail = append(out.Detail, model.NewPhrase(CodeResourceLastExit, map[string]any{"reason": c.LastTerminationReason}))
		}
	}
	return out
}

// ownedPods 属于这个工作负载的 Pod（Deployment 经 ReplicaSet 找）
func ownedPods(snap *cluster.ClusterSnapshot, ns, ownerKind, owner string) []*cluster.Pod {
	rs := map[string]bool{}
	if ownerKind == "Deployment" {
		for i := range snap.ReplicaSets {
			r := &snap.ReplicaSets[i]
			if r.Namespace == ns && r.OwnerKind == "Deployment" && r.OwnerName == owner {
				rs[r.Name] = true
			}
		}
	}
	out := []*cluster.Pod{}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Namespace != ns {
			continue
		}
		if (p.Summary.OwnerKind == ownerKind && p.Summary.OwnerName == owner) || (p.Summary.OwnerKind == "ReplicaSet" && rs[p.Summary.OwnerName]) {
			out = append(out, p)
		}
	}
	return out
}

func workloadInsight(c convert.WorkloadCounts, pods []*cluster.Pod) *model.Insight {
	out := &model.Insight{Tone: c.Status.Tone}
	switch c.Status.Code {
	case model.WorkloadStopped:
		out.Headline = model.NewPhrase(CodeResourceWorkloadStopped, nil)
	case model.WorkloadUpdating:
		out.Headline = model.NewPhrase(CodeResourceWorkloadUpdating, map[string]any{"updated": c.Updated, "desired": c.Desired})
	case model.WorkloadDown:
		out.Headline = model.NewPhrase(CodeResourceWorkloadDown, map[string]any{"desired": c.Desired})
	case model.WorkloadDegraded:
		out.Headline = model.NewPhrase(CodeResourceWorkloadDegraded, map[string]any{"ready": c.Ready, "desired": c.Desired})
	default:
		out.Headline = model.NewPhrase(CodeResourceOK, nil)
	}
	// 有问题的 Pod（只看会让服务受影响的几种，重启过但现在正常的不算）
	for _, p := range pods {
		pi := podIssueOf(p)
		if pi.issue == "" || pi.issue == IssueRestarted {
			continue
		}
		ref := p.Summary.Namespace + "/" + p.Summary.Name
		out.Detail = append(out.Detail, model.NewPhrase(CodeResourceBadPod, map[string]any{"pod": p.Summary.Name, "issue": pi.issue}))
		out.Actions = append(out.Actions, model.InsightAction{Code: ActionViewPod, Target: model.InsightTarget{Kind: "pod", Ref: ref}})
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
		return &model.Insight{Tone: model.ToneCrit, Headline: model.NewPhrase(CodeResourceJobFailed, nil)}
	case model.JobRunning:
		return &model.Insight{Tone: model.ToneOK, Headline: model.NewPhrase(CodeResourceJobRunning, nil)}
	case model.JobSucceeded:
		return &model.Insight{Tone: model.ToneOK, Headline: model.NewPhrase(CodeResourceJobSucceeded, nil)}
	}
	return &model.Insight{Tone: model.ToneWarn, Headline: model.NewPhrase(CodeResourceJobPending, nil)}
}
