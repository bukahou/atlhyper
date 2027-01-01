// atlhyper_master_v2/aiops/incident/impacts.go
// 被一起事件连带、自己没开事件的对象：落库（经写入队列）、详情里的 impacts 与 impactsStatus、进行中事件的被连带对象
package incident

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// ImpactCheck 一起事件这一轮取到了某一类证据（取到过的才在页面上写「没有被连带的」，没取到过的写「没取到」）
type ImpactCheck struct {
	IncidentID string
	Source     string
	At         time.Time
}

// ApplyImpacts 被连带对象与取到过的证据类别落库（经写入队列，排在建事件那一行之后；失败会重试）
func (s *Store) ApplyImpacts(ctx context.Context, impacts []*database.AIOpsIncidentImpact, checks []ImpactCheck) {
	writes := make([]pendingWrite, 0, len(impacts)+len(checks))
	for _, check := range checks {
		check := check
		writes = append(writes, pendingWrite{"记下事件 " + check.IncidentID + " 取到了 " + check.Source, func(ctx context.Context) error {
			return s.repo.MarkImpactChecked(ctx, check.IncidentID, check.Source, check.At)
		}})
	}
	for _, impact := range impacts {
		impact := impact
		writes = append(writes, pendingWrite{"记下事件 " + impact.IncidentID + " 连带的 " + impact.EntityKey, func(ctx context.Context) error {
			stored, err := s.repo.UpsertImpact(ctx, impact, aiops.IncidentImpactsMax)
			if err != nil || stored {
				return err
			}
			// 到了上限没记上（重启后内存里的计数从零开始时由库判）：记一笔，详情写「只记了前 N 个」
			return s.repo.MarkImpactChecked(ctx, impact.IncidentID, aiops.ImpactRoundCapped, impact.LastSeen)
		}})
	}
	if len(writes) > 0 {
		s.submit(ctx, writes...)
	}
}

// IncidentImpacts 一起事件的被连带对象与进行期间取到过的证据类别（与详情的 impacts 同一份）；读不到时为空（只留日志）
func (s *Store) IncidentImpacts(ctx context.Context, incidentID string) (impacts []aiops.IncidentAffected, checked []string) {
	rows, err := s.repo.ListImpacts(ctx, incidentID)
	if err != nil {
		log.Warn("读被连带的对象失败", "id", incidentID, "err", err)
	}
	impacts = make([]aiops.IncidentAffected, 0, len(rows))
	for _, row := range rows {
		impacts = append(impacts, affectedOf(row))
	}
	checked, err = s.repo.ListImpactChecks(ctx, incidentID)
	if err != nil {
		log.Warn("读被连带对象的证据类别失败", "id", incidentID, "err", err)
	}
	return impacts, checked
}

func affectedOf(row *database.AIOpsIncidentImpact) aiops.IncidentAffected {
	a := aiops.IncidentAffected{
		EntityKey: row.EntityKey, Kind: row.Kind, Via: row.Via, Edge: row.Edge, FirstSeen: row.FirstSeen, LastSeen: row.LastSeen,
		FailedCalls: row.FailedCalls, PeakErrorPct: row.PeakErrorPct, Source: row.Source,
	}
	a.Name, a.Environment = aiops.EntityLabel(a.EntityKey)
	a.ViaName, a.ViaEnvironment = aiops.EntityLabel(a.Via)
	return a
}

// annotateImpacts 详情：被连带对象、这一栏的情况、没取到过的证据类别。须在 annotateDetailLinks 之后（要看有没有归到源头下）
func (s *Store) annotateImpacts(ctx context.Context, detail *aiops.IncidentDetail) {
	impacts, checked := s.IncidentImpacts(ctx, detail.ID)
	detail.Impacts, detail.ImpactsUnchecked = ImpactsView(impacts, checked)
	detail.ImpactsStatus = ImpactsStatusOf(detail.Impacts, detail.ImpactsUnchecked, detail.Root != nil, slices.Contains(checked, aiops.ImpactRoundEvaluated))
	detail.ImpactsLimit = ImpactsLimitOf(checked)
}

// ImpactsLimitOf 有对象因到了上限没记上时为上限（详情的 impactsLimit）；否则为 nil
func ImpactsLimitOf(checked []string) *int {
	if !slices.Contains(checked, aiops.ImpactRoundCapped) {
		return nil
	}
	n := aiops.IncidentImpactsMax
	return &n
}

// ImpactsView 读到的记录 → 详情的两项：被连带对象（原样）与没取到过的证据类别（排序）
func ImpactsView(impacts []aiops.IncidentAffected, checked []string) ([]aiops.IncidentAffected, []string) {
	unchecked := []string{}
	for _, source := range aiops.ImpactSources {
		if !slices.Contains(checked, source) {
			unchecked = append(unchecked, source)
		}
	}
	return impacts, unchecked
}

// ImpactsStatusOf 被连带一栏的情况：有记录或取到过证据 = ok；都没有时，归到过源头下 = under_root（记在源头那一起），
// 算过（evaluated）= no_data（没取到调用数据），没算过 = not_recorded
func ImpactsStatusOf(impacts []aiops.IncidentAffected, unchecked []string, underRoot, evaluated bool) string {
	switch {
	case len(impacts) > 0 || len(unchecked) < len(aiops.ImpactSources):
		return aiops.ImpactsStatusOK
	case underRoot:
		return aiops.ImpactsStatusUnderRoot
	case evaluated:
		return aiops.ImpactsStatusNoData
	}
	return aiops.ImpactsStatusNotRecorded
}

// ActiveImpactOwners 某个集群里还在进行的事件的被连带对象：实体键 → 事件号（同一个对象被几起连带时取最早记下的）；读不到时为空
func (s *Store) ActiveImpactOwners(ctx context.Context, clusterID string) map[string]string {
	rows, err := s.repo.ListActiveImpacts(ctx, clusterID)
	if err != nil {
		log.Warn("读进行中事件的被连带对象失败", "cluster", clusterID, "err", err)
		return map[string]string{}
	}
	owners := make(map[string]string, len(rows))
	for _, row := range rows { // 按首次先后
		if _, ok := owners[row.EntityKey]; !ok {
			owners[row.EntityKey] = row.IncidentID
		}
	}
	return owners
}
