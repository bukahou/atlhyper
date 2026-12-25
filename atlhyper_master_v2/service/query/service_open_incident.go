package query

import "AtlHyper/atlhyper_master_v2/model"

// withIncident 记下源头落在这个服务上的那起事件。事件还没好、眼下的风险分却已经不高的，不写成正常：
// 风险分看的是这一刻，事件要稳住一阵才算好，两处说的不能打架
func withIncident(row model.ServiceRow, incidentID string) model.ServiceRow {
	row.IncidentID = incidentID
	if incidentID != "" && (row.Status.Code == model.ServiceOK || row.Status.Code == model.ServiceUnknown) {
		row.Status = model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceOpenIncident}
	}
	return row
}
