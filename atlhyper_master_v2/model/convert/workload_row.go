package convert

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

const rfc3339 = "2006-01-02T15:04:05Z07:00"

// WorkloadStatus 工作负载的状态（清单与抽屉顶上那句共用）：副本数为 0 > 正在发布 > 一个都没就绪 > 有一部分没就绪 > 都就绪
func WorkloadStatus(desired, ready, updated int32) model.ViewStatus {
	switch {
	case desired == 0:
		return model.ViewStatus{Tone: model.ToneOK, Code: model.WorkloadStopped}
	case updated < desired:
		return model.ViewStatus{Tone: model.ToneWarn, Code: model.WorkloadUpdating}
	case ready == 0:
		return model.ViewStatus{Tone: model.ToneCrit, Code: model.WorkloadDown}
	case ready < desired:
		return model.ViewStatus{Tone: model.ToneWarn, Code: model.WorkloadDegraded}
	}
	return model.ViewStatus{Tone: model.ToneOK, Code: model.WorkloadReady}
}

func readyText(ready, desired int32) string { return fmt.Sprintf("%d / %d", ready, desired) }

// desired 期望副本数：spec 里有就用 spec 的，否则用观测到的
func desired(spec *int32, observed int32) int32 {
	if spec != nil {
		return *spec
	}
	return observed
}

// updatedAt 上次更新：变更记录里最近一次发布；没有时用 fallback（Deployment 取最新 ReplicaSet 的创建时间，其余取创建时间）
func updatedAt(latest map[string]time.Time, key string, fallback time.Time) string {
	if t, ok := latest[key]; ok {
		return t.UTC().Format(rfc3339)
	}
	if fallback.IsZero() {
		return ""
	}
	return fallback.UTC().Format(rfc3339)
}

func firstImage(tpl cluster.PodTemplate) string {
	if len(tpl.Containers) == 0 {
		return ""
	}
	return tpl.Containers[0].Image
}

// digestShown 按摘要钉住的镜像写摘要的前几位
const digestShown = len("sha256:") + 12

// imageText 镜像的最后一段：清单里要看的是哪个程序、哪一版，仓库地址占满一列反而看不到
func imageText(ref string) string {
	last := ref[strings.LastIndex(ref, "/")+1:]
	if name, digest, ok := strings.Cut(last, "@"); ok && len(digest) > digestShown {
		return name + "@" + digest[:digestShown]
	}
	return last
}

// newestReplicaSet 最新那个 ReplicaSet 的创建时间
func newestReplicaSet(rs []cluster.ReplicaSetBrief) time.Time {
	var t time.Time
	for _, r := range rs {
		if r.CreatedAt.After(t) {
			t = r.CreatedAt
		}
	}
	return t
}

// claimStorage 每个实例申请的存储，如「data 20Gi · logs 5Gi」
func claimStorage(tpls []cluster.VolumeClaimTemplate) string {
	parts := make([]string, 0, len(tpls))
	for _, v := range tpls {
		parts = append(parts, strings.TrimSpace(v.Name+" "+v.Storage))
	}
	return strings.Join(parts, " · ")
}

// WorkloadCounts 期望 / 就绪 / 已更新的副本数与据此得出的状态（清单那一行与抽屉顶上那句共用，同一套取法）
type WorkloadCounts struct {
	Desired, Ready, Updated int32
	Status                  model.ViewStatus
}

func workloadCounts(want, ready, updated int32) WorkloadCounts {
	return WorkloadCounts{Desired: want, Ready: ready, Updated: updated, Status: WorkloadStatus(want, ready, updated)}
}

// DeploymentCounts Deployment 的副本数与状态
func DeploymentCounts(src *cluster.Deployment) WorkloadCounts {
	return workloadCounts(desired(src.Spec.Replicas, src.Summary.Replicas), src.Summary.Ready, src.Summary.Updated)
}

// StatefulSetCounts StatefulSet 的副本数与状态
func StatefulSetCounts(src *cluster.StatefulSet) WorkloadCounts {
	return workloadCounts(desired(src.Spec.Replicas, src.Summary.Replicas), src.Summary.Ready, src.Summary.Updated)
}

// DaemonSetCounts DaemonSet 的副本数与状态（期望 = 应调度到的节点数）
func DaemonSetCounts(src *cluster.DaemonSet) WorkloadCounts {
	sm := src.Summary
	return workloadCounts(sm.DesiredNumberScheduled, sm.NumberReady, sm.UpdatedNumberScheduled)
}
