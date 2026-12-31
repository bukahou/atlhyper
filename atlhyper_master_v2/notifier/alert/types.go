// atlhyper_master_v2/notifier/alert/types.go
// 统一告警对象：事件、Agent 心跳、K8s Warning 事件都先变成 Alert，再进入同一条通知管道
package alert

import "time"

// Source 告警来源
type Source string

const (
	SourceIncident  Source = "incident"  // AIOps 事件
	SourceHeartbeat Source = "heartbeat" // Agent 心跳
	SourceTelemetry Source = "telemetry" // 监控数据断了（采集器停了、库查不了）
	SourceK8sEvent  Source = "k8s_event" // K8s Warning 事件（旧，默认关）
	SourceProbe     Source = "probe"     // 外部探测：从外面打不开、证书快到期（改为开事件后不再产生；旧告警、送达记录与已建的路由 / 静默规则里还有）
)

// Status 告警状态
type Status string

const (
	StatusFiring   Status = "firing"
	StatusResolved Status = "resolved"
)

// Kind 告警最近一次变化的种类。
//
// 前五种是告警自身的变化；KindRepeat 只出现在送达记录里（对持续中的告警再提醒一次），不会写进告警。
type Kind string

const (
	KindFiring    Kind = "firing"    // 触发
	KindEscalated Kind = "escalated" // 严重度升高
	KindRecurred  Kind = "recurred"  // 恢复后复发
	KindFlapping  Kind = "flapping"  // 警告级反复到阈值
	KindResolved  Kind = "resolved"  // 恢复
	KindRepeat    Kind = "repeat"    // 重复提醒
	// KindReoccurring 恢复通知发出（或压着等稳定）后短时间内又触发，已是这一轮反复里第 N 次坏（N 在 DetailReoccurrences）：
	// 不再一来一回成对地发，改发这一种，有最小间隔
	KindReoccurring Kind = "reoccurring"
)

// NeedsResponse 这种通知是不是要人响应的（开始、升级、复发、反复、重复提醒）：恢复通知不算，认不出的种类也不算。
// 复盘的「第一次发出通知」、进行中没人认领时的等待都只从这几种算起
func (k Kind) NeedsResponse() bool {
	switch k {
	case KindFiring, KindEscalated, KindRecurred, KindFlapping, KindRepeat, KindReoccurring:
		return true
	}
	return false
}

// NeedsResponseKind 送达记录里的种类（字符串）是不是要人响应的通知，见 Kind.NeedsResponse
func NeedsResponseKind(kind string) bool { return Kind(kind).NeedsResponse() }

// Opens 这种变化是否代表「告警开始了」。
// 开始类的通知还没发出去时，后到的升级不改写它：收件人看到的第一条必须是「开始」
func (k Kind) Opens() bool {
	return k == KindFiring || k == KindRecurred || k == KindFlapping
}

// 标签键：供路由规则与静默匹配
const (
	LabelNamespace   = "namespace"
	LabelSubject     = "subject"     // 主体键，如 shop/deployment/api
	LabelSubjectType = "subjectType" // deployment / statefulset / node ...
)

// 详情键：供消息模板与接口展示
const (
	DetailIncidentID     = "incidentId"
	DetailRootCause      = "rootCause"      // 领头实体
	DetailMemberCount    = "memberCount"    // 本轮有风险的成员数
	DetailMembers        = "members"        // 成员实体键，逗号分隔（过多时截断）
	DetailPeakRisk       = "peakRisk"       // 峰值风险，0–100
	DetailRecurrence     = "recurrence"     // 复发次数
	DetailOccurrences24h = "occurrences24h" // 近 24 小时发生次数
	DetailLastHeartbeat  = "lastHeartbeat"  // 最后一次心跳（RFC 3339）
	DetailTelemetryGap   = "telemetryGap"   // 监控数据怎么断的（TelemetryGap*）
	DetailEventKind      = "eventKind"      // K8s 事件涉及的资源类型
	DetailEventName      = "eventName"      // K8s 事件涉及的资源名
	DetailEventReason    = "eventReason"    // K8s 事件的 Reason
	DetailEventCount     = "eventCount"     // K8s 事件累计次数
	DetailProbeCheck     = "probeCheck"     // 外部探测的哪一项：unreachable / cert_expiring
	DetailProbeHost      = "probeHost"      // 外部探测的域名
	DetailProbeFailures  = "probeFailures"  // 连续失败次数
	DetailProbeError     = "probeError"     // 最近一次失败的类别（dns / connect / tls / timeout / other）或状态码
	DetailMachine        = "machine"        // 没有声音的机器：领头的那一台
	DetailMachineCount   = "machineCount"   // 一共几台；只有一台时不写
	DetailMachineAll     = "machineAll"     // 有这一项 = 外面的机器全都没有声音
	DetailScriptCheck    = "scriptCheck"    // 脚本失败了、没按时跑：哪一项检测
	DetailScriptMachine  = "scriptMachine"  // 在哪台机器上
	DetailScript         = "script"         // 哪个脚本
	DetailScriptExit     = "scriptExit"     // 失败的：退出码；不知道时不写
	// 外面的机器上的容器停了：哪个容器、在哪台机器上
	DetailStoppedContainer = "stoppedContainer"
	// 盘快满了的：哪台节点或机器、挂在哪里
	DetailDiskHost  = "diskHost"
	DetailDiskMount = "diskMount"
	DetailStoppedOn = "stoppedOn"
	// 数据库、缓存出问题的：是哪一套、最要紧的那一样（model.MiddlewareStatus* 的代号，不记得时没有）
	DetailMiddleware        = "middleware"
	DetailMiddlewareProblem = "middlewareProblem"
	// 盘或内存要坏了的：哪一台、最要紧的那一样是哪一种东西、叫什么、怎样了（model.HealthPart、HealthCode 的代号，不记得时没有）
	DetailHardwareHost    = "hardwareHost"
	DetailHardwarePart    = "hardwarePart"
	DetailHardwareName    = "hardwareName"
	DetailHardwareProblem = "hardwareProblem"
	DetailCertDaysLeft    = "certDaysLeft" // 证书还剩几天
	DetailCertNotAfter    = "certNotAfter" // 证书到期时间（RFC 3339）
	// 事件告警的问题（标题按它写）：系统发现的是主证据的信号类型与原因码，告警条件开立 / 推进的是条件名
	DetailProblemSignal = "problemSignal"
	DetailProblemReason = "problemReason"
	// DetailWorseSince 一个服务比平时差（「持续变差」）的：从什么时候起；满一天还没回来的改成一天提醒一次（RepeatInterval）
	DetailWorseSince    = "worseSince"
	DetailConditionName = "conditionName"
	// DetailOnce 哪种问题告诉过一次就够（与 DetailProblemSignal 同一套码）：现在还是这种问题时，在持续也不按重复间隔再提醒，见 ToldOnce
	DetailOnce = "once"
	// DetailReoccurrences 这一轮反复里第几次坏，第一次也算（管道写，与 KindReoccurring 的通知里写的是同一个数）
	DetailReoccurrences = "reoccurrences"
	// 这一轮反复（管道写）：第一次从什么时候坏、眼下这一次从什么时候坏（RFC 3339），已经结束的几次一共坏了几秒
	DetailRoundSince  = "roundSince"
	DetailRoundSpell  = "roundSpell"
	DetailRoundBroken = "roundBroken"
	// DetailCoGroup 组员的告警：它所在的组合成的那一条告警的指纹（管道写；有它就不单独发，读回时据此接着合并）
	DetailCoGroup = "coGroup"
	// 组合成的那一条：哪一项检测（unreachable / cert_expiring / condition）、组里几起、各起的对象（逗号分隔，过多时截断）
	DetailCoGroupCheck   = "coGroupCheck"
	DetailCoGroupSize    = "coGroupSize"
	DetailCoGroupTargets = "coGroupTargets"
	// DetailCoGroupTargetKeys 同上，写成实体键（域名原样），逗号分隔：消息与页面按它写成各自的语言
	DetailCoGroupTargetKeys = "coGroupTargetKeys"
	// DetailLinkedRoot 发这一条时它归在哪个源头下（主体键；管道写）：源头自己还没通知过人，先发的这一条里就写出来
	DetailLinkedRoot = "linkedRoot"
	// DetailLinkedOnlyCaller 那个源头是数据库、外部地址，而且只看得到这一个在用（管道写）：慢（OnlyCallerSlow）还是失败（OnlyCallerFails）
	DetailLinkedOnlyCaller = "linkedOnlyCaller"
	// 源头恢复时，归到它下面过的受影响主体：已一并恢复的、风险已回落在确认中的、仍未恢复的（逗号分隔的主体键；管道写，恢复通知按它写「影响对象」）
	DetailImpactRecovered = "impactRecovered"
	DetailImpactClearing  = "impactClearing"
	DetailImpactOngoing   = "impactOngoing"
	DetailImpactUnknown   = "impactUnknown" // 读不到当前状态的
)

// 只看得到一个调用方时，它怎么了
const (
	OnlyCallerSlow  = "slow"
	OnlyCallerFails = "fails"
)

// 监控数据怎么断的
const (
	TelemetryGapNoData      = "no_data"      // 查得到，没有新数据：采集器停了
	TelemetryGapQueryFailed = "query_failed" // 存监控数据的库查不了
	// SignalClockOff 集群的时钟与主控差得多（DetailProblemSignal 的取值）
	SignalClockOff = "clock_off"
	// SignalNodeClockOff 一台节点的时钟与别的机器差得多
	SignalNodeClockOff = "node_clock_off"
	// SignalNodeAgentGone 一台节点上的 Agent 断了；SignalNodeAgentsGone 全部节点上的都断了
	SignalNodeAgentGone  = "node_agent_gone"
	SignalNodeAgentsGone = "node_agents_gone"
	// SignalTracesSampled 链路只剩平时的几成（同上）
	SignalTracesSampled = "traces_sampled"
	SignalRequestsFewer = "requests_fewer" // 几个服务的请求一起少了，分不清是采样改了还是没人访问
)

// CoGroupCheckCondition 组合成的那一条：由同一条告警条件开立（自带检测两项用 ProbeCheck* 的值）
const CoGroupCheckCondition = "condition"

// CoGroupCheckReplicas 同一组副本先后出同样的事（风险状态机开的事件）合成的那一条
const CoGroupCheckReplicas = "replicas"

// CoGroupCheckNode 节点不就绪或重启时出的事合成的那一条（哪台节点在 DetailCoGroupNode）
const CoGroupCheckNode = "node"

// DetailCoGroupNode 节点组合成的那一条：哪台节点
const DetailCoGroupNode = "coGroupNode"

// CoGroupCheckRelease 同一次发布带出的几起合成的那一条（哪一次发布在 DetailCoGroupApp、DetailCoGroupRevision）
const CoGroupCheckRelease = "release"

// 一个原因弄坏一片的几种合成的那一条：同一分钟一起坏的、共同的入口、共同的数据库或外部地址
const (
	CoGroupCheckTogether   = "together"
	CoGroupCheckEntry      = "entry"
	CoGroupCheckDependency = "dependency"
	// DetailCoGroupRule 这一组按什么规则归的（cogroup.OneCauseRule）：重启之后组员变化还没到时按它写
	DetailCoGroupRule = "coGroupRule"
	// DetailCoGroupShared、DetailCoGroupSharedName 共同的那一处是哪一种（aiops.Shared*，共同的入口是那个组件的类型）、叫什么；说不出没有
	DetailCoGroupShared     = "coGroupShared"
	DetailCoGroupSharedName = "coGroupSharedName"
	// DetailCoGroupHow 共同的数据库、外部地址是在出错还是变慢（CoGroupHow*）；说不准为空
	DetailCoGroupHow  = "coGroupHow"
	CoGroupHowFailing = "failing"
	CoGroupHowSlow    = "slow"
	// DetailCoGroupNamed 第一条里写到过的那几处（命名空间/名字，或域名），逗号分隔
	DetailCoGroupNamed = "coGroupNamed"
	// DetailCoGroupMore 牵连变多已经补说过一次；DetailCoGroupLeft 已经说过还剩几个没好
	DetailCoGroupMore = "coGroupMore"
	DetailCoGroupLeft = "coGroupLeft"
	// DetailCoGroupUnsaid 合成时里面的都各自说过、没有另说，合成的这一条还没真的告诉过人
	DetailCoGroupUnsaid = "coGroupUnsaid"
)

// 同一次发布合成的那一条：同步的应用、提交号
const (
	DetailCoGroupApp      = "coGroupApp"
	DetailCoGroupRevision = "coGroupRevision"
)

// 外部探测告警的两项
const (
	ProbeCheckUnreachable  = "unreachable"
	ProbeCheckCertExpiring = "cert_expiring"
)

// Alert 统一告警对象
type Alert struct {
	Fingerprint string // 稳定标识：同一个问题始终是同一个值
	Source      Source // incident / heartbeat / telemetry / k8s_event / probe
	ClusterID   string
	Severity    Severity // low / medium / high / critical（与 AIOps 的四档一致）
	Status      Status   // firing / resolved
	Kind        Kind     // 最近一次变化：firing / escalated / recurred / flapping / resolved
	Title       string   // 默认语言的原文；发出去的按 TitleText
	Summary     string   // 默认语言的原文；发出去的按 SummaryText
	// SummaryFacts 那一句说的事（用 Say 写上）；没有时照 Summary 原文
	SummaryFacts *SummaryFacts
	Labels       map[string]string // namespace、subject、subjectType，供规则与静默匹配
	Details      map[string]string // 根因实体、成员、峰值风险、复发次数、事件号等，供模板使用
	StartsAt     time.Time
	EndsAt       *time.Time
	UpdatedAt    time.Time
	// WorsenedAt 坏到现在这样的时刻（可能比升级早：升级要再看几分钟）。只在提交给管道的那一刻有意义；零值 = 就是提交的时候
	WorsenedAt time.Time

	// Quiet 这次变化不发通知。只在提交给管道的那一刻有意义，不落库。
	// 用于「结束了但并不是真的恢复」：事件失联关闭、K8s 事件长时间没有再出现
	Quiet bool
	// Early 还没升级、因为到了「高」就先说的：归在源头下面、源头还没说的，等源头说（见 pipeline 的 waitsForSource）；升级时换成不是
	Early bool
	// NeverEscalated 没升级过就好了的：管道按存着的那一条是怎么说的收尾——反复类照旧留着，说的是「内存撑满被终止」的安静结束，
	// 其余（开立时就告诉过人的）发恢复通知。没告诉过人的没有那一条，什么也不做
	NeverEscalated bool
	// AfterCannotTell 数据回来、确认还坏着：只有在持续的告警现在说的是「读不到数据，不知道好没好」时才起作用（所以同一起只补一次），
	// 别的时候什么也不做。只在提交给管道的那一刻有意义，不落库
	AfterCannotTell bool
}

// Label 取标签值；没有时返回空串
func (a *Alert) Label(key string) string { return a.Labels[key] }

// Detail 取详情值；没有时返回空串
func (a *Alert) Detail(key string) string { return a.Details[key] }

// ToldOnce 现在的问题告诉过一次就够，不重复提醒
func (a *Alert) ToldOnce() bool {
	return a.Details[DetailOnce] != "" && a.Details[DetailOnce] == a.Details[DetailProblemSignal]
}
