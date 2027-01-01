package envcheck

import (
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// logs 日志：从容器的输出收来的（要写上收哪几个命名空间），与应用自己用 OpenTelemetry 发来的，有一样到了就不算缺
func (c *check) logs() {
	if c.cannotTell(model.EnvironmentLogs) {
		return
	}
	if c.env == nil || c.env.ContainerLogs == nil || c.env.ContainerLogs.Received == nil {
		if at := signalOf(c.Freshness, "logs").LastDataAt; at != "" {
			c.fine(model.EnvironmentLogs, say(model.EnvLogsIdle, "at", at))
			return
		}
		why := model.EnvLogsUnread
		if c.env == nil {
			why = model.EnvStationOld
		}
		c.unknown(model.EnvironmentLogs, say(why))
		return
	}
	src := c.env.ContainerLogs
	containers, apps := logSources(src.Received)
	switch at := signalOf(c.Freshness, "logs").LastDataAt; {
	case len(containers) > 0 && apps > 0:
		c.fine(model.EnvironmentLogs, say(model.EnvLogsBoth, "namespaces", firstFew(containers), "count", apps))
	case len(containers) > 0:
		c.fine(model.EnvironmentLogs, say(model.EnvLogsContainers, "namespaces", firstFew(containers)))
	case apps > 0:
		c.fine(model.EnvironmentLogs, say(model.EnvLogsApps, "count", apps))
	case len(src.Namespaces) == 0 && at != "":
		c.fine(model.EnvironmentLogs, say(model.EnvLogsIdle, "at", at))
	case len(src.Namespaces) == 0:
		c.todo(item(model.EnvironmentLogs, model.ToneWarn, say(model.EnvStateOff), say(model.EnvLogsOff),
			c.logsHow(), model.EnvLogsMissing))
	}
	c.logsNotArriving(src, containers)
	c.logsTwice(src.Received)
}

// logsHow 命令里先填上应用所在的命名空间
func (c *check) logsHow() *model.EnvironmentHow {
	list := c.appNamespaces()
	if len(list) == 0 {
		list = []string{"your-namespace"} // 说不出是哪几个：留一个要改的
	}
	how := c.setting("agent.containerLogs.namespaces", "'{"+strings.Join(list, ",")+"}'")
	how.Link = model.EnvironmentLinkContainerLogs
	return how
}

// logsNotArriving 写了要收、却没有收到的：命名空间写错了，或最近真的没有输出
func (c *check) logsNotArriving(src *cluster.ContainerLogSources, arrived []string) {
	var wrong, quiet []string
	for _, ns := range src.Namespaces {
		switch {
		case slices.Contains(arrived, ns):
		case !slices.ContainsFunc(c.Snapshot.Namespaces, func(n cluster.Namespace) bool { return n.Summary.Name == ns }):
			wrong = append(wrong, ns)
		default:
			quiet = append(quiet, ns)
		}
	}
	if len(wrong) > 0 {
		c.attention(item(model.EnvironmentLogs, model.ToneWarn, say(model.EnvStateLook), say(model.EnvLogsNoSuch, "namespaces", firstFew(wrong)),
			link(model.EnvironmentLinkContainerLogs), ""))
	}
	if len(quiet) > 0 && len(arrived) == 0 && len(wrong) == 0 { // 有写错的先说写错的
		c.attention(item(model.EnvironmentLogs, model.ToneUnknown, say(model.EnvStateMissing), say(model.EnvLogsQuiet, "namespaces", firstFew(quiet)),
			link(model.EnvironmentLinkContainerLogs), model.EnvLogsMissing))
	}
}

// logsTwice 应用自己用 OpenTelemetry 发，它的容器输出又在收：同样的日志存两遍，条数也翻倍
func (c *check) logsTwice(received []cluster.LogSource) {
	var twice []string
	for _, s := range received {
		if s.Doubled() {
			twice = append(twice, s.Namespace+"/"+s.Workload)
		}
	}
	if len(twice) == 0 {
		return
	}
	slices.Sort(twice)
	c.attention(item(model.EnvironmentLogsTwice, model.ToneWarn, say(model.EnvStateTwice),
		say(model.EnvLogsTwiceWhy, "workloads", firstFew(twice), "count", len(twice)), link(model.EnvironmentLinkContainerLogs), ""))
}

// logSources 从容器收到日志的命名空间（排好序），与自己发日志的工作负载有几个
func logSources(received []cluster.LogSource) (containers []string, apps int) {
	for _, s := range received {
		if s.Container > 0 && !slices.Contains(containers, s.Namespace) {
			containers = append(containers, s.Namespace)
		}
		if s.App > 0 {
			apps++
		}
	}
	slices.Sort(containers)
	return containers, apps
}
