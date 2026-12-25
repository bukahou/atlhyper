package alert

import (
	"encoding/json"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/wording"
)

// SummaryCode 告警那一句说的是哪一种事
type SummaryCode string

const (
	SummaryEscalated      SummaryCode = "escalated"       // 升级为事件：Problem（可为空）、PeakRisk、MemoryKill
	SummaryMemoryKill     SummaryCode = "memory_kill"     // 容器内存撑满被终止：MemoryKill
	SummaryOverdue        SummaryCode = "overdue"         // 计划内的中断转成正常故障：Overdue，与 Condition / Detector / Problem 之一
	SummaryCondition      SummaryCode = "condition"       // 告警条件过线：Condition
	SummaryDetector       SummaryCode = "detector"        // 自带检测过线：Detector
	SummarySeverityRaised SummaryCode = "severity_raised" // Severity、PeakRisk（按严重度换算的不写）
	SummaryRecurred       SummaryCode = "recurred"        // Count
	SummaryFlapping       SummaryCode = "flapping"        // Count
	SummaryReoccurring    SummaryCode = "reoccurring"     // Count、Inner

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
	// SummaryTracesSampled 链路只剩平时的百分之 Count
	SummaryTracesSampled SummaryCode = "traces_sampled"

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
	PeakRisk   *int                         `json:"peakRisk,omitempty"`
	At         time.Time                    `json:"at,omitzero"` // 说「已经多久」时算到哪一刻
	Problem    *aiops.IncidentProblem       `json:"problem,omitempty"`
	MemoryKill *aiops.MemoryKill            `json:"memoryKill,omitempty"`
	Condition  *aiops.ConditionTrigger      `json:"condition,omitempty"`
	Detector   *aiops.DetectorTrigger       `json:"detector,omitempty"`
	Overdue    *aiops.ExpectedOverdueDetail `json:"overdue,omitempty"`
	NewUsual   *aiops.NewUsualDetail        `json:"newUsual,omitempty"`
	MemoryEnd  *aiops.MemoryEnd             `json:"memoryEnd,omitempty"`
	Group      *GroupFacts                  `json:"group,omitempty"`
	Raw        string                       `json:"raw,omitempty"`
	Inner      *SummaryFacts                `json:"inner,omitempty"`

	numbersAt time.Time // 里面的数是什么时候的；零值 = 就是 At 那一刻的（见 AsOf）
}

// GroupFacts 一组合成的那一条：为什么归成一组，与前几个对象
type GroupFacts struct {
	Check    string   `json:"check"`              // CoGroupCheck* / ProbeCheck*
	Platform bool     `json:"platform,omitempty"` // 节点组：节点出的是集群底层的事
	Node     string   `json:"node,omitempty"`
	App      string   `json:"app,omitempty"`
	Revision string   `json:"revision,omitempty"`
	Targets  []string `json:"targets"` // 实体键或域名；比 Count 少时末尾写 …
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

// plainSummaries 没有参数的几句
var plainSummaries = map[SummaryCode]func(t *wording.SummaryCopy) string{
	SummarySubjectGone:     func(t *wording.SummaryCopy) string { return t.SubjectGone },
	SummaryRiskCleared:     func(t *wording.SummaryCopy) string { return t.RiskCleared },
	SummaryMemoryQuiet:     func(t *wording.SummaryCopy) string { return t.MemoryKillQuiet },
	SummaryNextOpened:      func(t *wording.SummaryCopy) string { return t.NextIncidentOpened },
	SummaryClosed:          func(t *wording.SummaryCopy) string { return t.ClosedQuietly },
	SummaryClosedLost:      func(t *wording.SummaryCopy) string { return t.ClosedLostContact },
	SummaryAgentOffline:    func(t *wording.SummaryCopy) string { return t.AgentOffline },
	SummaryAgentBack:       func(t *wording.SummaryCopy) string { return t.AgentBack },
	SummaryTelemetryNoData: func(t *wording.SummaryCopy) string { return t.TelemetryNoData },
	SummaryTelemetryFailed: func(t *wording.SummaryCopy) string { return t.TelemetryQueryFailed },
	SummaryTelemetryBack:   func(t *wording.SummaryCopy) string { return t.TelemetryBack },
	SummaryGroupRecovered:  func(t *wording.SummaryCopy) string { return t.GroupRecovered },
	SummaryGroupMoved:      func(t *wording.SummaryCopy) string { return t.GroupMoved },
}

// Text 写成一句
func (f *SummaryFacts) Text(c *wording.Copy) string {
	t := &c.Summary
	if plain, ok := plainSummaries[f.Code]; ok {
		return plain(t)
	}
	switch f.Code {
	case SummaryClockBehind:
		return wording.Fill(c.Clock.Behind, "m", f.Count/60, "s", f.Count%60)
	case SummaryClockAhead:
		return wording.Fill(c.Clock.Ahead, "m", f.Count/60, "s", f.Count%60)
	case SummaryTracesSampled:
		return wording.Fill(c.Clock.Sampled, "n", f.Count)
	case SummaryEscalated:
		return f.escalated(c)
	case SummaryMemoryKill:
		return f.MemoryKill.WordsIn(c)
	case SummaryOverdue:
		return f.overdue(c)
	case SummaryCondition:
		return conditionCrossed(c, f.Condition)
	case SummaryDetector:
		return detectorCrossed(c, f.Detector)
	case SummaryConditionCleared:
		return wording.Fill(t.ConditionCleared, "name", f.Condition.Name)
	case SummaryDetectorCleared:
		if certDetector(f.Detector) {
			return wording.Fill(t.CertRenewed, "host", f.Detector.Target)
		}
		return wording.Fill(t.ProbeOpensAgain, "host", f.Detector.Target)
	case SummarySeverityRaised:
		severity := c.Words.Severities[string(f.Severity)]
		if f.PeakRisk == nil {
			return wording.Fill(t.SeverityRaised, "severity", severity)
		}
		return wording.Fill(t.SeverityWithRisk, "severity", severity, "peak", *f.PeakRisk)
	case SummaryRecurred:
		return wording.Fill(t.Recurred, "n", f.Count)
	case SummaryFlapping:
		return wording.Fill(t.Flapping, "n", f.Count)
	case SummaryReoccurring:
		return wording.Fill(t.Reoccurring, "n", f.Count, "rest", f.Inner.Text(c))
	case SummaryMemoryEnd:
		return f.MemoryEnd.WordsIn(c)
	case SummaryNewUsual:
		return wording.Fill(t.NewUsual, "who", f.NewUsual.Actor, "at", f.At.UTC().Format(wording.ShortTime), "levels", aiops.LevelsIn(c, f.NewUsual.Items))
	case SummaryGroup:
		return f.group(c)
	case SummaryRaw:
		return f.Raw
	}
	return ""
}

// escalated 升级那一句：什么问题；比平时差的写现在多少、平时多少、已经多久，其余写峰值风险
func (f *SummaryFacts) escalated(c *wording.Copy) string {
	t, peak := &c.Summary, 0
	if f.PeakRisk != nil {
		peak = *f.PeakRisk
	}
	rest, p := wording.Fill(t.RiskStayedHigh, "peak", peak), f.Problem
	if p == nil {
		return rest
	}
	if p.Rollout != nil {
		return wording.Fill(t.RolloutProblem, "problem", aiops.ProblemLabelIn(c, p.Signal, ""), "rest", aiops.AsOfThen(c, p.Rollout.WordsIn(c, f.At), f.numbersAt))
	}
	if p.Usual != nil {
		rest = p.Usual.LastingWordsIn(c, f.At, f.numbersAt)
	}
	if p.NoPods != nil {
		rest = p.NoPods.WordsIn(c)
	}
	if p.Memory != nil {
		rest = p.Memory.WordsIn(c)
	}
	if f.MemoryKill != nil && p.Reason == aiops.ReasonOOMKilled {
		rest = f.MemoryKill.WordsIn(c)
	}
	return wording.Fill(t.Joined, "first", aiops.ProblemLabelIn(c, p.Signal, p.Reason), "rest", rest)
}

// overdue 计划内的中断转成正常故障的一句，后面接出了什么事
func (f *SummaryFacts) overdue(c *wording.Copy) string {
	text, what := aiops.ExpectedOverdueTextIn(c, *f.Overdue), ""
	switch {
	case f.Condition != nil:
		what = conditionCrossed(c, f.Condition)
	case f.Detector != nil:
		what = detectorCrossed(c, f.Detector)
	case f.Problem != nil:
		what = aiops.ProblemLabelIn(c, f.Problem.Signal, f.Problem.Reason)
	default:
		return text
	}
	return wording.Fill(c.Summary.OverdueThenWhat, "overdue", text, "what", what)
}

// group 一组合成的那一条的正文第一句
func (f *SummaryFacts) group(c *wording.Copy) string {
	t, g := &c.Summary, f.Group
	sentence := t.GroupSameTime
	switch {
	case g.Check == CoGroupCheckNode && g.Platform:
		sentence = t.GroupPlatform
	case g.Check == CoGroupCheckNode:
		sentence = t.GroupNode
	case g.Check == CoGroupCheckRelease:
		sentence = t.GroupRelease
	case g.Check == CoGroupCheckReplicas:
		sentence = t.GroupReplicas
	}
	return wording.Fill(sentence, "node", g.Node, "app", g.App, "revision", g.Revision, "targets", GroupTargetsText(c, g.Targets, f.Count), "n", f.Count)
}

// GroupTargetsText 一组里前几个对象：每个写成「类型 命名空间/名字」（域名原样）；没列完的末尾写 …
func GroupTargetsText(c *wording.Copy, targets []string, count int) string {
	names := make([]string, len(targets))
	for i, target := range targets {
		names[i] = aiops.DescribeEntityIn(c, target)
	}
	listed := strings.Join(names, ", ")
	if count > len(targets) {
		listed += " …"
	}
	return listed
}

func certDetector(d *aiops.DetectorTrigger) bool {
	return d.Key == ProbeCheckCertExpiring // 与 model.DetectorCertExpiring 同一个值
}

// detectorCrossed 自带检测过线的一句
func detectorCrossed(c *wording.Copy, d *aiops.DetectorTrigger) string {
	if certDetector(d) {
		return wording.Fill(c.Summary.CertExpiring, "host", d.Target, "n", d.Value)
	}
	return wording.Fill(c.Summary.ProbeFailing, "host", d.Target, "n", d.Value)
}

// conditionCrossed 告警条件过线的一句
func conditionCrossed(c *wording.Copy, cond *aiops.ConditionTrigger) string {
	t := &c.Summary
	line := t.ConditionAbove
	if cond.Op == aiops.ConditionOpBelow {
		line = t.ConditionBelow
	}
	text := wording.Fill(t.ConditionCrossed, "name", cond.Name, "value", c.ConditionValue(cond.Value, cond.Unit),
		"line", wording.Fill(line, "threshold", c.ConditionValue(cond.Threshold, cond.Unit)))
	if cond.ForSeconds > 0 {
		text += wording.Fill(t.ConditionFor, "n", cond.ForSeconds/60)
	}
	return text
}
