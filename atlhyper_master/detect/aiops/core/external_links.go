// atlhyper_master_v2/aiops/core/external_links.go
// 引擎外（告警条件、自带检测）开的、还在进行的事件：拓扑归并的另一类候选，只能挂到别人下面（grouping.Candidate.AffectedOnly）。
// 它们不进状态机，这里按 RecordExternalTransition 收到的变化维护一份，启动时从库里读回
package core

import (
	"cmp"
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/grouping"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/probe"
)

// externalIncident 一起引擎外开的、还在进行（警告 / 事件中）的事件
type externalIncident struct {
	incidentID string
	subjectKey string
	startedAt  time.Time // 这一轮异常的起点（开立或最近一次复发）
	risk       float64
	openedAt   time.Time              // 开立（或最近一次复发）的时刻
	detector   *aiops.DetectorTrigger // 自带检测开的：哪一项、哪个目标
}

// externalActive 各集群引擎外开的、还在进行的事件：clusterID → 事件号 → 事件
type externalActive struct {
	mu      sync.Mutex
	current map[string]map[string]externalIncident
}

// observe 按一次变化更新：开立、升级、复发 = 在进行；进入恢复观察、关闭 = 不在了。
// 并进别的事件的那一种（condition_matched，事件号是那一起的）与状态机的变化不记
func (x *externalActive) observe(t aiops.IncidentTransition) {
	if t.Condition == nil && t.Detector == nil {
		return
	}
	switch t.Kind {
	case aiops.TransitionCreated, aiops.TransitionEscalated, aiops.TransitionRecurred:
		started := t.EpisodeStartedAt
		if started.IsZero() {
			started = t.At
		}
		x.put(t.ClusterID, externalIncident{incidentID: t.IncidentID, subjectKey: t.SubjectKey, startedAt: started, risk: t.RFinal, openedAt: t.At, detector: t.Detector})
	case aiops.TransitionRecoveryStarted, aiops.TransitionClosed, aiops.TransitionClosedStale:
		x.remove(t.ClusterID, t.IncidentID)
	}
}

func (x *externalActive) put(clusterID string, inc externalIncident) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.current == nil {
		x.current = map[string]map[string]externalIncident{}
	}
	if x.current[clusterID] == nil {
		x.current[clusterID] = map[string]externalIncident{}
	}
	x.current[clusterID][inc.incidentID] = inc
}

func (x *externalActive) remove(clusterID, incidentID string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.current[clusterID], incidentID)
}

// list 某个集群的全部（按事件号排，归组结果稳定）
func (x *externalActive) list(clusterID string) []externalIncident {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := make([]externalIncident, 0, len(x.current[clusterID]))
	for _, inc := range x.current[clusterID] {
		out = append(out, inc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].incidentID < out[j].incidentID })
	return out
}

// externalCandidates 引擎外开的事件 → 归组的输入（只能挂到别人下面）。主体不在依赖图里的（没有成员）不参与
func externalCandidates(incidents []externalIncident, members map[string][]string) []grouping.Candidate {
	out := make([]grouping.Candidate, 0, len(incidents))
	for _, inc := range incidents {
		m := members[inc.subjectKey]
		if len(m) == 0 {
			continue
		}
		out = append(out, grouping.Candidate{
			IncidentID: inc.incidentID, SubjectKey: inc.subjectKey, StartedAt: inc.startedAt,
			Risk: inc.risk, Members: m, AffectedOnly: true,
		})
	}
	return out
}

// certsUnderExpired 证书过期了、网址因此打不开：「证书快到期」那一起归到打不开的那一起下面（那一起自己归在别处的，跟着归过去）
func certsUnderExpired(links map[string]grouping.Link, candidates []grouping.Candidate, incidents []externalIncident) {
	open := map[string]bool{}
	for _, c := range candidates {
		open[c.IncidentID] = true
	}
	for _, cert := range incidents {
		if !cert.is(model.DetectorCertExpiring) || !open[cert.incidentID] {
			continue
		}
		for _, down := range incidents {
			if !down.is(model.DetectorProbeUnreachable) || down.detector.Reason != probe.ErrorCertExpired || !strings.EqualFold(down.detector.Target, cert.detector.Target) || !open[down.incidentID] {
				continue
			}
			links[cert.incidentID] = grouping.Link{RootIncidentID: cmp.Or(links[down.incidentID].RootIncidentID, down.incidentID), Path: []aiops.LinkPathStep{{EntityKey: cert.subjectKey}}}
			break
		}
	}
}

// is 是不是这一项自带检测开的
func (inc externalIncident) is(key model.DetectorKey) bool {
	return inc.detector != nil && model.DetectorKey(inc.detector.Key) == key
}

// restoreExternal 启动时放回库里引擎外开的、还在进行的事件（开始时刻取最近一次「发生」，与状态机条目同一个口径）
func (e *engine) restoreExternal(ctx context.Context, inc *aiops.Incident) bool {
	if inc.Source != database.IncidentSourceCondition && inc.Source != database.IncidentSourceDetector {
		return false
	}
	if inc.State != aiops.StateWarning && inc.State != aiops.StateIncident {
		return true
	}
	started := inc.StartedAt
	if times := e.incidentStore.OccurrenceTimes(ctx, inc.ID, inc.StartedAt); len(times) > 0 {
		started = time.Unix(times[len(times)-1], 0)
	}
	kept := externalIncident{incidentID: inc.ID, subjectKey: inc.Subject, startedAt: started, risk: inc.PeakRisk}
	if inc.Detector != nil {
		kept.detector = &aiops.DetectorTrigger{Key: inc.Detector.Key, Target: inc.Detector.Target}
		if inc.What != nil {
			kept.detector.Reason = inc.What.Reason
		}
	}
	e.external.put(inc.ClusterID, kept)
	return true
}
