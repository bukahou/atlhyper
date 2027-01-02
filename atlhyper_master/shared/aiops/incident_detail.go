// incident_detail.go 事件详情：详情接口的响应、成员的现状，与证据的信号类型。

package aiops

import "time"

// IncidentDetail 事件详情（API 响应）
type IncidentDetail struct {
	Incident
	Entities []*IncidentEntity   `json:"entities"`
	Timeline []*IncidentTimeline `json:"timeline"`

	// ActualRecovery 服务实际恢复（查询层按当前快照补）：风险已回落（确认中、恢复观察中或已关闭）时给；还在异常中为 null
	ActualRecovery *IncidentActualRecovery `json:"actualRecovery"`

	// 以下为详情页的展示形态。
	// Headline / Evidence / TimelineView 由事件存储按库里的记录算出；Impact / Members 由查询层按当前快照补上
	Headline *IncidentHeadline `json:"headline"` // nil = 没有证据（原因见 EvidenceStatus）
	// EvidenceStatus 证据的情况：recorded = 有证据；propagation_only = 只有依赖传播、本主体没有本地异常；
	// not_recorded = 改版前的事件，当时没有记录证据
	EvidenceStatus string `json:"evidenceStatus"`
	// SubjectPresent 主体的对象在当前快照里是否还在（已删除时「下一步」里的查看按钮不可用）；nil = 不知道（快照不可用或类型不在快照里）
	SubjectPresent *bool                  `json:"subjectPresent"`
	Impact         IncidentImpact         `json:"impact"`       // 始终是对象：各项为 nil = 不知道或不适用（如集群快照不可用）
	Evidence       []IncidentEvidence     `json:"evidence"`     // 按信号类型去重，最高分从高到低
	Members        []IncidentMember       `json:"members"`      // 与 Entities 一一对应，带当前快照里的状态
	TimelineView   []IncidentTimelineItem `json:"timelineView"` // 状态与严重度的变化 + 合并后的检测记录
	// Verdict 顶上那句结论用哪个模板、填什么（查询层按证据与影响数字算好，页面只取模板）
	Verdict IncidentVerdict `json:"verdict"`
	// Showcase 哪几块证据直接放出来（Showcase*），其余收起
	Showcase []string `json:"showcase"`
	// RootNote 组员页顶上那一行：归到了哪个源头下、按两起现在的状态取哪种说法（查询层补；没有归到过源头下为 nil）
	RootNote *IncidentRootNote `json:"rootNote"`
	// Similar 同一主体在这起之前出过的事件（查询层补；查不到为 nil）
	Similar *IncidentSimilar `json:"similar"`
	// Previous / Next 恢复后稳定够久又出问题时前后另开的那一起（这一起接在谁后面 / 后面另开了谁）；没有为 null
	Previous *IncidentNeighbor `json:"previous"`
	Next     *IncidentNeighbor `json:"next"`
	// Segments 各段的起止（从早到晚；故障链按这一轮画、写出各段，不出详情接口）
	Segments []IncidentSegment `json:"-"`
	// RecurRule 这起事件恢复后再出问题算不算同一起（RecurRuleReopen / RecurRuleSame，Incident.RecurRule）；
	// RecurWithinSeconds 另开的门槛（model.IncidentRecurWithinSeconds），页面据此写说明
	RecurRule          string `json:"recurRule"`
	RecurWithinSeconds int    `json:"recurWithinSeconds"`
	// Observation 恢复观察中：观察期多长、预计何时关闭（ObservationOf）；不在恢复观察中为 null
	Observation *IncidentObservation `json:"observation"`
	// Impacts 被这一起连带、自己没开事件的对象（调用它失败的服务、5xx 的入口、探测失败的域名；记在源头或没有归到别人下面的那一起下，按首次先后）
	Impacts []IncidentAffected `json:"impacts"`
	// ImpactsStatus 被连带一栏的情况：ok = 进行期间取到过证据（Impacts 为空就是没有被连带的）；
	// no_data = 算过、一类证据都没取到过（没取到调用数据，不是没有）；under_root = 归到了源头下、自己没有记录（被连带的对象记在源头那一起）；
	// not_recorded = 没算过（改版前就结束的事件）
	ImpactsStatus string `json:"impactsStatus"`
	// ImpactsUnchecked 进行期间一次都没取到的证据类别（ImpactSource*，排序）：那几类的对象可能没记上
	ImpactsUnchecked []string `json:"impactsUnchecked"`
	// ImpactsLimit 被连带对象到了上限、有新对象没记上时为上限 N（页面写「只记了前 N 个」）；没到上限为 nil
	ImpactsLimit *int `json:"impactsLimit"`
	// ExpectedRelease 计划内的发布背后的那次发布（查询层按变更记录补）；不是发布、没查到为 null
	ExpectedRelease *IncidentRelease `json:"expectedRelease"`
	// Moments 来龙去脉的几个时刻（MomentsOf，查询层补）
	Moments []IncidentMoment `json:"moments"`
	// InvestigationState 原因查到哪一步（model.InvestigationState*，查询层补）：只说查没查清，谁都能看；结论本身另有权限
	InvestigationState string `json:"investigationState"`
	// NewUsual 「就当新的平时」一栏（引擎补）：「持续变差」的能不能认、认过了的是谁认的；别的事件为 null
	NewUsual *IncidentNewUsual `json:"newUsual"`
}

// 证据的情况（IncidentDetail.EvidenceStatus）
const (
	EvidenceRecorded        = "recorded"
	EvidencePropagationOnly = "propagation_only"
	EvidenceNotRecorded     = "not_recorded"
)

// 证据的信号类型（由指标名归类）
const (
	SignalContainerCrash      = "container_crash"
	SignalWorkloadUnavailable = "workload_unavailable"
	SignalK8sEvent            = "k8s_event"
	SignalRestarts            = "restarts"
	SignalNotReady            = "not_ready"
	SignalResource            = "resource"
	SignalNodePressure        = "node_pressure"
	SignalAPMErrors           = "apm_errors"
	SignalAPMLatency          = "apm_latency"
	SignalLogErrors           = "log_errors"
	// SignalLogWarnings 警告日志比平时多：不是报错，和错误日志分开列
	SignalLogWarnings = "log_warnings"
	// SignalRequestDrop 请求比平时少很多（Reason 为 no_requests / few_requests）
	SignalRequestDrop = "request_drop"
	// SignalRequestVolume 每秒请求数和平时不一样（多了或少了，统计判的）
	SignalRequestVolume = "request_volume"
	// SignalAlertCondition 用户设的告警条件过线（证据按指标分行，Reason 为指标键，如 pod.memory_limit_pct）
	SignalAlertCondition = "alert_condition"
	// SignalRuntime 服务自己上报的运行时异常（协程、堆、连接池占满）
	SignalRuntime = "runtime"
	// SignalJobFailed Job 判定失败（Reason 为 K8s 的失败原因，如 BackoffLimitExceeded）
	SignalJobFailed = "job_failed"
	// SignalRolloutStuck 一次发布过了期限还没完成（Reason 为 Rollout* 原因码）
	SignalRolloutStuck = "rollout_stuck"
	// SignalMemoryFilling 内存一直在涨，照这样一天之内会到上限
	SignalMemoryFilling = "memory_filling"
	// SignalNodeDown 节点不就绪或重启过（主体是节点的那一起；Reason 为 not_ready / rebooted）
	SignalNodeDown = "node_down"
	// 集群底层的几种（检查见 platformhealth；Reason 见 Platform* 原因码）
	SignalPodNetwork = "pod_network" // 一台节点上的 Pod 从别的节点连不上
	SignalDiskSlow   = "disk_slow"   // 一台节点的盘写入太慢
	SignalEtcd       = "etcd"        // 一个 API server 背后的 etcd 不答或太慢
	SignalDatastore  = "datastore"   // 同一项，k3s 不用 etcd 的：存 K8s 自己数据的那个数据库不答或太慢
	SignalClusterDNS = "cluster_dns" // 集群 DNS 不答
	SignalOther      = "other"
)

// MetricNodeDown 节点不就绪或重启的证据用的指标名（detect/aiops/nodedown 写，归到 SignalNodeDown）
const MetricNodeDown = "node_down"

// IncidentEvidence 一类信号的证据
type IncidentEvidence struct {
	Signal          string `json:"signal"`
	Reason          string `json:"reason"`
	AffectedMembers int    `json:"affectedMembers"`
	Detail          string `json:"detail"` // 最近一次的原文（已去掉 Pod UID 等噪音）
	// ModelDetail 最近一次交给模型的原文（同样去掉噪音）；没有单独写法为空，ForModel 退回 Detail
	ModelDetail string    `json:"-"`
	FirstSeen   time.Time `json:"firstSeen"`
	LastSeen    time.Time `json:"lastSeen"`
	Hits        int       `json:"hits"`
	MaxScore    float64   `json:"maxScore"`
	// Usual 「比平时差」的那几个数；别的证据为 nil
	Usual *WorseThanUsual `json:"usual"`
	// Memory 「内存快到上限」的那几个数与曲线；别的证据为 nil
	Memory *MemoryFilling `json:"memory"`
}

// ForModel 这条证据交给模型的形态：原因码经 ReasonForModel，原文取给模型的那一句
func (e IncidentEvidence) ForModel() IncidentEvidence {
	e.Reason = ReasonForModel(e.Signal, e.Reason)
	e.Detail, e.ModelDetail = orDetail(e.ModelDetail, e.Detail), ""
	e.Memory = e.Memory.forModel()
	return e
}

// IncidentMember 成员实体 + 当前快照里的状态
type IncidentMember struct {
	EntityKey  string  `json:"entityKey"`
	EntityType string  `json:"entityType"`
	Namespace  string  `json:"namespace"`
	Name       string  `json:"name"`
	Role       string  `json:"role"`
	RFinal     float64 `json:"rFinal"`  // 0–100
	IsLead     bool    `json:"isLead"`  // 源头：事件的根因实体；另有成员开始出问题更早时取最早的（与故障链的源头同一个判断）
	Present    bool    `json:"present"` // 当前快照里还在；false 时以下三项为空
	Status     string  `json:"status"`  // K8s 的叫法（Pod 为 DisplayStatus，正在被删除时是 Terminating）
	// StatusTone 状态的配色分组：ok / pending / bad；不在快照里为空串
	StatusTone string `json:"statusTone"`
	Restarts   *int   `json:"restarts"`
	Ready      string `json:"ready"`
	// CreatedAt Pod 的创建时刻（UTC）；不是 Pod、已不在快照里、或创建时刻不知道时为 nil
	CreatedAt *time.Time `json:"createdAt"`
	// CreatedAfterStart Pod 在事件开始之后才建（被删掉重建过）：Restarts 只从重建算起，之前的重启看不到
	CreatedAfterStart bool `json:"createdAfterStart"`
	// Host 入口：经过它的对外域名（有几个时取字母序第一个）；按 K8s Ingress 名记的入口、或对不上域名时为空
	Host string `json:"host,omitempty"`
}

// MemberSignal 事件里一个成员的一个异常指标（按成员 × 指标，不合并）：故障链按它定每一环开始出问题的时刻
type MemberSignal struct {
	// Since 「持续变差」的从什么时候起一直这样（比第一次记下早）；别的信号为零值
	Since time.Time `json:"-"`
	// Usual 「持续变差」最近一次说的几个数；别的信号为 nil
	Usual     *WorseThanUsual `json:"-"`
	EntityKey string          `json:"entityKey"`
	Metric    string          `json:"metric"`
	FirstSeen time.Time       `json:"firstSeen"`
	LastSeen  time.Time       `json:"lastSeen"`
	Hits      int             `json:"hits"`
	MaxScore  float64         `json:"maxScore"`
}
