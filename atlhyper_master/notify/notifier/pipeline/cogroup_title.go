// atlhyper_master_v2/notifier/pipeline/cogroup_title.go
// 一组合成的那一条说什么：哪一项检测（同一时刻一起触发的）、同一组副本先后出同样的事、节点、同一次发布
package pipeline

import (
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// coGroupCheck 组那一条是哪一种（标题与正文第一句按它写）
func coGroupCheck(member alert.Alert, g *coGroupView) string {
	switch {
	case g.oneCause != "":
		return oneCauseCheck[g.oneCause]
	case g.node != "":
		return alert.CoGroupCheckNode
	case g.release != nil:
		return alert.CoGroupCheckRelease
	case g.replicas:
		return alert.CoGroupCheckReplicas
	}
	switch check := member.Details[alert.DetailProbeCheck]; check {
	case alert.ProbeCheckUnreachable, alert.ProbeCheckCertExpiring:
		return check
	}
	return alert.CoGroupCheckCondition
}

// platform 节点组的代表出的是不是集群底层的事
func (g *coGroupView) platform() bool { return aiops.IsPlatformSignal(g.signal) }

// coGroupFacts 组那一条的正文第一句
func coGroupFacts(check string, targets []string, count int, g *coGroupView) alert.SummaryFacts {
	facts := alert.GroupFacts{Check: check, Platform: g.platform(), Node: g.node, Targets: targets}
	facts.Shared = g.shared
	if g.release != nil {
		facts.App, facts.Revision = g.release.App, g.release.Revision
	}
	if g.oneCause != "" {
		g.parties.facts(&facts)
		facts.Targets, facts.Call, count = nil, g.call, g.parties.size()
	}
	return alert.SummaryFacts{Code: alert.SummaryGroup, Count: count, Group: &facts}
}
