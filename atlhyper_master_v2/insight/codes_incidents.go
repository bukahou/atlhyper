package insight

// 最近 7 天里有人认作新的平时的：没有恢复，不说「都已恢复」
const (
	CodeIncidentsCalmNewUsual        = "incidents.calm_new_usual"         // {count, accepted}：没有进行中的，最近 7 天几起，其中几起没有恢复、人认作了新的平时
	CodeBriefRecentIncidentsNewUsual = "brief.recent_incidents_new_usual" // {count, accepted}：最近 7 天几起，其中几起没有恢复、人认作了新的平时
)
