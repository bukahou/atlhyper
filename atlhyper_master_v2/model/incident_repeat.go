package model

// 「反复出现」：同一个对象的同一种事，IncidentRepeatedDays 天里出过至少 IncidentRepeatedMin 次（一起里自己好了又坏过的也算次数，
// 计划内的不算），并且最近 IncidentRepeatedAgainDays 天里又出过。按对象与同一种事各收成一行。
// 几次算反复与通知里「反复出现」的默认次数相同；计划内的中断收成一行时也按 IncidentRepeatedDays 天数
const (
	IncidentRepeatedDays      = 30
	IncidentRepeatedMin       = 3
	IncidentRepeatedAgainDays = 7
)
