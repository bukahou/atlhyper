// atlhyper_master_v2/aiops/incident/activity.go
// 事件进行中的一轮记录：成员表跟上当前成员，累计成员的信号（关键证据）
package incident

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// signalRecord 一个成员的一条信号 → 累计记录（只填写入需要的字段，首次 / 次数由库里累计）
func signalRecord(incidentID string, member *aiops.EntityRisk, signal aiops.RiskSignal, at time.Time) *database.AIOpsIncidentSignal {
	return &database.AIOpsIncidentSignal{
		IncidentID: incidentID, EntityKey: member.EntityKey, Metric: signal.Metric,
		LastSeen: at, MaxScore: signal.Score, Detail: signal.Detail, Reason: signal.Reason, ModelDetail: signal.ModelDetail, UsualJSON: signal.Usual.JSON(), MemoryJSON: signal.Memory.JSON(),
	}
}

// RecordActivity 事件进行中（两次状态变化之间）的一轮记录：
// 成员表跟上当前成员（Pod 重建换了名字的新成员也能进来），并累计成员的信号（关键证据）。
// rootCause 是状态机记下的源头（⛔ 不取本轮的领头：滚动出来的新 Pod 会成为领头，但它不是源头）。
// 没有本地信号的成员（风险来自依赖传播）不记证据
func (s *Store) RecordActivity(ctx context.Context, incidentID, rootCause string, risk *aiops.SubjectRisk, at time.Time) {
	if risk == nil || len(risk.Members) == 0 {
		return
	}
	source := aiops.IncidentTransition{IncidentID: incidentID, RootCause: rootCause}
	writes := append(s.leadWrites(source, risk), s.memberSignalWrites(incidentID, risk.Members, at)...)
	s.submit(ctx, writes...)
}

// memberSignalWrites 每个成员的每条信号一步累计写入
func (s *Store) memberSignalWrites(incidentID string, members []*aiops.EntityRisk, at time.Time) []pendingWrite {
	var writes []pendingWrite
	for _, member := range members {
		if member == nil || member.RLocal == 0 {
			continue
		}
		for _, signal := range member.Signals {
			record := signalRecord(incidentID, member, signal, at)
			writes = append(writes, pendingWrite{"累计事件证据 " + incidentID, func(ctx context.Context) error {
				return s.repo.UpsertSignal(ctx, record)
			}})
		}
	}
	return writes
}
