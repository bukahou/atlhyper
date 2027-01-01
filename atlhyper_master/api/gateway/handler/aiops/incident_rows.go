package aiops

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

func (h *AIOpsIncidentHandler) withCauses(r *http.Request, clusterID string, list []*aiops.Incident) ([]model.IncidentRow, error) {
	ids := make([]string, len(list))
	for i, inc := range list {
		ids[i] = inc.ID
	}
	causes, err := h.svc.GetIncidentCauses(r.Context(), clusterID, ids)
	if err != nil {
		return nil, err
	}
	envs, err := h.svc.IncidentEnvGroups(r.Context(), clusterID, list)
	if err != nil {
		return nil, err
	}
	rows := make([]model.IncidentRow, len(list))
	for i, inc := range list {
		cause := causes[inc.ID]
		if !handler.CanReadInvestigation(r) {
			cause = cause.WithoutText()
		}
		rows[i] = model.IncidentRow{Incident: inc, Cause: cause, Repeat: inc.Repeat, EnvGroup: envs[inc.ID], Folded: model.FoldedOf(inc)}
	}
	return rows, nil
}

// plannedRepeats 计划内的中断收成的几行；没有通知设置权限的人看不到维护时段的名字与编号
func (h *AIOpsIncidentHandler) plannedRepeats(r *http.Request, clusterID string) ([]aiops.PlannedRepeat, error) {
	planned, err := h.svc.GetAIOpsPlannedRepeats(r.Context(), clusterID)
	if err != nil || handler.CanSeeConditionSpecifics(r) {
		return planned, err
	}
	hidden := make([]aiops.PlannedRepeat, len(planned))
	for i := range planned {
		hidden[i] = planned[i].WithoutNotifySettings()
	}
	return hidden, nil
}
