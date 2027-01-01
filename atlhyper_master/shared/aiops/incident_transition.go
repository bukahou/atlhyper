// incident_transition.go 事件变化：一轮评估里的主体风险，与事件每变一次发给订阅方的内容（含节点重启、自带检测、告警条件给的那几样）。

package aiops

import (
	"math"
	"time"
)

// ==================== 主体与事件变化 ====================

// SubjectRisk 一个主体在本轮评估中的风险。
// 主体是状态机与事件的单位：有上级工作负载的 Pod 归到工作负载，其余实体的主体就是自身。
type SubjectRisk struct {
	SubjectKey string
	RFinal     float64       // = Lead.RFinal
	Lead       *EntityRisk   // 风险最高的成员
	Members    []*EntityRisk // RFinal > 0 的成员，按风险从高到低（含 Lead）
	// Evidence 这一轮有没有新证据撑着的那一份；nil = 证据全部是新的（见 SubjectEvidence）
	Evidence *SubjectEvidence
	// Serving 主体是工作负载、这一轮真采到它时的副本数（严重度封顶按它判，见 Severity）；别的主体、没采到或沿用上一轮的为 nil
	Serving *WorkloadReplicas
	// RequestsWorse 主体是工作负载：它背后的服务这一轮有请求失败、变慢或少了的信号（core.markRequestsWorse）
	RequestsWorse bool
	// Confirmed 送来之前就已经连续确认过的那一份（集群底层的检查）：开立与升级不再等保持期；nil = 都要等
	Confirmed *ConfirmedRisk
	// AllDown 确定全断：工作负载一个能接请求的副本都没有、节点失联，已经满了该等的时间。升级不再等保持期，严重度至少「高」
	AllDown bool
	// Real 真的从哪一刻坏起、好了的是哪一刻：服务按每一分钟的数，工作负载与 Pod 按就绪条件变的时刻，节点按它的就绪条件；
	// nil = 看不出来，按风险过线的时刻
	Real *RealSpan
}

// RealSpan 真的坏着的起止
type RealSpan struct {
	From time.Time
	// To 已经好了的：最后坏到哪一刻；零 = 还坏着，或说不准
	To time.Time
	// ByMinute 一分钟一分钟看着的：该等的时间从真的那一刻算起。别的只用来写起止，照旧从风险过线、回落的时刻等
	ByMinute bool
	// Sharp 坏得明显（错误率、P99 过了固定的线），现在还坏着：升级要看的那几分钟从真的坏起算
	Sharp bool
	// Steady 不明显、可是一分钟一分钟看下来一直没好（持续变差，已经看满了要看的时间），现在还坏着
	Steady bool
}

// ConfirmedRisk 已经连续确认过的风险：有多高、从什么时候开始
type ConfirmedRisk struct {
	RFinal float64
	Since  time.Time
}

// TransitionKind 事件变化的种类
type TransitionKind string

const (
	TransitionCreated         TransitionKind = "created"          // 健康 → 警告
	TransitionEscalated       TransitionKind = "escalated"        // 警告 → 事件中
	TransitionSeverityRaised  TransitionKind = "severity_raised"  // 严重度升高一档以上
	TransitionRecoveryStarted TransitionKind = "recovery_started" // → 恢复观察
	TransitionRecurred        TransitionKind = "recurred"         // 恢复观察 → 警告
	TransitionClosed          TransitionKind = "closed"           // 观察期满
	TransitionClosedStale     TransitionKind = "closed_stale"     // 失联关闭
	// TransitionConditionMatched 告警条件命中了已有进行中事件的对象：并进那起事件（不改状态、不另开、不另发通知）
	TransitionConditionMatched TransitionKind = "condition_matched"
	// TransitionSeverityCapped 严重度被封顶（风险已到更高一档，见 SubjectRisk.Severity）：只记一条时间线，不改状态、不发给订阅者；
	// 每起事件第一次封住时发一次
	TransitionSeverityCapped TransitionKind = "severity_capped"
	// TransitionExpectedOverdue 计划内的中断转成正常故障（原因在 Overdue）：状态不变，从这时起通知、调查、统计都按正常故障
	TransitionExpectedOverdue TransitionKind = "expected_overdue"
	// TransitionStillDown 因为读不到数据、不知道好没好而转成正常故障之后，数据回来、确认还坏着：状态不变，每起只发一次；
	// 不落库，只告诉订阅者（通知）
	TransitionStillDown TransitionKind = "still_down"
	// TransitionNewUsual 「持续变差」一直没回来，人认作了新的平时：就此关闭，不是恢复（谁认的、认的是哪几项在 NewUsual）
	TransitionNewUsual TransitionKind = "new_usual"
)

// IncidentTransition 一次事件变化，由引擎发给订阅者（AI 后台分析、通知）
type IncidentTransition struct {
	Kind            TransitionKind
	IncidentID      string
	ClusterID       string
	SubjectKey      string
	RootCause       string   // 根因实体（故障链的源头，由状态机定）
	Members         []string // 本轮有风险的成员实体键
	FromState       EntityState
	ToState         EntityState
	Severity        string // 峰值严重度
	RFinal          float64
	PeakRisk        float64
	Recurrence      int
	Occurrences24h  int // 近 24 小时内的发生次数（含本次）
	ReachedIncident bool
	// EpisodeStartedAt 这一轮异常开始的时刻（建事件或最近一次复发）；通知里的开始时间与持续时间按它算
	EpisodeStartedAt time.Time
	// NoticedAt 这一轮的风险从哪一刻起过线（StateMachineEntry.NoticedAt）；归组按它比先后。与 EpisodeStartedAt 相同、不知道时为零值
	NoticedAt time.Time `json:"-"`
	// WorsenedAt 坏到现在这个严重度的时刻（开立，或最近一次升高；可能比升级早）；不知道时为零值
	WorsenedAt time.Time
	// SubjectGone 这次进入恢复观察是因为主体的对象已被删除（不是风险回落）
	SubjectGone bool
	// ProbeOKAt 进入恢复观察：看探测连续失败的条件与自带检测开的事件，失败之后第一次打得开的那次探测（服务恢复按它）；
	// 其余为零
	ProbeOKAt time.Time
	// PreviousSeverity 这次变化把严重度升高了（严重度升档，或复发 / 升级时一起升的）：升高之前的那一档；没升高为空
	PreviousSeverity string
	// PreviousIncidentID 建事件（与紧接着的升级）：恢复后稳定够久又出问题、另开的这一起接在哪一起后面；其余为空
	PreviousIncidentID string
	// NextIncidentID 关闭：恢复后稳定够久又出问题，另开了这一起，旧的到此结束；其余为空
	NextIncidentID string
	// StableSeconds 与 NextIncidentID 一起：从恢复到新的一段开始稳定了多久
	StableSeconds int64
	// Condition 告警条件开立 / 推进的事件：哪条条件、现在的值（通知按它写，⛔ 不从文字里取）；状态机的变化为 nil
	Condition *ConditionTrigger
	// Detector 自带检测（从外面打不开、证书快到期）开立 / 推进的事件：哪一项、哪个域名、现在的值；其余为 nil
	Detector *DetectorTrigger
	// Problem 这一轮风险说明的是什么问题（与事件页的主证据同一个判断）；引擎发给订阅者前按主体风险补上，关闭类为 nil
	Problem *IncidentProblem
	// WeakOpening 建事件：开立时只有一个弱信号撑着（SubjectRisk.OnlyOneWeakSignal），开立时不自动调查；其余变化为 false
	WeakOpening bool
	// SeverityCap severity_capped：封在哪一档、风险本来该到哪一档、为什么、当时的副本数；其余变化为 nil
	SeverityCap *SeverityCap
	// ClearedAt 进入恢复观察：风险最后一次降到清除门槛以下、一直保持到这次变化的那一刻（对象删除的为开始不在的那一刻，
	// 告警条件为回到线内的那一刻）；其余为零
	ClearedAt time.Time
	// MemoryKill 主体里有容器内存撑满被终止：是哪一次（建事件、复发、升档、升级时由引擎补上）；没有为 nil
	MemoryKill *MemoryKill `json:",omitempty"`
	// Serving 主体是工作负载：这一刻要几个副本、能用的几个（建事件、复发、升档、升级时由引擎补上）；别的主体、没采到为 nil
	Serving *WorkloadReplicas `json:",omitempty"`
	// Behind 从外面打不开的入口：背后哪个工作负载一个能接请求的副本都没有（引擎补上）；没有这样的、看不出来为 nil
	Behind *EntryBehind `json:",omitempty"`
	// MemoryEnd 进入恢复观察：主体说过「内存快到上限」的，是怎么结束的（引擎补上）；别的为 nil
	MemoryEnd *MemoryEnd `json:",omitempty"`
	// Expected 这起事件现在是计划内的中断：不通知、不自动调查、不写复盘。建事件时由开的一方带上，之后的变化由引擎补上；不是（含转过的）为 nil
	Expected *ExpectedInterruption
	// Overdue expected_overdue：原来算哪一种计划内、为什么转；其余变化为 nil
	Overdue *ExpectedOverdueDetail
	// BlindFrom expected_overdue（读不到数据的那一种）：从什么时候起看不到它好没好；不知道、其余变化为零
	BlindFrom time.Time `json:",omitzero"`
	// NewUsual new_usual：谁认的、认的是哪几项；其余变化为 nil
	NewUsual *NewUsualDetail `json:",omitempty"`
	At       time.Time
}

// SeenFrom 归组比先后用的开始：风险过线的时刻，没有时用 EpisodeStartedAt
func (t IncidentTransition) SeenFrom() time.Time {
	if !t.NoticedAt.IsZero() {
		return t.NoticedAt
	}
	return t.EpisodeStartedAt
}

// AnomalyEndedAt 这一轮异常结束的时刻，与开始对称：开始扣回了建事件要持续的时间，结束也扣回清除保持期。
// 事件时长、出问题的各段、通知里的结束时刻都按它；不知道回落时刻时为 At
func (t IncidentTransition) AnomalyEndedAt() time.Time {
	if !t.ClearedAt.IsZero() && t.ClearedAt.Before(t.At) {
		return t.ClearedAt
	}
	return t.At
}

// 节点出事（SignalNodeDown）的原因码
const (
	NodeDownNotReady = "not_ready" // 不就绪（Ready 条件不是 True），没看到重启
	NodeDownRebooted = "rebooted"  // 重启过（开机编号 / 内核变了）
)

// NodeReboot 一台节点的一次重启（变更记录器按开机编号 / 内核版本比出来的，见 changes 模块）
type NodeReboot struct {
	ClusterID string
	Node      string
	// At 重启后回来的时刻：Ready 条件变成 True 的时刻；取不到时为发现的那一份快照的时刻
	At time.Time
	// KernelFrom / KernelTo 重启前后的内核版本；没变时两者相同，不知道时为空串
	KernelFrom, KernelTo string
}

// KernelChanged 这次重启换了内核
func (r NodeReboot) KernelChanged() bool {
	return r.KernelFrom != "" && r.KernelTo != "" && r.KernelFrom != r.KernelTo
}

// IncidentProblem 一个问题：证据信号类型（Signal*）+ 原因码（容器异常是 K8s 原因，工作负载不可用是百分比，Job 失败是失败原因；可为空）
type IncidentProblem struct {
	Signal string
	Reason string
	// Usual 比平时差的那几个数（持续变差）；别的问题为 nil
	Usual *WorseThanUsual `json:",omitempty"`
	// Rollout 卡住的那次发布；别的问题为 nil
	Rollout *StuckRollout `json:",omitempty"`
	// NoPods 要几个副本、却一个 Pod 都没有；别的问题为 nil
	NoPods *NoPods `json:",omitempty"`
	// Memory 快到上限的内存；别的问题为 nil
	Memory *MemoryFilling `json:",omitempty"`
	// Level 主证据现在的数与平时的数；写不出数、或已经写在上面几项里的为 nil
	Level *SignalLevel `json:",omitempty"`
	// LogServices 集群错误日志主要来自哪几个服务（条数从多到少，最多 3 个）；别的问题为 nil
	LogServices []string `json:",omitempty"`
	// OwnFault 它调用的服务早就坏着，它后来才自己坏的：归在那一处下面也单独说一声
	OwnFault bool `json:",omitempty"`
}

// DetectorTrigger 一项自带检测这一次的判断（通知与时间线用）
type DetectorTrigger struct {
	Key    string // model.DetectorKey：probe_unreachable / cert_expiring / machine_silent / machine_script_* / machine_container_stopped
	Target string // 域名、机器的名字，或机器上的一样东西（MachineItemName）
	// Value 这一次判断时的值：连续失败次数 / 证书剩余天数
	Value int
	// Reason 从外面打不开的：探测说得清是为什么时写上（现在只有证书过期，probe.ErrorCertExpired）；说不清为空
	Reason string `json:",omitempty"`
	// NotAfter 证书快到期的：什么时候到期；不知道为零
	NotAfter time.Time `json:",omitzero"`
	// Silent 机器没有声音了的：是哪几台；别的为 nil。Target 是领头的那一台，Value 是现在几台
	Silent *SilentMachines `json:",omitempty"`
	// Script 机器上的脚本失败了、没按时跑的：是哪一个、怎样了；别的为 nil
	Script *ScriptTrouble `json:",omitempty"`
	// Container 机器上的容器停了的：是哪一个；别的为 nil
	Container *ContainerTrouble `json:",omitempty"`
	// Disk 盘快满了的：是哪一块、还剩多少；别的为 nil
	Disk *DiskTrouble `json:",omitempty"`
	// Middleware 数据库、缓存出问题的：是哪一套、哪几样不对；别的为 nil。Target 是它的编号
	Middleware *MiddlewareTrouble `json:",omitempty"`
	// Hardware 盘或内存要坏了的：是哪一台、哪几样不对；别的为 nil。Target 是机器的名字
	Hardware *HardwareTrouble `json:",omitempty"`
}

// IncidentDetector 开立事件的自带检测（事件列表与详情的「来自」）
type IncidentDetector struct {
	Key    string `json:"key"`
	Target string `json:"target"`
}

// 告警条件过线的方向：高于线 / 低于线
const (
	ConditionOpAbove = "gt"
	ConditionOpBelow = "lt"
)

// ConditionTrigger 一条告警条件这一次的判断（通知与时间线用）
type ConditionTrigger struct {
	ID         string
	Name       string
	Metric     string
	Op         string // gt / lt
	Threshold  float64
	Unit       string
	Value      float64 // 这一次判断时的值（过线时是最过线的那个对象的值）
	ForSeconds int
	// Low、High 最近 Watched 这么久里它的数（同一轮看到几个对象的取最过线的）最低、最高到多少；看得还不够久时 Watched 为 0
	Low, High float64       `json:",omitempty"`
	Watched   time.Duration `json:",omitempty"`
}

// 「一直就在线的上下」：看够这么久，最高与最低差不到线的这么多
const (
	conditionWatchedLeast = 30 * time.Minute
	conditionSwing        = 0.2
)

// AroundTheLine 这一阵子的数一直在线的上下一点点：是线定在了平时的水平上
func (t *ConditionTrigger) AroundTheLine() bool {
	return t.Watched >= conditionWatchedLeast && t.Low <= t.Threshold && t.Threshold <= t.High && t.High > t.Low && t.High-t.Low <= conditionSwing*math.Abs(t.Threshold)
}
