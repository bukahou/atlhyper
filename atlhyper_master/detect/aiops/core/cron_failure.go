package core

import (
	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// heldCronFailures 定时任务失败开的事件还开着，那个失败的 Job 却已经被清理掉：定时任务有一次更晚的成功（或被暂停、删掉）之前接着算。
// 认的是事件的源头是一个 Job（只有「Job 失败」会落在 Job 上）；源头随事件存着，主控重启后照样认得
func (e *engine) heldCronFailures(clusterID string, snap *cluster.ClusterSnapshot, now int64) []*aiops.AnomalyResult {
	if e.sm == nil {
		return nil
	}
	unrecovered := baseline.UnrecoveredCronJobs(snap)
	if len(unrecovered) == 0 {
		return nil
	}
	var held []*aiops.AnomalyResult
	for _, en := range e.sm.ActiveIncidents(clusterID) {
		if unrecovered[en.SubjectKey] != nil && aiops.ExtractEntityType(en.RootCause) == "job" {
			held = append(held, baseline.CronJobStillFailed(en.SubjectKey, now))
		}
	}
	return held
}
