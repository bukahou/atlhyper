package aiops

import (
	"net/http"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model"
)

// incidentRow 列表的一行：事件，与它的「为什么」（没有权限看结论的只有查到哪一步）
type incidentRow struct {
	*aiops.Incident
	Cause *model.IncidentCause `json:"cause"`
}

func (h *AIOpsIncidentHandler) withCauses(r *http.Request, clusterID string, list []*aiops.Incident) ([]incidentRow, error) {
	ids := make([]string, len(list))
	for i, inc := range list {
		ids[i] = inc.ID
	}
	causes, err := h.svc.GetIncidentCauses(r.Context(), clusterID, ids)
	if err != nil {
		return nil, err
	}
	rows := make([]incidentRow, len(list))
	for i, inc := range list {
		cause := causes[inc.ID]
		if !handler.CanReadInvestigation(r) {
			cause = cause.WithoutText()
		}
		rows[i] = incidentRow{Incident: inc, Cause: cause}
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
