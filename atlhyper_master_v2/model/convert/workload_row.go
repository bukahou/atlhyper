package convert

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

const rfc3339 = "2006-01-02T15:04:05Z07:00"

// workloadStatus 工作负载的状态：副本数为 0 > 正在发布 > 一个都没就绪 > 有一部分没就绪 > 都就绪
func workloadStatus(desired, ready, updated int32) model.ViewStatus {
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
