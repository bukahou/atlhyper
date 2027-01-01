package alert

import (
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// nodeNotReady 与 nodedown.ReasonNotReady 同一个值（那个包经 model 引用本包，这里引不了它；node_words_test.go 核对）
const nodeNotReady = "not_ready"

// leftListed 还没好的最多写几个
const leftListed = 3

// plainSummaries 没有参数的几句
var plainSummaries = map[SummaryCode]func(t *wording.SummaryCopy) string{
	SummarySubjectGone:     func(t *wording.SummaryCopy) string { return t.SubjectGone },
	SummaryMemoryQuiet:     func(t *wording.SummaryCopy) string { return t.MemoryKillQuiet },
	SummaryNextOpened:      func(t *wording.SummaryCopy) string { return t.NextIncidentOpened },
	SummaryClosed:          func(t *wording.SummaryCopy) string { return t.ClosedQuietly },
	SummaryClosedLost:      func(t *wording.SummaryCopy) string { return t.ClosedLostContact },
	SummaryAgentOffline:    func(t *wording.SummaryCopy) string { return t.AgentOffline },
	SummaryAgentBack:       func(t *wording.SummaryCopy) string { return t.AgentBack },
	SummaryTelemetryNoData: func(t *wording.SummaryCopy) string { return t.TelemetryNoData },
	SummaryTelemetryFailed: func(t *wording.SummaryCopy) string { return t.TelemetryQueryFailed },
	SummaryTelemetryBack:   func(t *wording.SummaryCopy) string { return t.TelemetryBack },
	SummaryGroupMoved:      func(t *wording.SummaryCopy) string { return t.GroupMoved },
}

// Text 写成一句。次序：出了什么事（带数）→ 还接不接得了请求 → 谁引起的；细节在 More
func (f *SummaryFacts) Text(c *wording.Copy) string {
	t := &c.Summary
	if !f.Since.IsZero() && f.At.After(f.Since) {
		switch span := c.Duration(f.At.Sub(f.Since)); f.Code {
		case SummaryTelemetryNoData:
			return wording.Fill(c.Timed.TelemetryNoDataFor, "span", span)
		case SummaryTelemetryFailed:
			return wording.Fill(c.Timed.TelemetryQueryFailedFor, "span", span)
		}
	}
	if plain, ok := plainSummaries[f.Code]; ok {
		return f.withMissed(c, plain(t))
	}
	switch f.Code {
	case SummaryClockBehind:
		return wording.Fill(c.Clock.Behind, "m", f.Count/60, "s", f.Count%60)
	case SummaryClockAhead:
		return wording.Fill(c.Clock.Ahead, "m", f.Count/60, "s", f.Count%60)
	case SummaryNodeClockBehind:
		return wording.Fill(c.Clock.NodeBehind, "m", f.Count/60, "s", f.Count%60)
	case SummaryNodeClockAhead:
		return wording.Fill(c.Clock.NodeAhead, "m", f.Count/60, "s", f.Count%60)
	case SummaryNodeAgentGone, SummaryNodeAgentBack, SummaryNodeAgentsGone, SummaryNodeAgentsBack:
		line := map[SummaryCode]string{SummaryNodeAgentGone: c.NodeAgent.Gone, SummaryNodeAgentBack: c.NodeAgent.Back, SummaryNodeAgentsGone: c.NodeAgent.AllGone, SummaryNodeAgentsBack: c.NodeAgent.AllBack}[f.Code]
		return wording.Fill(line, "time", c.Duration(time.Duration(f.LastedSeconds)*time.Second))
	case SummaryTracesSampled:
		return wording.Fill(c.Clock.Sampled, "n", f.Count)
	case SummaryRequestsFewer:
		return wording.Fill(c.Clock.Fewer, "n", f.Count)
	case SummaryRequestsBack:
		return wording.Fill(c.Clock.Back, "time", c.Duration(time.Duration(f.LastedSeconds)*time.Second))
	case SummaryEscalated, SummaryMemoryKill, SummaryCondition, SummaryDetector:
		return f.now(c)
	case SummaryOverdue:
		return f.overdue(c)
	case SummaryStillDown:
		return f.stillDown(c)
	case SummarySeverityRaised:
		return f.raised(c)
	case SummaryRecurred:
		return wording.Fill(t.Recurred, "what", f.now(c))
	case SummaryFlapping:
		return wording.Fill(t.Flapping, "n", f.Count, "what", f.now(c))
	case SummaryReoccurring:
		rest := f.Inner.Text(c)
		if f.Inner.Code == SummaryRecurred { // 前面已经说了反复，不再说一遍「又出现了」
			rest = f.Inner.now(c)
		}
		rest += aroundTheLine(c, f.Inner.Condition)
		if r := f.Round; r != nil && r.EachSeconds > 0 {
			span, each := c.Duration(time.Duration(r.Seconds)*time.Second), time.Duration(r.EachSeconds)*time.Second
			if each < time.Minute {
				return wording.Fill(c.Timed.ReoccurringBlinks, "span", span, "n", f.Count, "rest", rest)
			}
			return wording.Fill(c.Timed.ReoccurringIn, "span", span, "n", f.Count, "each", c.Duration(each), "rest", rest)
		}
		return wording.Fill(t.Reoccurring, "n", f.Count, "rest", rest)
	case SummaryRiskCleared:
		return f.lasted(c)
	case SummaryConditionCleared:
		return wording.Fill(t.ConditionCleared, "name", f.Condition.Name, "span", f.lasted(c))
	case SummaryDetectorCleared:
		if f.silentMachines() != nil {
			return wording.Fill(c.Machine.Back, "time", c.Duration(time.Duration(f.LastedSeconds)*time.Second))
		}
		if said := f.machineItemOver(c); said != "" {
			return said
		}
		if certDetector(f.Detector) {
			return wording.Fill(t.CertRenewed, "host", f.Detector.Target)
		}
		return wording.Fill(t.ProbeOpensAgain, "host", f.Detector.Target, "span", f.lasted(c))
	case SummaryGroupRecovered:
		if f.Group.oneCause() {
			return f.oneCauseOver(c)
		}
		if len(f.Left) > 0 { // 后面接着写还没好的，前面不说全都好了
			return wording.Fill(t.GroupRecoveredSome, "span", f.lasted(c))
		}
		return wording.Fill(t.GroupRecovered, "span", f.lasted(c))
	case SummaryMemoryEnd:
		return f.MemoryEnd.WordsIn(c)
	case SummaryNewUsual:
		return wording.Fill(t.NewUsual, "who", f.NewUsual.Actor, "at", f.At.UTC().Format(wording.ShortTime), "levels", aiops.LevelsIn(c, f.NewUsual.Items))
	case SummaryGroup:
		if f.Group.oneCause() {
			return f.oneCauseText(c, c.Duration(f.At.Sub(f.Since)))
		}
		return GroupTargetsText(c, f.Group.Targets, f.Count)
	case SummaryRaw:
		return f.Raw
	}
	return ""
}

// Recovers 这一句说的是不是「好了」：开头写「好了」，不再写严重度（认作新的平时、另开了一起、对象删掉了的不是）
func (f *SummaryFacts) Recovers() bool {
	if f == nil {
		return false
	}
	if f.Code == SummaryDetectorCleared && f.Detector.MachineItemOver() != "" {
		return false // 不再看它了，不是好了
	}
	switch f.Code {
	case SummaryRiskCleared, SummaryConditionCleared, SummaryDetectorCleared, SummaryGroupRecovered, SummaryAgentBack, SummaryTelemetryBack, SummaryRequestsBack, SummaryNodeAgentBack, SummaryNodeAgentsBack:
		return true
	case SummaryMemoryEnd:
		return f.MemoryEnd.Reason != aiops.MemoryNoData
	}
	return false
}

// StillBad 重复提醒的那一句：还没好、已经多久，再说是什么事
func (f *SummaryFacts) StillBad(c *wording.Copy, span string) string {
	said := f
	if f.Code == SummaryReoccurring && f.Inner != nil {
		said = f.Inner
	}
	if p := said.Problem; p != nil && p.Usual != nil { // 前面已经写了多久
		short := *said
		short.At, said = time.Time{}, &short
	}
	if f.SaysWho() { // 还剩谁、已经多久都写在里面了
		return f.oneCauseText(c, span)
	}
	if f.Code == SummaryGroup && f.Group.oneCause() { // 又提醒一次：不分哪几处是后来的
		whole, group := *f, *f.Group
		group.Parties = slices.Clone(group.Parties)
		for i := range group.Parties {
			group.Parties[i].Added = false
		}
		whole.Group, f = &group, &whole
	}
	if _, plain := plainSummaries[f.Code]; plain { // 集群一层的几件：说的就是现在怎样，断了多久写在里面
		return f.Text(c)
	}
	what := said.now(c)
	if f.Code == SummaryGroup || f.Code == SummaryRaw || f.Code == SummaryOverdue {
		what = f.Text(c)
	}
	return wording.Fill(c.Now.StillBad, "span", span, "what", what)
}

// More 第一句放不下的细节：先看哪里、涨得多快；没有为空串
func (f *SummaryFacts) More(c *wording.Copy) string {
	if f == nil || f.Recovers() {
		return ""
	}
	if f.Inner != nil {
		return f.Inner.More(c)
	}
	switch p := f.Problem; {
	case f.saysMemoryKill():
		return c.Now.MemoryLook
	case p == nil:
	case p.Memory != nil:
		return p.Memory.WordsIn(c)
	case p.NoPods != nil:
		return p.NoPods.WordsIn(c)
	case p.Signal == aiops.SignalNodeDown && p.Reason == nodeNotReady:
		return c.NodeAgent.WithNode // 那台的监控断了不另发
	}
	return ""
}

// UsualFrom 「平时」是怎么算出来的；不是和平时比的为空串
func (f *SummaryFacts) UsualFrom(c *wording.Copy) string {
	switch {
	case f == nil || f.Recovers():
		return ""
	case f.Inner != nil:
		return f.Inner.UsualFrom(c)
	case f.Problem == nil:
		return ""
	}
	return f.Problem.Usual.UsualIn(c)
}

// saysMemoryKill 出的事是不是容器内存撑满被终止（与事件页同一个判断）
func (f *SummaryFacts) saysMemoryKill() bool {
	return aiops.SaysMemoryKill(f.MemoryKill, f.Problem, f.Code == SummaryMemoryKill || f.Code == SummarySeverityRaised)
}

// raised 变重的那一句：现在怎样，与从哪一档变成哪一档
func (f *SummaryFacts) raised(c *wording.Copy) string {
	n, from, to := &c.Now, c.Words.Severities[string(f.From)], c.Words.Severities[string(f.Severity)]
	says := f.Condition != nil || f.Detector != nil || f.Problem != nil || f.Serving != nil || f.saysMemoryKill()
	switch {
	case says && from != "":
		return wording.Fill(n.Raised, "what", f.now(c), "from", from, "to", to)
	case says:
		return wording.Fill(n.RaisedTo, "what", f.now(c), "to", to)
	case from != "":
		return wording.Fill(n.RaisedOnly, "from", from, "to", to)
	}
	return wording.Fill(n.RaisedOnlyTo, "to", to)
}

// lasted 恢复：一共坏了多久，原来是什么问题
func (f *SummaryFacts) lasted(c *wording.Copy) string {
	span := c.Duration(time.Duration(f.LastedSeconds) * time.Second)
	text := wording.Fill(c.Now.Recovered, "span", span)
	if f.Code == SummaryRiskCleared && f.Problem != nil {
		text = wording.Fill(c.Now.RecoveredWhat, "span", span, "problem", briefProblem(c, f.Problem))
	}
	switch {
	case len(f.Left) > 0:
		switch {
		case f.Group == nil && f.Code != SummaryRiskCleared:
			return wording.Fill(c.Now.OthersLeft, "list", f.leftText(c), "rest", text)
		case f.Group == nil:
			return wording.Fill(c.Now.OnlyThisBack, "list", f.leftText(c), "rest", text)
		}
		return joined(c, text, wording.Fill(c.Now.StillLeft, "list", f.leftText(c)))
	case f.Together > 0 && f.Group.oneCause():
		return joined(c, text, wording.Fill(c.OneCause.Also, "n", f.Together))
	case f.Together > 0:
		return joined(c, text, wording.Fill(c.Now.TogetherToo, "n", f.Together))
	}
	return text
}

// leftText 还没好的几个；同一个应用的入口、服务、工作负载只写一个
func (f *SummaryFacts) leftText(c *wording.Copy) string {
	var each []string
	seen := map[string]bool{}
	for _, key := range f.Left {
		if app := aiops.AppKey(key); !seen[app] {
			seen[app], each = true, append(each, key)
		}
	}
	return GroupTargetsText(c, each[:min(len(each), leftListed)], len(each))
}

// overdue 计划内的中断转成正常故障：先说坏成什么样，再说原来为什么没报。到点了读不到数据的，写不知道
func (f *SummaryFacts) overdue(c *wording.Copy) string {
	why := aiops.ExpectedOverdueWhyIn(c, *f.Overdue)
	if f.Overdue.Reason == aiops.OverdueCannotTell {
		return wording.Fill(c.Now.Unknown, "overdue", why)
	}
	if f.Condition == nil && f.Detector == nil && f.Problem == nil && f.Serving == nil {
		return aiops.ExpectedOverdueText(*f.Overdue)
	}
	return wording.Fill(c.Summary.OverdueThenWhat, "what", f.now(c), "overdue", why)
}

// GroupTargetsText 一组里前几个对象：每个写成「类型 命名空间/名字」（域名原样）；没列完的写一共几个
func GroupTargetsText(c *wording.Copy, targets []string, count int) string {
	names := make([]string, len(targets))
	for i, target := range targets {
		names[i] = aiops.DescribeEntityIn(c, target)
	}
	listed := strings.Join(names, c.Words.ListSeparator)
	if count > len(targets) {
		return wording.Fill(c.OneCause.Listed, "list", listed, "n", count)
	}
	return listed
}
