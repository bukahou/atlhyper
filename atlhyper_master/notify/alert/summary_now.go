package alert

import (
	"cmp"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/model/probe"
)

// now 出了什么事、现在怎样。是哪一种、先说哪一样与页面同一个判断（aiops.WhatOf），这里只按那一种挑句子。
// 隔了一阵子才说的，写明里面的数是什么时候的
func (f *SummaryFacts) now(c *wording.Copy) string {
	what := aiops.WhatOf(f.happened())
	if what == nil {
		return c.Now.NoOwnSignal
	}
	switch what.Kind {
	case aiops.WhatNoOwnSignal:
		if f.Serving == nil {
			return c.Now.NoOwnSignal
		} // 要 0 个副本的工作负载：页面照样说它自己没有异常，通知这里什么都不说（见 serving）
	case aiops.WhatConditionLine:
		return aiops.AsOfThen(c, conditionCrossed(c, f.Condition), f.numbersAt)
	case aiops.WhatMachineSilent:
		return f.machinesQuiet(c, f.silentMachines())
	case aiops.WhatScriptFailed, aiops.WhatScriptLate:
		return f.scriptNow(c, f.Detector.ScriptOf())
	case aiops.WhatContainerStopped:
		return containerNow(c, f.Detector.ContainerOf())
	case aiops.WhatDiskFilling:
		return diskNow(c, f.Detector.DiskOf())
	case aiops.WhatHardwareFailing:
		return joined(c, f.Detector.HardwareOf().NotesIn(c)...)
	case aiops.WhatMiddlewareTrouble:
		return joined(c, f.Detector.MiddlewareOf().NotesIn(c)...)
	case aiops.WhatUnreachable, aiops.WhatCertExpiring:
		return joined(c, f.detected(c), f.whyUnreachable(c), f.behind(c))
	case aiops.WhatMemoryKilled:
		if r := f.Serving; r != nil && r.Available < r.Desired { // 断着几个副本是那一刻的数
			return aiops.AsOfThen(c, f.MemoryKill.WordsIn(c, f.serving(c)), f.numbersAt)
		}
		return f.MemoryKill.WordsIn(c, "")
	case aiops.WhatMemoryFilling: // 再提醒时用的是现在的数
		return f.Problem.Memory.SoonIn(c, f.At)
	}
	return aiops.AsOfThen(c, f.problemNow(c, what), f.numbersAt)
}

// happened 判断是哪一种要的几样
func (f *SummaryFacts) happened() *aiops.Happened {
	return &aiops.Happened{At: f.At, Problem: f.Problem, MemoryKill: f.MemoryKill, Condition: f.Condition, Detector: f.Detector,
		Serving: f.Serving, Behind: f.Behind, Raised: f.saysRaised()}
}

// problemNow 检测看出来的问题：什么事（带数）；是哪个接口、哪几个服务；工作负载还接不接得了请求
func (f *SummaryFacts) problemNow(c *wording.Copy, what *aiops.IncidentWhat) string {
	p, n := f.Problem, &c.Now
	switch {
	case p == nil || what.Kind == aiops.WhatUnavailable || what.Kind == aiops.WhatSignal && p.Signal == aiops.SignalWorkloadUnavailable && f.Serving != nil:
		return f.serving(c)
	case what.Kind == aiops.WhatRollout:
		return wording.Fill(c.Summary.RolloutProblem, "problem", aiops.ProblemLabelIn(c, p.Signal, ""), "rest", p.Rollout.WordsIn(c, f.At))
	case what.Kind == aiops.WhatNoPods:
		return wording.Fill(n.NoPods, "n", p.NoPods.Desired)
	case what.Kind == aiops.WhatNewVersion:
		return wording.Fill(n.NewVersionDown, "why", brokenWords(c, p))
	case what.Number != nil && p.Usual != nil:
		lasting := p.Usual.BriefIn(c)
		if !f.At.IsZero() {
			lasting = wording.Fill(n.Lasting, "what", lasting, "span", aiops.SpanWordsIn(c, f.At.Sub(p.Usual.Since)))
		}
		return joined(c, lasting, cmp.Or(p.Usual.OperationIn(c), logServices(c, p.LogServices)))
	case what.Number != nil:
		return joined(c, p.Level.WordsIn(c), logServices(c, p.LogServices), f.serving(c))
	}
	if p.Signal == aiops.SignalContainerCrash && p.Reason == aiops.ReasonPodTerminating && f.short() {
		return joined(c, n.PodDeleting, f.serving(c))
	}
	if s := f.Serving; s != nil && s.Desired > 0 && !f.short() && (p.Signal == aiops.SignalContainerCrash || p.Signal == aiops.SignalK8sEvent) && keepsCrashing[p.Reason] {
		return joined(c, brokenWords(c, p), n.ServingAgain)
	}
	return joined(c, brokenWords(c, p), f.serving(c))
}

// keepsCrashing 起来又倒的几种：这一刻副本都在，也只是刚又起来
var keepsCrashing = map[string]bool{"CrashLoopBackOff": true, "BackOff": true}

// short 要的副本还没齐
func (f *SummaryFacts) short() bool {
	return f.Serving != nil && f.Serving.Available < f.Serving.Desired
}

// brokenWords 没有数可写的问题：什么坏了
func brokenWords(c *wording.Copy, p *aiops.IncidentProblem) string {
	n := &c.Now
	switch p.Signal {
	case aiops.SignalContainerCrash:
		if p.Reason == aiops.ReasonPodTerminating { // 说的是 Pod，不是容器
			return n.PodDeleted
		}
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
	case s.Desired == 1:
		return n.ServingAllOne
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

func certDetector(d *aiops.DetectorTrigger) bool { return d.Key == aiops.DetectorCertExpiring }

// detected 自带检测过线的一句；隔了一阵子才说的不写连着几次（那是早先的数）
func (f *SummaryFacts) detected(c *wording.Copy) string {
	d := f.Detector
	switch {
	case certDetector(d) && !d.NotAfter.IsZero() && !d.NotAfter.After(f.At):
		return wording.Fill(c.Timed.CertGone, "host", d.Target, "at", d.NotAfter.Format(wording.ShortTime))
	case certDetector(d) && !d.NotAfter.IsZero() && d.NotAfter.Sub(f.At) < 24*time.Hour:
		return wording.Fill(c.Timed.CertToday, "host", d.Target, "at", d.NotAfter.Format(wording.ShortTime))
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

// aroundTheLine 反复过线、而这一阵子的数一直就在线的上下一点点：是线定得不合适，不是它坏了；说不出来的为空串
func aroundTheLine(c *wording.Copy, cond *aiops.ConditionTrigger) string {
	if cond == nil || !cond.AroundTheLine() {
		return ""
	}
	sentence := c.Timed.ConditionTooLow
	if cond.Op == aiops.ConditionOpBelow {
		sentence = c.Timed.ConditionTooHigh
	}
	return wording.Fill(sentence, "span", c.Duration(cond.Watched), "low", c.ConditionValue(cond.Low, cond.Unit), "high", c.ConditionValue(cond.High, cond.Unit))
}
