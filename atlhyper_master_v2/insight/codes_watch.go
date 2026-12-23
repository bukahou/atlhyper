package insight

// 所看的时间段里才开始看这个集群：再往前没在看，不说成「没有」
const (
	CodeIncidentsQuietSince     = "incidents.quiet_since"     // {at}：从 at 才开始看，到现在没有事件（看了不满 7 天，不说「最近 7 天没有」）
	CodeBriefCalmLearning       = "brief.calm_learning"       // {at}：刚开始看，没发现问题，各项平时的水平还在学（不说「一切正常」「在平时的范围内」）
	CodeBriefQuietSince         = "brief.quiet_since"         // {at}：从 at 才开始看，到现在没有事件
	CodeChangesRecordingStarted = "changes.recording_started" // {at}：从 at 才开始看这个集群，再往前有没有变更不知道
)
