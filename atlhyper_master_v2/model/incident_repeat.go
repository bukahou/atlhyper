package model

// 「反复出现」：同一个对象 IncidentRepeatedDays 天里出过至少 IncidentRepeatedMin 起（计划内的不数），或一起里自己好了又坏过。
// 几起算反复与通知里「反复出现」的默认次数相同；计划内的中断收成一行时也按这么多天数
const (
	IncidentRepeatedDays = 30
	IncidentRepeatedMin  = 3
)
