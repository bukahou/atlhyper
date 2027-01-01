// atlhyper_master_v2/aiops/incident/severity_cap.go
// 严重度封顶的落库：每起事件一条时间线
package incident

import (
	"context"
	"encoding/json"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// severityCappedWrites 严重度被封顶：一条时间线（Detail 为 SeverityCap 的 JSON）；同一起已经记过就不再记（状态机只在内存里记过没记，重启后会再报一次）
func (s *Store) severityCappedWrites(t aiops.IncidentTransition) []pendingWrite {
	if t.SeverityCap == nil {
		return nil
	}
	raw, _ := json.Marshal(t.SeverityCap) // 字段都是字符串与整数，编码不会失败
	entry := &database.AIOpsIncidentTimeline{IncidentID: t.IncidentID, Timestamp: t.At, EventType: aiops.TimelineSeverityCapped, EntityKey: t.RootCause, Detail: string(raw)}
	log.Info("严重度封顶", "id", t.IncidentID, "subject", t.SubjectKey, "reason", t.SeverityCap.Reason,
		"riskSeverity", t.SeverityCap.RiskSeverity, "available", t.SeverityCap.Available, "desired", t.SeverityCap.Desired)
	return []pendingWrite{{"添加时间线 " + t.IncidentID + " " + aiops.TimelineSeverityCapped, func(ctx context.Context) error {
		existing, err := s.repo.GetTimeline(ctx, t.IncidentID)
		if err != nil {
			return err
		}
		for _, e := range existing {
			if e.EventType == aiops.TimelineSeverityCapped {
				return nil
			}
		}
		return s.repo.AddTimeline(ctx, entry)
	}}}
}
