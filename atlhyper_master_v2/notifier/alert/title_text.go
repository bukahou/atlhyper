package alert

import (
	"cmp"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// TitleText 告警的标题用一种语言写，内容与送达记录的标题（TitlePhraseOf）相同；
// 认不出来源的、以及加这些字段之前落库的旧告警照原文
func (a *Alert) TitleText(c *wording.Copy) string {
	code, p := TitlePhraseOf(*a)
	t := &c.Titles
	object := aiops.DescribeEntityIn(c, a.Label(LabelSubject))
	problem := func() string { return aiops.ProblemLabelIn(c, p["signal"], p["cause"]) }
	switch code {
	case TitleIncidentRisk:
		if object == "" {
			return a.Title
		}
		return wording.Fill(t.Risk, "object", object)
	case TitleIncidentProblem:
		return wording.Fill(t.Problem, "object", object, "problem", problem())
	case TitleIncidentCondition:
		return wording.Fill(t.Condition, "object", object, "condition", p["condition"])
	case TitleAgentOffline:
		return t.AgentOffline
	case TitleTelemetryGap:
		return t.TelemetryGap
	case TitleClockOff:
		return c.Clock.Title
	case TitleNodeClockOff:
		return wording.Fill(c.Clock.NodeTitle, "object", object)
	case TitleNodeAgentGone:
		return wording.Fill(c.NodeAgent.Title, "object", object)
	case TitleNodeAgentsGone:
		return c.NodeAgent.AllTitle
	case TitleTracesSampled:
		return c.Clock.SampledTitle
	case TitleRequestsFewer:
		return c.Clock.FewerTitle
	case TitleProbeUnreachable:
		return wording.Fill(t.ProbeUnreachable, "host", p["host"])
	case TitleCertExpiring:
		return wording.Fill(t.CertExpiring, "host", p["host"])
	case TitleMachineSilent:
		switch {
		case p["all"] != "":
			return c.Machine.TitleAll
		case p["count"] != "":
			return wording.Fill(c.Machine.TitleSome, "name", p["name"], "n", p["count"])
		}
		return wording.Fill(c.Machine.Title, "name", p["name"])
	case TitleScriptFailed:
		if p["exitCode"] != "" {
			return wording.Fill(c.Script.FailedCode, "machine", p["machine"], "script", p["script"], "code", p["exitCode"])
		}
		return wording.Fill(c.Script.Failed, "machine", p["machine"], "script", p["script"])
	case TitleScriptLate:
		return wording.Fill(c.Script.Late, "machine", p["machine"], "script", p["script"])
	case TitleContainerStopped:
		return wording.Fill(c.MachineContainer.Stopped, "machine", p["machine"], "container", p["container"])
	case TitleDiskFilling:
		return wording.Fill(c.Disk.Filling, "host", p["host"], "mount", p["mount"])
	case TitleHardwareFailing:
		return c.Hardware.Title(p["host"], p["part"], p["name"], p["health"])
	case TitleMiddlewareTrouble:
		return c.Middleware.Title(p["system"], p["problem"])
	case TitleCoGroupProbeUnreachable:
		return wording.Fill(t.GroupUnreachable, "n", p["count"])
	case TitleCoGroupCertExpiring:
		return wording.Fill(t.GroupCert, "n", p["count"])
	case TitleCoGroupCondition:
		return wording.Fill(t.GroupCondition, "n", p["count"], "condition", p["condition"])
	case TitleCoGroupReplicas:
		return wording.Fill(t.GroupReplicas, "n", p["count"], "problem", problem())
	case TitleCoGroupNode:
		return wording.Fill(t.GroupNode, "node", p["node"], "problem", c.Now.NodeDown, "n", p["count"])
	case TitleCoGroupPlatform:
		return wording.Fill(t.GroupPlatform, "node", p["node"], "problem", problem(), "n", p["count"])
	case TitleCoGroupRelease:
		return wording.Fill(t.GroupRelease, "n", p["count"], "app", p["app"], "revision", p["revision"])
	case TitleCoGroupTogether:
		return wording.Fill(c.OneCause.TitleTogether, "n", p["count"])
	case TitleCoGroupEntry:
		return wording.Fill(c.OneCause.TitleEntry, "object", aiops.DescribeEntityIn(c, sharedKey(p["type"], p["target"])), "n", p["count"])
	case TitleCoGroupDependency:
		sentence := map[string]string{CoGroupHowFailing: c.OneCause.TitleFailing, CoGroupHowSlow: c.OneCause.TitleSlow}[p["how"]]
		return wording.Fill(cmp.Or(sentence, c.OneCause.TitleDependency), "object", aiops.DescribeEntityIn(c, aiops.EntityKey("", p["shared"], p["sharedName"])), "n", p["count"])
	}
	return a.Title // K8s 事件：类型、名字、原因本来就是原文
}

// sharedKey 类型与「命名空间/名字」→ 实体键
func sharedKey(kind, target string) string {
	namespace, name, _ := strings.Cut(target, "/")
	return aiops.EntityKey(namespace, kind, name)
}

// Named 标题按这条告警的字段写上（默认语言的原文）
func (a Alert) Named() Alert {
	a.Title = a.TitleText(wording.Of(wording.Default))
	return a
}
