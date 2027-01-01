package core

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// clearingReader 「风险已回落、正在等保持期」的判断进度（状态机的，与条件 / 自带检测的）
type clearingReader = aiops.ClearingSource

// clearingChain 按顺序问几处，第一处说是的为准（一起事件只归其中一处管）
type clearingChain []clearingReader

func (c clearingChain) ClearingOf(clusterID, subjectKey, incidentID string) (since, confirmAt time.Time, ok bool) {
	for _, r := range c {
		if since, confirmAt, ok = r.ClearingOf(clusterID, subjectKey, incidentID); ok {
			return since, confirmAt, true
		}
	}
	return time.Time{}, time.Time{}, false
}

// SetConditionClearing 见 aiops.Engine
func (e *engine) SetConditionClearing(src aiops.ClearingSource) { e.condClearing = src }

// clearing 事件页、通知与自动调查共用的「已回落」：状态机的，接上了的话再问条件与自带检测
func (e *engine) clearing() clearingReader {
	var chain clearingChain
	if e.sm != nil {
		chain = append(chain, e.sm)
	}
	if e.condClearing != nil {
		chain = append(chain, e.condClearing)
	}
	return chain
}

// withClearing 还在警告 / 事件中、风险已回落正在确认的事件补上 Clearing；异常在回落那一刻结束（与进入恢复观察后记下的时长同一个口径），
// 所以出问题的时长只算到回落，不随确认期继续长
func withClearing(reader clearingReader, list []*aiops.Incident, now time.Time) {
	for _, inc := range list {
		if inc == nil || (inc.State != aiops.StateWarning && inc.State != aiops.StateIncident) {
			continue
		}
		since, confirmAt, ok := reader.ClearingOf(inc.ClusterID, inc.Subject, inc.ID)
		if !ok {
			continue
		}
		inc.Clearing, inc.EndedAt = aiops.NewIncidentClearing(since, confirmAt, now), &since
		if after := int64(now.Sub(since) / time.Second); after > 0 {
			inc.DurationS = max(0, inc.DurationS-after)
			inc.ActiveSeconds = max(0, inc.ActiveSeconds-after)
		}
	}
}

// evidenceGapsReader 状态机里各事件这一轮所依据、采集断了的几路
type evidenceGapsReader interface {
	EvidenceGapsOf(clusterID, subjectKey, incidentID string) []aiops.EvidenceGap
}

// withEvidenceGaps 还没关闭的事件补上 EvidenceGaps（这一项证据不足、最后可信时间）
func withEvidenceGaps(reader evidenceGapsReader, list []*aiops.Incident) {
	for _, inc := range list {
		if inc == nil || inc.State == aiops.StateStable {
			continue
		}
		inc.EvidenceGaps = reader.EvidenceGapsOf(inc.ClusterID, inc.Subject, inc.ID)
	}
}
