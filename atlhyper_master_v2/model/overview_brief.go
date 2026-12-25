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
	BriefPillAllClear = "all_clear" // 没有事件，也没有异常信号、入口都达标：一切正常
	BriefPillWatch    = "watch"     // 没有事件，但有异常信号或有入口没达标
	BriefPillLearning = "learning"  // 没发现问题，但刚开始看这个集群，各项平时的水平还在学：不说一切正常
	BriefPillUnknown  = "unknown"   // 读不到事件汇总：不知道有没有事件
)

// 简报里读不到的部分（OverviewBrief.Unavailable）：其余照出，这几部分标出来
const (
	BriefPartSignals        = "signals"         // 全站请求量、错误率、P95 与入口（快照）
	BriefPartIncidents      = "incidents"       // 事件汇总（有没有进行中的事件）
	BriefPartRisk           = "risk"            // 集群风险
	BriefPartIncidentDetail = "incident_detail" // 进行中那起事件的详情
	BriefPartInvestigation  = "investigation"   // 进行中那起事件的调查结论（只对有 ai.analyze 的人取）
	BriefPartSLO            = "slo"             // 入口达标情况（与 SLO 页同一份汇总）
)

// OverviewBrief 总览顶上的简报：状态、一句标题、几句正文、建议的问题、四个数。都按规则生成，后端只给代码和参数
type OverviewBrief struct {
	State string `json:"state"`
	// Pill 徽章说哪一种：incident / all_clear / watch
	Pill string `json:"pill"`
	// Since 有事件时 = 说的那一起开始的时刻；平静时 = 上一起事件异常结束的时刻（含恢复观察中的；14 天内没有为 null）
	Since       *string  `json:"since"`
	GeneratedAt string   `json:"generatedAt"`
	Basis       []string `json:"basis"` // 这份简报依据了哪些信号：traces / metrics / logs / k8s_events
	Tone        Tone     `json:"tone"`
	Title       Phrase   `json:"title"`
	Body        []Phrase `json:"body"`
	// Anomalies 标题说「有几个对象有异常信号」时是哪几个；其余时候没有
	Anomalies *BriefAnomalies `json:"anomalies,omitempty"`
	// IncidentID 有事件时指向说的那一起，否则为 null
	IncidentID  *string  `json:"incidentId"`
	Suggestions []Phrase `json:"suggestions"`
	// Lead 说的那一起：出了什么事、为什么、怎么办；没有事件、读不到时为 null（标题用 Title）
	Lead *BriefLead `json:"lead"`
	// Others 同时还在进行的另外几起（归到源头下的不单列），更重的在前；OthersMore 没列出来的还有几起
	Others     []IncidentRow `json:"others"`
	OthersMore int           `json:"othersMore"`
	// Minutes 四个数的曲线共用的时间轴：最近 1 小时每分钟（UTC 的 RFC 3339），各曲线与它一一对应
	Minutes []string   `json:"minutes"`
	KPIs    []BriefKPI `json:"kpis"`
	// Window 曲线（四个数的迷你曲线、主图）覆盖的时间；四个数本身各按什么时间算见 BriefKPI.ValueWindow
	Window DataWindow `json:"window"`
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

// BriefAnomalies 有异常信号、还没到开事件的对象：点名风险最高的几个，其余给个数
type BriefAnomalies struct {
	Items []BriefEntity `json:"items"`
	More  int           `json:"more"`
}

// BriefEntity 简报里点得过去的对象
type BriefEntity struct {
	Type      string `json:"type"` // service / pod / node / ingress …
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Host      string `json:"host,omitempty"` // 入口对应的域名；对不上时没有
}

// BriefKPI 四个数之一：请求量 / 错误率 / P95 延迟 / 风险分
type BriefKPI struct {
	Key string `json:"key"` // rps / error_rate / p95 / risk
	// Value 曲线最后一个有数的点；没有数据为 null。入口的三个数每个点都是 Agent 按最近 slo.IngressRecentWindow 算的，风险分是当时的分
	Value *float64 `json:"value"`
	// ValueWindow 这个数按什么时间算：入口的三个数是最近 slo.IngressRecentWindow（到最后一分钟的末尾），风险分是现在的读数（0 分钟）
	ValueWindow DataWindow `json:"valueWindow"`
	Unit        string     `json:"unit"` // rps / percent / ms / score
	Tone        Tone       `json:"tone"`
	// Note 数下面那句（平稳 / 升高 / 被谁拉高……）
	Note Phrase `json:"note"`
	// Series 与 OverviewBrief.Minutes 一一对应，缺的为 null
	Series []*float64 `json:"series"`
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
	// Ingresses 各入口最近的请求量与 P95
	Ingresses []IngressNow
	// EntryHosts 入口的 service key → 对应的域名（对不上的不在里面）
	EntryHosts map[string]string
	// Tightest 内存用得最多的节点；没有节点指标为 nil
	Tightest *NodeUsage
	Basis    []string
}

// IngressNow 一个入口最近的请求量与 P95
type IngressNow struct {
	Name  string
	RPS   float64
	P95Ms float64
}

// NodeUsage 一个节点的内存使用率
type NodeUsage struct {
	Name   string
	MemPct float64
}
