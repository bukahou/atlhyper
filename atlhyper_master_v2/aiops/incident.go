// incident.go 一起事件本身：主体、严重度、状态与时刻，是不是计划内的中断，受影响的实体。

package aiops

import "time"

// ==================== 事件类型 ====================

// Incident 事件
type Incident struct {
	ID          string      `json:"id"`
	ClusterID   string      `json:"clusterId"`
	State       EntityState `json:"state"`
	Severity    string      `json:"severity"`    // 峰值严重度：只升不降，关闭后保留
	Subject     string      `json:"subject"`     // 主体键 "<ns>/<类型>/<名字>"：工作负载，或实体自身
	SubjectType string      `json:"subjectType"` // 由 Subject 解析：deployment / statefulset / daemonset / cronjob / job / pod / service / node / ingress / logs
	// SubjectNamespace / SubjectName 由 Subject 解析，页面直接显示；集群级对象（节点）的命名空间为空串
	SubjectNamespace string  `json:"subjectNamespace"`
	SubjectName      string  `json:"subjectName"`
	RootCause        string  `json:"rootCause"` // 根因实体（故障链的源头）：建事件时风险最高的成员；之后只有开始出问题更早的成员才取代它
	PeakRisk         float64 `json:"peakRisk"`
	// PeakRiskLevel 峰值风险的等级（与实体风险同一分档，见 RiskLevel），出接口时填，前端只按它上色
	PeakRiskLevel string `json:"peakRiskLevel"`
	// RiskBasis 峰值风险与成员风险的来历（RiskBasisOf）：severity 时风险是按严重度换算的常数，页面不当风险显示，写严重度
	RiskBasis string    `json:"riskBasis"`
	StartedAt time.Time `json:"startedAt"`
	// TimesReal 开始、结束按真的坏着的那一段记的；以前的事件为假（记的是发现与风险回落的时刻）
	TimesReal bool `json:"-"`
	// Blamed 多出来的时间或失败，大半花在哪一个数据库、集群外面的地址上：源头是它，它自己没有单独的检测；看不出为 null
	Blamed      *DependencyBlame `json:"blamed"`
	EscalatedAt *time.Time       `json:"escalatedAt"` // 首次升级到「事件中」的时刻；从未升级为 null
	ResolvedAt  *time.Time       `json:"resolvedAt"`
	CloseReason string           `json:"closeReason"` // "" 未关闭 / "recovered" 观察期满 / "stale" 失联
	DurationS   int64            `json:"durationS"`
	Recurrence  int              `json:"recurrence"`
	Summary     string           `json:"summary"`
	CreatedAt   time.Time        `json:"createdAt"`
	// Source detected（系统自己发现）/ condition（告警条件过线）/ detector（自带检测：从外面打不开、证书快到期）；
	// ConditionID 是开立它的条件，Detector 是开立它的那项自带检测（其余来源为 null）
	Source      string            `json:"source"`
	ConditionID string            `json:"conditionId"`
	Detector    *IncidentDetector `json:"detector"`
	// Expected 计划内的中断：哪一种、叫什么、到什么时候没恢复就转成正常故障、转的时刻；不是计划内开的为 null
	Expected *IncidentExpected `json:"expected"`
	// ConditionName 条件的名字（查询层补；条件已删除为空串）
	ConditionName string `json:"conditionName"`
	// ConditionHidden 条件开的事件，看的人没有通知设置的权限：名字与阈值不给（ConditionName 为空串，不是条件已删除）
	ConditionHidden bool `json:"conditionHidden"`
	// PostmortemStatus 复盘状态（查询层补）：none / draft / confirmed / skipped；事件还在进行为空串
	PostmortemStatus string `json:"postmortemStatus"`

	// 拓扑归并（当前有效的关联）
	RootIncidentID string            `json:"rootIncidentId"` // 受影响事件：归到的源头；否则空串
	Root           *IncidentLinkRef  `json:"root"`           // 受影响事件：源头的摘要（详情里带路径）；否则 nil
	LinkedCount    int               `json:"linkedCount"`    // 源头事件：归到它下面的受影响事件数；否则 0
	Impacted       []IncidentLinkRef `json:"impacted"`       // 源头事件：受影响事件（列表只在 grouped 时给，详情总是给，带路径）

	// Owner 处理人（查询层从处理流程模块补上）；没人认领为 null
	Owner *IncidentOwner `json:"owner"`
	// OwnerVersion 处理人版本（查询层补）：认领、转交、接手、放手各前进一次；认领 / 转交 / 放手要带上看到的这个数，
	// 期间别人改过处理人时按冲突拒绝。从没改过处理人（含改版前的事件）、没接处理流程时为 0
	OwnerVersion int64 `json:"ownerVersion"`
	// OwnerStatus 处理人一栏显示哪种：claimed 有人认领 / unclaimed 进行中没人认领 /
	// plan_recovered 没人认领、按方案恢复（方案执行过、达标，事件在那之后恢复）/
	// plan_unclear 没人认领、恢复了，有达标的方案但说不清是不是它的作用 / self_recovered 没人认领、也没有达标的方案就恢复了 /
	// not_needed 计划内的中断、没人认领（查询层补；没接处理流程时不给）
	OwnerStatus string `json:"ownerStatus,omitempty"`
	// PlanRecovery ownerStatus = plan_recovered / plan_unclear 时：几份方案达标、谁批准的（查询层补）；其余为 null
	PlanRecovery *IncidentPlanRecovery `json:"planRecovery"`
	// PlansToVerify 这起事件上几份方案的执行结果待核实（查询层补）；没有、没接上方案时为 0
	PlansToVerify int `json:"plansToVerify"`
	// WaitingSeconds 进行中、没人认领时：第一条通知发出去多久了（查询层补）；有人认领、已恢复或还没发出过通知为 null
	WaitingSeconds *int64 `json:"waitingSeconds"`

	// What 出了什么事：页面标题与列表照它写，与通知同一句；什么都没记下的旧事件为 null
	What *IncidentWhat `json:"what"`
	// Repeat 只看反复出现的时：这个对象的这种事一共出过几次（查询层补）；别的时候为 nil。只写在列表的行上（model.IncidentRow）
	Repeat *IncidentRepeat `json:"-"`

	// CoGroup 同一时刻一起出问题的那一组（同一条检测在几个对象上同时触发）；不在组里为 nil。
	// 只表示同时发生，不是因果上的源头（那是 Root）
	CoGroup *IncidentCoGroup `json:"coGroup"`

	// IncidentEpisodes 实际出问题的几段：最近一次（开始或复发）的时刻、各段相加的时长、几段（查询层按时间线补）
	IncidentEpisodes

	// Clearing 还在警告 / 事件中、但风险已降到清除门槛以下、正在等清除保持期（页面写「已回落，确认中」）；其余为 null。
	// 只在内存里的判断进度，状态本身不变；有它时出问题的时长只算到回落的那一刻
	Clearing *IncidentClearing `json:"clearing"`
	// EvidenceGaps 还没关闭的事件，这一轮它所依据、采集断了的几路（这一项证据不足、最后可信时间）：
	// 采集恢复前，开立、升级、回落与按删除收尾的判断都暂停在当前状态；没有为 null。只在内存里，主控重启后要等下一轮
	EvidenceGaps []EvidenceGap `json:"evidenceGaps"`
}

// IncidentExpected 一起计划内开的事件
type IncidentExpected struct {
	Kind  string `json:"kind"`  // rollout / window / cordon（ExpectedKind*）
	Label string `json:"label"` // 发布：工作负载名；维护时段：时段名；节点：节点名
	// LabelHidden 维护时段的名字只给能管通知设置的人：看的人没有权限时 Label 为空串、这里为真
	LabelHidden bool `json:"labelHidden"`
	// WindowID 维护时段的编号（页面点过去看那一条用）：发布的、看的人没有权限看名字的为 null；那一条后来可能已经删掉
	WindowID *int64    `json:"windowId"`
	Until    time.Time `json:"until"`
	Ref      string    `json:"-"` // 来源自己认的编号，不对外
	// OverdueAt 转成正常故障的时刻；null = 没转过，仍按计划内
	OverdueAt *time.Time `json:"overdueAt"`
}

// IsExpected 现在按计划内的中断算（没转成正常故障）：不通知、不自动调查、不算进统计
func (inc *Incident) IsExpected() bool {
	return inc.Expected != nil && inc.Expected.OverdueAt == nil
}

// IncidentEntity 受影响实体
type IncidentEntity struct {
	IncidentID string  `json:"incidentId"`
	EntityKey  string  `json:"entityKey"`
	EntityType string  `json:"entityType"`
	Namespace  string  `json:"namespace"` // 由 EntityKey 解析；集群级对象为空串
	Name       string  `json:"name"`      // 由 EntityKey 解析
	RLocal     float64 `json:"rLocal"`
	RFinal     float64 `json:"rFinal"`
	Role       string  `json:"role"`
}
