// atlhyper_master_v2/model/incidents_overview.go
// 新界面事件页顶上的四个数与「最近 7 天每天几起」（GET /api/v2/aiops/incidents/overview）
package model

// IncidentsOverview 事件页的汇总；日期按请求带的时区切（tz，缺省 UTC）
type IncidentsOverview struct {
	TZ string `json:"tz"`
	// WatchedSince 从这一刻（RFC 3339）才开始看这个集群，落在最近 7 天里时才有：再往前没在看，不能说成「没有事件」
	WatchedSince *string `json:"watchedSince,omitempty"`
	// Active 仍在异常中的（warning / incident）；ActiveFirst 其中开始得最早的一起，没有时为 null
	Active      int                 `json:"active"`
	ActiveFirst *IncidentRefSummary `json:"activeFirst"`
	// ActiveLead 总览简报说的那一起：ActiveFirst 归在还在进行的源头下、或是同组组员而代表还在进行时改取源头 / 代表，否则就是它；没有进行中的为 null
	ActiveLead *ActiveLead `json:"activeLead"`
	// ActiveList 仍在异常中的每一起（按开始从早到晚），顶上那句的「查看」按钮按它给；挂在源头下的带上源头
	ActiveList []ActiveIncidentRef `json:"activeList"`
	// Last7d 最近 7 天开始的事件数，其中严重度在 SevereFrom 及以上的几起（Daily 的 critical 同一口径）
	Last7d       int    `json:"last7d"`
	Last7dSevere int    `json:"last7dSevere"`
	SevereFrom   string `json:"severeFrom"`
	// Known7d 最近 7 天开始的里查清了原因的几起（含只查清了直接原因的）；MedianSeconds 其中已经恢复的，一半在这么久之内好，没有为 null；
	// Common 最常见的是哪一种（至少两起），没有为 null
	Known7d       int             `json:"known7d"`
	MedianSeconds *int64          `json:"medianSeconds"`
	Common        *CommonIncident `json:"common"`
	// ExpectedLast7d 最近 7 天开始、现在仍按计划内的中断算的几起：不在 Last7d、进行中、恢复时长与反复出事的对象里
	ExpectedLast7d int `json:"expectedLast7d"`
	// MTTRSeconds 最近 7 天开始、已经恢复的事件从首次异常到最终回落（复发过的含几段之间已恢复的时间）的平均时长；MTTRPrevWeekSeconds 再往前 7 天的；没有已恢复的为 null。
	// 失联关闭的不算恢复。口径（算了几起、几起没算、其中失联关闭的几起）在 MTTR / MTTRPrevWeek
	MTTRSeconds         *float64 `json:"mttrSeconds"`
	MTTRPrevWeekSeconds *float64 `json:"mttrPrevWeekSeconds"`
	// ActiveMeanSeconds 同一批事件（与 MTTR 同一个口径、同样不算失联关闭的）各自出问题的几段相加（不含两段之间已恢复的时间）的平均；
	// 没复发过的与 MTTRSeconds 量的是同一段。ActiveMeanPrevWeekSeconds 再往前 7 天的；没有已恢复的为 null
	ActiveMeanSeconds         *float64      `json:"activeMeanSeconds"`
	ActiveMeanPrevWeekSeconds *float64      `json:"activeMeanPrevWeekSeconds"`
	MTTR                      RecoveryBasis `json:"mttr"`
	MTTRPrevWeek              RecoveryBasis `json:"mttrPrevWeek"`
	// LastResolvedAt 最近 14 天里最后一起事件恢复的时刻（UTC 的 RFC 3339；失联关闭的不算恢复）；没有时为 null
	LastResolvedAt *string `json:"lastResolvedAt"`
	// Recurring 30 天内出事最多的主体（根因实体），最多 3 个
	Recurring []SubjectCount `json:"recurring"`
	// Daily 最近 7 天每天的事件数（按开始时间），从早到晚
	Daily []IncidentDay `json:"daily"`
}

// CommonIncident 最常见的一种：Kind 是 aiops.IncidentWhat 的 Kind，IncidentKindRelease，
// 或一个原因弄坏一片的那几种（CoGroupKindTogether / Entry / Dependency）
type CommonIncident struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// IncidentKindRelease 发布时出的：同一次发布带出的一组，与发布卡住的
const IncidentKindRelease = "release"

// 平均恢复时间量的是哪一段（RecoveryBasis.Measure）
const RecoveryMeasureToRecovery = "started_to_recovery" // 从开始到风险回落（不含确认稳定的保持期与之后的观察期）

// RecoveryBasis 平均恢复时间的口径：哪几天开始的事件、量哪一段、算了几起
type RecoveryBasis struct {
	WindowDays int    `json:"windowDays"`
	Measure    string `json:"measure"`
	// Closed / Recovering 算进去的：已关闭的、还在恢复观察中的；Ongoing 没算的：还在异常中的；
	// Lost 没算的：失联关闭的（主体长时间没有数据而关闭，实际何时恢复不知道）
	Closed     int `json:"closed"`
	Recovering int `json:"recovering"`
	Ongoing    int `json:"ongoing"`
	Lost       int `json:"lost"`
	// NewUsual 没算的：人认作新的平时的（没有恢复，也不再当问题）
	NewUsual int `json:"newUsual"`
}

// IncidentRefSummary 一起事件的编号与主体名
type IncidentRefSummary struct {
	ID          string `json:"id"`
	SubjectType string `json:"subjectType"`
	SubjectName string `json:"subjectName"`
	Severity    string `json:"severity"`
}

// ActiveLead.Via：开始最早的那一起怎么走到简报说的这一起
const (
	ActiveLeadViaSelf    = "self"    // 就是它自己
	ActiveLeadViaRoot    = "root"    // 它归在还在进行的拓扑源头下，取源头
	ActiveLeadViaCoGroup = "cogroup" // 它是同组的组员、代表还在进行，取代表
)

// ActiveLead 简报说的那一起。Impacted 归到它下面的受影响事件（曾经归到过的都算，与列表的 linkedCount 同一份），
// ImpactedActive 其中还在进行的；CoGroupOthers 它是同组代表时组里另外几起
type ActiveLead struct {
	ID             string `json:"id"`
	SubjectType    string `json:"subjectType"`
	SubjectName    string `json:"subjectName"`
	Severity       string `json:"severity"`
	Via            string `json:"via"`
	Impacted       int    `json:"impacted"`
	ImpactedActive int    `json:"impactedActive"`
	CoGroupOthers  int    `json:"coGroupOthers"`
}

// ActiveIncidentRef 一起进行中的事件：编号、主体名、风险是否已回落正在确认、挂在哪一起源头下（不是组员为空串）
type ActiveIncidentRef struct {
	ID              string `json:"id"`
	SubjectType     string `json:"subjectType"`
	SubjectName     string `json:"subjectName"`
	Clearing        bool   `json:"clearing"`
	RootIncidentID  string `json:"rootIncidentId"`
	RootSubjectName string `json:"rootSubjectName"`
}

// SubjectCount 一个实体与它的次数。Type、Namespace 与事件列表的主体同一种写法：同名的入口、服务与工作负载靠它们分开；
// 集群级的 Namespace 为空串
type SubjectCount struct {
	EntityKey string `json:"entityKey"`
	Type      string `json:"type"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Count     int    `json:"count"`
}

// IncidentDay 一天的事件数：严重度在 IncidentsOverview.SevereFrom 及以上的记作 critical，其余记作 warning
type IncidentDay struct {
	Day      string `json:"day"` // YYYY-MM-DD（请求的时区）
	Warning  int    `json:"warning"`
	Critical int    `json:"critical"`
}
