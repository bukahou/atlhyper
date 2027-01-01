package alert

import (
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// SummaryCode 告警那一句说的是哪一种事
type SummaryCode string

const (
	SummaryEscalated      SummaryCode = "escalated"       // 出事了：Problem（可为空）、MemoryKill
	SummaryMemoryKill     SummaryCode = "memory_kill"     // 容器内存撑满被终止：MemoryKill
	SummaryOverdue        SummaryCode = "overdue"         // 计划内的中断转成正常故障：Overdue，与 Condition / Detector / Problem 之一
	SummaryStillDown      SummaryCode = "still_down"      // 说过「不知道好没好」之后数据回来、还坏着：Since、BlindFrom、BlindTo，与现在出了什么事（同 escalated、condition、detector）
	SummaryCondition      SummaryCode = "condition"       // 告警条件过线：Condition
	SummaryDetector       SummaryCode = "detector"        // 自带检测过线：Detector
	SummarySeverityRaised SummaryCode = "severity_raised" // 更重了：From、Severity，与现在出了什么事（同 escalated、condition、detector）
	SummaryRecurred       SummaryCode = "recurred"        // 又出现了：Count，与现在出了什么事
	SummaryFlapping       SummaryCode = "flapping"        // 反复了几次：Count，与现在出了什么事
	SummaryReoccurring    SummaryCode = "reoccurring"     // Count（这一轮第几次坏）、Round、Inner

	SummarySubjectGone      SummaryCode = "subject_gone"
	SummaryConditionCleared SummaryCode = "condition_cleared" // Condition
	SummaryDetectorCleared  SummaryCode = "detector_cleared"  // Detector
	SummaryRiskCleared      SummaryCode = "risk_cleared"
	SummaryMemoryQuiet      SummaryCode = "memory_quiet"
	SummaryNextOpened       SummaryCode = "next_opened"
	SummaryClosed           SummaryCode = "closed"
	SummaryClosedLost       SummaryCode = "closed_lost"
	SummaryMemoryEnd        SummaryCode = "memory_end" // 「内存快到上限」是怎么结束的：MemoryEnd
	SummaryNewUsual         SummaryCode = "new_usual"  // 人认作了新的平时：NewUsual、At（认的时刻）

	SummaryAgentOffline    SummaryCode = "agent_offline"
	SummaryAgentBack       SummaryCode = "agent_back"
	SummaryTelemetryNoData SummaryCode = "telemetry_no_data"
	SummaryTelemetryFailed SummaryCode = "telemetry_query_failed"
	SummaryTelemetryBack   SummaryCode = "telemetry_back"
	// 集群的时钟比主控慢 / 快 Count 秒
	SummaryClockBehind SummaryCode = "clock_behind"
	SummaryClockAhead  SummaryCode = "clock_ahead"
	// 一台节点的时钟比别的机器慢 / 快 Count 秒
	SummaryNodeClockBehind SummaryCode = "node_clock_behind"
	SummaryNodeClockAhead  SummaryCode = "node_clock_ahead"
	// 一台节点上的 Agent 断了 LastedSeconds 秒 / 回来了；NodeAgents 开头的是全部节点
	SummaryNodeAgentGone  SummaryCode = "node_agent_gone"
	SummaryNodeAgentBack  SummaryCode = "node_agent_back"
	SummaryNodeAgentsGone SummaryCode = "node_agents_gone"
	SummaryNodeAgentsBack SummaryCode = "node_agents_back"
	// SummaryTracesSampled 链路只剩平时的百分之 Count
	SummaryTracesSampled SummaryCode = "traces_sampled"
	// SummaryRequestsFewer 好几个服务的请求同一刻只剩平时的百分之 Count，没有入口可对：分不清是采样改了还是真的没人访问
	SummaryRequestsFewer SummaryCode = "requests_fewer"
	SummaryRequestsBack  SummaryCode = "requests_back"

	SummaryRaw SummaryCode = "raw" // 本来就是原文：Raw

	SummaryGroup          SummaryCode = "group" // 一组合成的那一条：Group、Count
	SummaryGroupRecovered SummaryCode = "group_recovered"
	SummaryGroupMoved     SummaryCode = "group_moved"
)

// SummaryFacts 告警那一句的内容：哪一种事与用到的值。句子在渲染时按后台写作语言写成（Text），
// 随告警落库：换了语言之后，还在持续的告警再提醒时按新的语言写
type SummaryFacts struct {
	Code       SummaryCode                  `json:"code"`
	Count      int                          `json:"count,omitempty"`
	Severity   Severity                     `json:"severity,omitempty"`
	From       Severity                     `json:"from,omitempty"` // 变重之前是哪一档；不知道为空
	At         time.Time                    `json:"at,omitzero"`    // 说「已经多久」时算到哪一刻
	Problem    *aiops.IncidentProblem       `json:"problem,omitempty"`
	MemoryKill *aiops.MemoryKill            `json:"memoryKill,omitempty"`
	Condition  *aiops.ConditionTrigger      `json:"condition,omitempty"`
	Detector   *aiops.DetectorTrigger       `json:"detector,omitempty"`
	Overdue    *aiops.ExpectedOverdueDetail `json:"overdue,omitempty"`
	Since      time.Time                    `json:"since,omitzero"`     // 从什么时候坏到现在
	BlindFrom  time.Time                    `json:"blindFrom,omitzero"` // 读不到数据的那一段；不知道从什么时候起的为零
	BlindTo    time.Time                    `json:"blindTo,omitzero"`
	NewUsual   *aiops.NewUsualDetail        `json:"newUsual,omitempty"`
	MemoryEnd  *aiops.MemoryEnd             `json:"memoryEnd,omitempty"`
	Group      *GroupFacts                  `json:"group,omitempty"`
	Raw        string                       `json:"raw,omitempty"`
	Inner      *SummaryFacts                `json:"inner,omitempty"`
	Round      *RoundFacts                  `json:"round,omitempty"`
	// Missed 监控数据又有了：断着的时候坏过又好了的几个，要紧的在前；比 Count 少时末尾写一共几个
	Missed []aiops.MissedTrouble `json:"missed,omitempty"`

	// Serving 主体是工作负载：说的那一刻要几个副本、能用的几个；ServingWas 变重之前告诉人时能用的几个（知道时）
	Serving    *aiops.WorkloadReplicas `json:"serving,omitempty"`
	ServingWas *int                    `json:"servingWas,omitempty"`
	// Behind 从外面打不开的入口：背后哪个工作负载一个能用的副本都没有
	Behind *aiops.EntryBehind `json:"behind,omitempty"`
	// LastedSeconds 恢复：一共坏了多久（告警的开始到结束，管道写上）；不知道为 0
	LastedSeconds int64 `json:"lastedSeconds,omitempty"`
	// Together 恢复：一起坏的另外几个也好了；Left 还没好的（主体键）
	Together int      `json:"together,omitempty"`
	Left     []string `json:"left,omitempty"`

	numbersAt time.Time // 里面的数是什么时候的；零值 = 就是 At 那一刻的（见 AsOf）
}

// RoundFacts 这一轮反复：第一次坏到现在多久，前几次平均坏多久
type RoundFacts struct {
	Seconds     int64 `json:"seconds"`
	EachSeconds int64 `json:"eachSeconds"`
}

// GroupFacts 一组合成的那一条：为什么归成一组，与前几个对象
type GroupFacts struct {
	Check    string `json:"check"`              // CoGroupCheck* / ProbeCheck*
	Platform bool   `json:"platform,omitempty"` // 节点组：节点出的是集群底层的事
	Node     string `json:"node,omitempty"`
	App      string `json:"app,omitempty"`
	Revision string `json:"revision,omitempty"`
	// Shared 一个原因弄坏一片的几种：共同的那一处；说不出为 nil
	Shared *aiops.SharedObject `json:"shared,omitempty"`
	// Recovered 其中几个已经好了、可以说还剩谁了；还不该说的为 0
	Recovered int `json:"recovered,omitempty"`
	// Parties 一个原因弄坏一片的几种：真的坏了的各处；Hosts 同一刻从外面打不开的网址（HostsBack 又打得开了的）；Alike 各处是同一类毛病；
	// Call 共同的数据库、外部地址现在怎样，说不出为 nil
	Parties   []GroupParty `json:"parties,omitempty"`
	Hosts     []string     `json:"hosts,omitempty"`
	HostsBack []string     `json:"hostsBack,omitempty"`
	Alike     bool         `json:"alike,omitempty"`
	Call      *GroupCall   `json:"call,omitempty"`
	Targets   []string     `json:"targets"` // 别的几种组：前几个对象（实体键或域名），比 Count 少时末尾写一共几个
}

// Say 写上这一句：内容与默认语言的原文一起改，两者说的始终是同一件事
func (a *Alert) Say(facts SummaryFacts) {
	a.SummaryFacts, a.Summary = &facts, facts.asOf(facts.At.UTC(), false).Text(wording.Of(wording.Default))
}

// SummaryText 这一句用一种语言写；没有结构化内容的（加这一项之前落库的、K8s 事件的原文）照原文
func (a *Alert) SummaryText(c *wording.Copy) string {
	if a.SummaryFacts == nil {
		return a.Summary
	}
	return a.SummaryFacts.Text(c)
}

// JSON 落库的写法；nil 为空串
func (f *SummaryFacts) JSON() string {
	if f == nil {
		return ""
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return ""
	}
	return string(raw)
}

// ParseSummaryFacts 读回落库的；空串、读不了的为 nil（那一句照原文写）
func ParseSummaryFacts(stored string) *SummaryFacts {
	if stored == "" {
		return nil
	}
	f := &SummaryFacts{}
	if json.Unmarshal([]byte(stored), f) != nil || f.Code == "" {
		return nil
	}
	return f
}
