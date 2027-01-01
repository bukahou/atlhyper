// 交报告时改动的对象与容器对照集群最新快照（由方案模块核对，与建方案、执行看的是同一份快照）：
// 名字合法但集群里没有时退回，说明里写清交上来的值与集群里实际有的（容器名、同类的对象名），让模型改一次就能交上；
// 回到上一次的镜像定不出镜像（不是第一个容器、名下没有别的镜像）时也退回，不等到建方案时才跳过；
// 核对不了（没有快照、这一类这一轮没采到、快照读不到）时放行并记日志
package report

import (
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
)

// log 与事件调查（investigation）的日志记在同一个模块名下
var log = logger.Module("AIOps-Enricher")

// TargetChecker 改动的对象与容器在不在集群里（actions.Planner 满足）
type TargetChecker interface {
	CheckTarget(clusterID string, c model.PlanChange) (model.ChangeTargetCheck, error)
}

// maxListedNames 退回说明里最多列几个名字（多出的写「等 N 个」）
const maxListedNames = 20

// targetCheckUnreadable 日志里「快照读不到、没核对」的原因
const targetCheckUnreadable = "snapshot_unreadable"

// reportTargets 这一次分析交报告时的核对；checker 为 nil = 方案模块没接上（不建方案），不核对
type reportTargets struct {
	incidentID string
	checker    TargetChecker
	toolNames  []string // 正文里不许出现的工具名（来自注册表，含交报告工具自己）
	code       ReportCode
}

// withTargetIssues 在一条改动格式上不合格的各处（issues，prefix 是这条改动在报告里的位置）之外，补上对象或容器不在集群里的那一处。
// 对象或改动类型的写法已经不合格时不核对（先改写法）；容器的写法不合格时不再说「没有这个容器」，只在那一处补上对象实际有的容器
func (t reportTargets) withTargetIssues(clusterID, prefix string, c *model.PlanChange, issues []toolkit.ParamIssue) []toolkit.ParamIssue {
	if t.checker == nil {
		return issues
	}
	containerAt := -1
	for i, is := range issues {
		switch {
		case is.Field == prefix+".kind" || strings.HasPrefix(is.Field, prefix+".target"):
			return issues
		case is.Field == prefix+".container":
			containerAt = i
		}
	}
	check, err := t.checker.CheckTarget(clusterID, *c)
	if err != nil {
		log.Warn("交报告时没核对改动的对象与容器", "incident", t.incidentID, "field", prefix, "target", c.EntityKey(), "reason", targetCheckUnreadable, "err", err)
		return issues
	}
	if check.Skipped != "" {
		log.Info("交报告时没核对改动的对象与容器", "incident", t.incidentID, "field", prefix, "target", c.EntityKey(), "reason", check.Skipped)
		return issues
	}
	object := fmt.Sprintf("%s %s/%s", c.Target.Kind, c.Target.Namespace, c.Target.Name)
	switch {
	case check.TargetMissing:
		return append(issues, toolkit.ParamIssue{Field: prefix + ".target", Category: toolkit.IssueInvalidValue, Section: SectionChange,
			Value: toolkit.ClipValue(object), Detail: describeTargetMissing(c.Target, check)})
	case check.OwnWorkload:
		return append(issues, toolkit.ParamIssue{Field: prefix + ".kind", Category: toolkit.IssueInvalidValue, Section: SectionChange,
			Value: c.Kind, Detail: fmt.Sprintf(
				"%s 是 AtlHyper 自己的工作负载：换镜像、回到上一次的镜像、改副本数都不能经 AtlHyper 做；不写 change，在建议里写去部署清单里改什么。重启与改资源可以写",
				object)})
	case containerAt >= 0 && c.ChangesContainer() && len(check.Containers) > 0:
		issues[containerAt].Detail += fmt.Sprintf("；%s 的容器是：%s", object, listNames(check.Containers))
	case check.ContainerIsSidecar:
		return append(issues, toolkit.ParamIssue{Field: prefix + ".container", Category: toolkit.IssueInvalidValue, Section: SectionChange,
			Value: toolkit.ClipValue(c.Container), Detail: fmt.Sprintf("%s 是 sidecar（写在初始化容器里），还不能在这里改；%s 能改的容器是：%s。要改 sidecar 时不写 change，在 command 里写怎么改",
				toolkit.ClipValue(c.Container), object, listNames(check.Containers))})
	case check.ContainerMissing:
		return append(issues, toolkit.ParamIssue{Field: prefix + ".container", Category: toolkit.IssueInvalidValue, Section: SectionChange,
			Value: toolkit.ClipValue(c.Container), Detail: describeContainerMissing(object, c.Container, check.Containers)})
	case check.Rollback == model.TargetRollbackNotFirst && len(check.Containers) > 0:
		return append(issues, toolkit.ParamIssue{Field: prefix + ".container", Category: toolkit.IssueInvalidValue, Section: SectionChange,
			Value: toolkit.ClipValue(c.Container), Detail: fmt.Sprintf(
				"写成 %q：回到上一次的镜像只能回滚第一个容器（版本历史里只记了它的镜像），%s 的第一个容器是 %s；别的容器回不到上一次的镜像，换别的改动或不写 change",
				toolkit.ClipValue(c.Container), object, check.Containers[0])})
	case check.Rollback == model.TargetRollbackNoHistory:
		return append(issues, toolkit.ParamIssue{Field: prefix + ".kind", Category: toolkit.IssueInvalidValue, Section: SectionChange,
			Value: c.Kind, Detail: fmt.Sprintf(
				"%s 名下的 ReplicaSet 里没有别的镜像（现在是 %s），回不到上一次的镜像；换别的改动或不写 change",
				object, toolkit.ClipValue(check.CurrentImage))})
	}
	return issues
}

// describeTargetMissing 对象不在集群里：同一命名空间里有同名的别的类型时指出来，否则列出这一类的对象名
func describeTargetMissing(t model.PlanTarget, check model.ChangeTargetCheck) string {
	msg := fmt.Sprintf("写成 %s %s/%s，集群里没有这个对象", t.Kind, t.Namespace, t.Name)
	switch {
	case len(check.SameNameKinds) > 0:
		return msg + fmt.Sprintf("；%s 里有同名的 %s：target.kind 照实写", t.Namespace, strings.Join(check.SameNameKinds, "、"))
	case len(check.Siblings) > 0:
		return msg + fmt.Sprintf("；%s 里的 %s 有：%s（名字照抄其中之一）", t.Namespace, t.Kind, listNames(check.Siblings))
	}
	return msg + fmt.Sprintf("；%s 里没有 %s：命名空间或对象类型写错了", t.Namespace, t.Kind)
}

// describeContainerMissing 容器不是这个对象的容器：列出它实际有的容器
func describeContainerMissing(object, container string, containers []string) string {
	msg := fmt.Sprintf("写成 %q，%s 里没有这个容器", toolkit.ClipValue(container), object)
	if len(containers) == 0 {
		return msg + "；它的 Pod 模板里没有容器"
	}
	return msg + fmt.Sprintf("；它的容器是：%s（照抄其中之一）", listNames(containers))
}

// listNames 名字用顿号连起来，最多 maxListedNames 个
func listNames(names []string) string {
	if len(names) <= maxListedNames {
		return strings.Join(names, "、")
	}
	return strings.Join(names[:maxListedNames], "、") + fmt.Sprintf(" 等 %d 个", len(names))
}
