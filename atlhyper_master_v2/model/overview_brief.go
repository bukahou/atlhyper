// atlhyper_master_v2/model/overview_brief.go
// 总览简报（GET /api/v2/overview/brief）与生成它用的全站数据
package model

import "time"

// 简报的状态
const (
	BriefStateIncident = "incident" // 有进行中的事件
	BriefStateCalm     = "calm"
)

// 左上徽章说什么（与标题、色调同一个判断）
const (
	BriefPillIncident = "incident"  // 事件进行中
	BriefPillClearing = "clearing"  // 最早那起事件的风险已回落，正在确认（保持够了才进入恢复观察）
	BriefPillAllClear = "all_clear" // 没有事件，数据都读得到：没有出事
	BriefPillLearning = "learning"  // 没发现问题，但刚开始看这个集群，各项平时的水平还在学：不说一切正常
	BriefPillUnknown  = "unknown"   // 读不到事件或快照：不知道有没有出事
	BriefPillLost     = "lost"      // 集群失联：快照很久没有新的
	BriefPillBlind    = "blind"     // 监控数据断了：只看得到 K8s
)

// 简报里读不到的部分（OverviewBrief.Unavailable）：其余照出，这几部分标出来
const (
	BriefPartSignals        = "signals"         // 全站请求量、错误率、P95 与入口（快照）
	BriefPartIncidents      = "incidents"       // 事件汇总（有没有进行中的事件）
	BriefPartRisk           = "risk"            // 集群风险
	BriefPartIncidentDetail = "incident_detail" // 进行中那起事件的详情
	BriefPartInvestigation  = "investigation"   // 进行中那起事件的调查结论（只对有 ai.analyze 的人取）
	BriefPartSLO            = "slo"             // 入口达标情况（与 SLO 页同一份汇总）
	BriefPartFreshness      = "freshness"       // 各信号多久没有新数据
	BriefPartNodes          = "nodes"           // 各节点的用量
	BriefPartReleases       = "releases"        // 最近的发布
	BriefPartServices       = "services"        // 各服务的状态与发布之后有没有变差（与服务清单同一份）
)

// OverviewBrief 总览顶上的简报：状态、一句标题、几句正文、建议的问题、四个数。都按规则生成，后端只给代码和参数
type OverviewBrief struct {
	State string `json:"state"`
	// Pill 徽章说哪一种：见 BriefPill*
	Pill string `json:"pill"`
	// Since 有事件时 = 说的那一起开始的时刻；没有事件时为 null
	Since       *string  `json:"since"`
	GeneratedAt string   `json:"generatedAt"`
	Basis       []string `json:"basis"` // 这份简报依据了哪些信号：traces / metrics / logs / k8s_events
	Tone        Tone     `json:"tone"`
	Title       Phrase   `json:"title"`
	Body        []Phrase `json:"body"`
	// IncidentID 有事件时指向说的那一起，否则为 null
	IncidentID  *string  `json:"incidentId"`
	Suggestions []Phrase `json:"suggestions"`
	// Lead 说的那一起：出了什么事、为什么、怎么办；没有事件、读不到时为 null（标题用 Title）
	Lead *BriefLead `json:"lead"`
	// Others 同时还在进行的另外几起（归到源头下的不单列），更重的在前；OthersMore 没列出来的还有几起
	Others     []IncidentRow `json:"others"`
	OthersMore int           `json:"othersMore"`
	// Calm 平时那一块（四个数、曲线）；有事件时为 null
	Calm *BriefCalm `json:"calm"`
	// Unavailable 读不到的部分（见 BriefPart*），按读的先后；都读到为空数组
	Unavailable []string `json:"unavailable"`
}

// BriefLead 简报说的那一起
type BriefLead struct {
	Incident IncidentRow `json:"incident"`
	// Advice 怎么办：调查给的第一条建议；没有建议、没查完、看的人没有 ai.analyze 时为空串
	Advice string `json:"advice"`
	// EarlierAt 为什么那一句来自这一轮开始之前的调查时，是那次调查的时刻；否则为 null
	EarlierAt *string `json:"earlierAt"`
}

// OverviewSignals 简报用的全站数据（查询层从快照算出，不直接对外）
type OverviewSignals struct {
	// Minutes 最近 1 小时每分钟（以快照里最新的一分钟为止），下面三条序列与它一一对应
	Minutes []time.Time
	// RPS 全站请求量（各入口相加）；ErrorPct 全站错误率（按请求量加权，百分数，没有请求为 nil）；
	// P95Ms 全站 P95（Agent 把各入口的延迟桶相加后取的分位；旧版 Agent 或桶边界不一样时为 nil）
	RPS      []*float64
	ErrorPct []*float64
	P95Ms    []*float64
	// P95Estimated 有入口的耗时只分很少几档：P95 是估的，不拿它说变慢
	P95Estimated bool
	// Ingresses 各入口最近的请求量与 P95
	Ingresses []IngressNow
	// EntryHosts 入口的 service key → 对应的域名（对不上的不在里面）
	EntryHosts map[string]string
	Basis      []string
	// Services、Nodes 看着几个服务（同一个服务几个环境算一个）、几台节点
	Services, Nodes int
	// Failed、Requests 最近 slo.IngressRecentWindow 各入口失败的、一共的请求；没有入口数据时 Failed 为 nil
	Failed   *int64
	Requests int64
}

// IngressNow 一个入口最近的请求量与 P95
type IngressNow struct {
	Name  string
	RPS   float64
	P95Ms float64
}
