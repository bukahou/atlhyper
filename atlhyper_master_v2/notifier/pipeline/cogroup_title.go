// atlhyper_master_v2/notifier/pipeline/cogroup_title.go
// 一组合成的那一条写什么：哪一项检测（同一时刻一起触发的）、同一组副本先后出同样的事、节点、同一次发布，标题与正文第一句
package pipeline

import (
	"fmt"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

// coGroupCheckTitle 组那一条是哪一项检测、标题（发出去的消息用；送达记录按代码与参数写成各自语言）
func coGroupCheckTitle(member alert.Alert, count int, g *coGroupView) (string, string) {
	if g.node != "" && g.platform() {
		return alert.CoGroupCheckNode, fmt.Sprintf("节点 %s %s：%d 起事件归成一组", g.node, aiops.ProblemLabel(g.signal, g.reason), count)
	}
	if g.node != "" {
		return alert.CoGroupCheckNode, fmt.Sprintf("节点 %s 不就绪或重启：%d 起事件归成一组", g.node, count)
	}
	if g.release != nil {
		return alert.CoGroupCheckRelease, fmt.Sprintf("同一次发布的 %d 个服务出了问题（%s，提交 %s）", count, g.release.App, g.release.Revision)
	}
	if g.replicas {
		// 什么问题与单起事件的标题同一个说法（信号 + 原因码写成话）
		problem := aiops.ProblemLabel(member.Details[alert.DetailProblemSignal], member.Details[alert.DetailProblemReason])
		return alert.CoGroupCheckReplicas, fmt.Sprintf("%d 个 Pod 先后出同样的问题：%s", count, problem)
	}
	switch member.Details[alert.DetailProbeCheck] {
	case alert.ProbeCheckUnreachable:
		return alert.ProbeCheckUnreachable, fmt.Sprintf("%d 个入口同时从外面打不开", count)
	case alert.ProbeCheckCertExpiring:
		return alert.ProbeCheckCertExpiring, fmt.Sprintf("%d 个域名的证书同时快到期", count)
	}
	return alert.CoGroupCheckCondition, fmt.Sprintf("%d 个对象同时触发告警条件「%s」", count, member.Details[alert.DetailConditionName])
}

// platform 节点组的代表出的是不是集群底层的事
func (g *coGroupView) platform() bool { return aiops.IsPlatformSignal(g.signal) }

// coGroupSummary 组那一条的正文第一句
func coGroupSummary(listed string, count int, g *coGroupView) string {
	if g.node != "" && g.platform() {
		return fmt.Sprintf("节点 %s 出事时一起出的事件：%s（共 %d 个，含节点自己）；只自动调查节点那一起", g.node, listed, count)
	}
	if g.node != "" {
		return fmt.Sprintf("节点 %s 不就绪或重启时，对象在这台节点上的事件：%s（共 %d 个，含节点自己）；只自动调查节点那一起", g.node, listed, count)
	}
	if g.release != nil {
		return fmt.Sprintf("同一次发布（%s，提交 %s）之后先后出了问题：%s（共 %d 个）；只自动调查代表那一起", g.release.App, g.release.Revision, listed, count)
	}
	if g.replicas {
		return fmt.Sprintf("同一组副本先后出同样的事：%s（共 %d 个）；只自动调查代表那一起", listed, count)
	}
	return fmt.Sprintf("同一时刻：%s（共 %d 个）；只自动调查代表那一起", listed, count)
}
