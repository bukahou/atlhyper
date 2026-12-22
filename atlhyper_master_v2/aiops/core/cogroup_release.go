// atlhyper_master_v2/aiops/core/cogroup_release.go
// 风险状态机开的事件按「同一次发布带出」归组：主体是工作负载、它在这一轮异常开始前不久有一次同步带来、带提交号的发布，
// 规则就是这次发布（来源、同步的应用、提交号）。同一次同步发布了几个工作负载、几个都出了事时，按同一条规则归成一组。
// 发布从变更记录里读（changes.ChangeRecorder），只在建事件那一刻读一次
package core

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/model"
)

// Releases 变更记录里工作负载的发布（changes.ChangeRecorder 满足）
type Releases interface {
	// SyncedReleaseOf 工作负载在 [from, to] 之内最近一次由同步带来、带提交号的发布；没有为 nil
	SyncedReleaseOf(ctx context.Context, clusterID, workloadKey string, from, to time.Time) (*aiops.SyncedRelease, error)
}

// releaseLookupTimeout 读变更记录最多等多久（在快照处理的主路径上）
const releaseLookupTimeout = 3 * time.Second

// releaseSubjectTypes 主体是这几种工作负载时才看发布（发布记在它们身上）
var releaseSubjectTypes = map[string]bool{"deployment": true, "statefulset": true, "daemonset": true}

// releaseRule 状态机开的一起事件的发布规则；主体不是工作负载、开始前不久没有同步带来的发布、或读不到变更记录时为空串
func (e *engine) releaseRule(ctx context.Context, t aiops.IncidentTransition) string {
	if e.releases == nil {
		return ""
	}
	if _, typ, _ := aiops.SplitEntityKey(t.SubjectKey); !releaseSubjectTypes[typ] {
		return ""
	}
	start := t.EpisodeStartedAt
	if start.IsZero() {
		start = t.At
	}
	ctx, cancel := context.WithTimeout(ctx, releaseLookupTimeout)
	defer cancel()
	from := start.Add(-time.Duration(model.ReleaseLeadSeconds) * time.Second)
	to := start.Add(time.Duration(model.ReleaseLagSeconds) * time.Second)
	r, err := e.releases.SyncedReleaseOf(ctx, t.ClusterID, t.SubjectKey, from, to)
	if err != nil {
		log.Warn("读工作负载的发布失败，这一起不按同一次发布归组", "incident", t.IncidentID, "subject", t.SubjectKey, "err", err)
		return ""
	}
	if r == nil {
		return ""
	}
	return cogroup.ReleaseRule(*r)
}
