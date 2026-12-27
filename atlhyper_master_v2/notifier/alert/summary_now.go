package alert

import (
	"cmp"
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/wording"
	"AtlHyper/model_v3/probe"
)

// now 出了什么事、现在怎样。隔了一阵子才说的，写明里面的数是什么时候的
func (f *SummaryFacts) now(c *wording.Copy) string {
	switch {
	case f.Condition != nil:
		return aiops.AsOfThen(c, conditionCrossed(c, f.Condition), f.numbersAt)
	case f.Detector != nil:
		return joined(c, f.detected(c), f.whyUnreachable(c), f.behind(c))
	case f.saysMemoryKill():
		if r := f.Serving; r != nil && r.Available < r.Desired { // 断着几个副本是那一刻的数
			return aiops.AsOfThen(c, f.MemoryKill.WordsIn(c, f.serving(c)), f.numbersAt)
		}
		return f.MemoryKill.WordsIn(c, "")
	case f.Problem == nil && f.Serving == nil:
		return c.Now.NoOwnSignal
	case f.Problem != nil && f.Problem.Memory != nil: // 再提醒时用的是现在的数
		return f.Problem.Memory.SoonIn(c, f.At)
	}
	return aiops.AsOfThen(c, f.problemNow(c), f.numbersAt)
}

// problemNow 检测看出来的问题：什么事（带数）；是哪个接口、哪几个服务；工作负载还接不接得了请求
func (f *SummaryFacts) problemNow(c *wording.Copy) string {
	p, n := f.Problem, &c.Now
	if p == nil {
		return f.serving(c)
	}
	switch {
	case p.Rollout != nil:
		return wording.Fill(c.Summary.RolloutProblem, "problem", aiops.ProblemLabelIn(c, p.Signal, ""), "rest", p.Rollout.WordsIn(c, f.At))
	case p.NoPods != nil:
		return wording.Fill(n.NoPods, "n", p.NoPods.Desired)
	case p.Usual != nil:
		what := p.Usual.BriefIn(c)
		if !f.At.IsZero() {
			what = wording.Fill(n.Lasting, "what", what, "span", aiops.SpanWordsIn(c, f.At.Sub(p.Usual.Since)))
		}
		return joined(c, what, cmp.Or(p.Usual.OperationIn(c), logServices(c, p.LogServices)))
	case p.Level != nil:
		return joined(c, p.Level.WordsIn(c), logServices(c, p.LogServices), f.serving(c))
	case p.Signal == aiops.SignalWorkloadUnavailable && f.Serving != nil:
		return f.serving(c)
	}
	return joined(c, brokenWords(c, p), f.serving(c))
}

// brokenWords 没有数可写的问题：什么坏了
func brokenWords(c *wording.Copy, p *aiops.IncidentProblem) string {
	n := &c.Now
	switch p.Signal {
	case aiops.SignalContainerCrash:
		if p.Reason != "" {
			return wording.Fill(n.ContainerIs, "reason", aiops.ReasonWordsIn(c, p.Signal, p.Reason))
		}
	case aiops.SignalRestarts:
		return n.Restarted
	case aiops.SignalK8sEvent:
		if words, ok := n.EventIs[p.Reason]; ok {
			return words
		}
	case aiops.SignalNodeDown:
		if words, ok := n.NodeIs[p.Reason]; ok {
			return words
		}
	}
	return aiops.ProblemLabelIn(c, p.Signal, p.Reason)
}

// briefProblem 恢复时括号里写的原来是什么问题：容器、节点写成一句，其余只写是哪一类
func briefProblem(c *wording.Copy, p *aiops.IncidentProblem) string {
	switch p.Signal {
	case aiops.SignalContainerCrash, aiops.SignalRestarts, aiops.SignalK8sEvent, aiops.SignalNodeDown:
		return brokenWords(c, p)
	}
	return aiops.ProblemLabelIn(c, p.Signal, "")
}

// serving 工作负载还接不接得了请求；不是工作负载、要 0 个副本的为空串
func (f *SummaryFacts) serving(c *wording.Copy) string {
	s, n := f.Serving, &c.Now
	if s == nil || s.Desired <= 0 {
		return ""
	}
	text := ""
	switch left := min(s.Available, s.Desired); {
	case left == 0 && s.Desired == 1:
		return n.ServingNoneOne
	case left == 0:
		text = wording.Fill(n.ServingNone, "n", s.Desired)
	case left < s.Desired:
		text = wording.Fill(n.ServingSome, "n", s.Desired, "down", s.Desired-left)
	default:
		return wording.Fill(n.ServingAll, "n", s.Desired)
	}
	if was := f.ServingWas; was != nil && *was > s.Available {
		text += wording.Fill(n.ServingWas, "left", *was)
	}
	return text
}

func logServices(c *wording.Copy, services []string) string {
	if len(services) == 0 {
		return ""
	}
	return wording.Fill(c.Now.LogServices, "services", strings.Join(services, c.Words.ListSeparator))
}

func (f *SummaryFacts) behind(c *wording.Copy) string {
	if f.Behind == nil {
		return ""
	}
	return wording.Fill(c.Now.Behind, "object", aiops.DescribeEntityIn(c, f.Behind.Subject))
}

// joined 几句接成一句，空的不要
func joined(c *wording.Copy, parts ...string) string {
	text := ""
	for _, part := range parts {
		switch {
		case part == "":
		case text == "":
			text = part
		default:
			text = wording.Fill(c.Summary.Joined, "first", text, "rest", part)
		}
	}
	return text
}

// whyUnreachable 探测说得清为什么打不开的：证书过期；说不清为空串
func (f *SummaryFacts) whyUnreachable(c *wording.Copy) string {
	if f.Detector.Reason != probe.ErrorCertExpired {
		return ""
	}
	return c.Summary.ProbeCertExpired
}

func certDetector(d *aiops.DetectorTrigger) bool {
	return d.Key == ProbeCheckCertExpiring // 与 model.DetectorCertExpiring 同一个值
}

// detected 自带检测过线的一句；隔了一阵子才说的不写连着几次（那是早先的数）
func (f *SummaryFacts) detected(c *wording.Copy) string {
	d := f.Detector
	switch {
	case certDetector(d):
		return wording.Fill(c.Summary.CertExpiring, "host", d.Target, "n", d.Value)
	case d.Value <= 0 || !f.numbersAt.IsZero():
		return wording.Fill(c.Titles.ProbeUnreachable, "host", d.Target)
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
