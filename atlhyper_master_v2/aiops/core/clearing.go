package core

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// clearingReader 状态机里「风险已回落、正在等保持期」的判断进度
type clearingReader interface {
	ClearingOf(clusterID, subjectKey, incidentID string) (since, confirmAt time.Time, ok bool)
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
		inc.Clearing = aiops.NewIncidentClearing(since, confirmAt, now)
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
