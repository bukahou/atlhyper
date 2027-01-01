package services

import "AtlHyper/atlhyper_master/shared/model"

// withIncident 记下源头落在这个服务上的那起事件。事件还没好、眼下的风险分却已经不高的，不写成正常：
// 风险分看的是这一刻，事件要稳住一阵才算好，两处说的不能打架
func withIncident(row model.ServiceRow, incidentID string) model.ServiceRow {
	row.IncidentID = incidentID
	row.Status = statusWithIncident(row.Status, incidentID)
	return row
}

// statusWithIncident 服务的状态加上「还有没好的事件」：服务清单、服务详情、依赖图的方块都经它
func statusWithIncident(st model.ViewStatus, incidentID string) model.ViewStatus {
	if incidentID != "" && (st.Code == model.ServiceOK || st.Code == model.ServiceUnknown) {
		return model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceOpenIncident}
	}
	return st
}
