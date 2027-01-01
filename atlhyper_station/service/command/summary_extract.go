// summary_extract.go 列里要算一下才有的值：名字与年龄，节点状态与角色，Pod 状态与重启，端口，域名。

package command

import (
	"fmt"
	"strings"
)

// ============================================================
// 通用字段提取器
// ============================================================

func extractName(m map[string]interface{}) string {
	return nestedStr(m, "metadata", "name")
}

func extractNamespace(m map[string]interface{}) string {
	ns := nestedStr(m, "metadata", "namespace")
	if ns == "" {
		return "<none>"
	}
	return ns
}

func extractAge(m map[string]interface{}) string {
	ts := nestedStr(m, "metadata", "creationTimestamp")
	return formatAge(ts)
}

// ============================================================
// 资源专用提取器
// ============================================================

func getNodeStatus(m map[string]interface{}) string {
	conditions := nestedSlice(m, "status", "conditions")
	for _, c := range conditions {
		cm, ok := c.(map[string]interface{})
		if !ok {
			continue
		}
		if getStr(cm, "type") == "Ready" {
			if getStr(cm, "status") == "True" {
				return "Ready"
			}
			return "NotReady"
		}
	}
	return "Unknown"
}

func getNodeRoles(m map[string]interface{}) string {
	labels := nestedMap(m, "metadata", "labels")
	if labels == nil {
		return "<none>"
	}
	var roles []string
	for k := range labels {
		if strings.HasPrefix(k, "node-role.kubernetes.io/") {
			role := strings.TrimPrefix(k, "node-role.kubernetes.io/")
			if role != "" {
				roles = append(roles, role)
			}
		}
	}
	if len(roles) == 0 {
		return "<none>"
	}
	return strings.Join(roles, ",")
}

func getPodStatus(m map[string]interface{}) string {
	phase := nestedStr(m, "status", "phase")

	// 检查容器状态 (Waiting 的 reason 优先显示)
	containerStatuses := nestedSlice(m, "status", "containerStatuses")
	for _, cs := range containerStatuses {
		csm, ok := cs.(map[string]interface{})
		if !ok {
			continue
		}
		state, ok := csm["state"].(map[string]interface{})
		if !ok {
			continue
		}
		if waiting, ok := state["waiting"].(map[string]interface{}); ok {
			if reason := getStr(waiting, "reason"); reason != "" {
				return reason
			}
		}
		if terminated, ok := state["terminated"].(map[string]interface{}); ok {
			if reason := getStr(terminated, "reason"); reason != "" {
				return reason
			}
		}
	}

	return phase
}

func getPodRestarts(m map[string]interface{}) string {
	containerStatuses := nestedSlice(m, "status", "containerStatuses")
	total := 0
	for _, cs := range containerStatuses {
		csm, ok := cs.(map[string]interface{})
		if !ok {
			continue
		}
		if count, ok := csm["restartCount"].(float64); ok {
			total += int(count)
		}
	}
	return fmt.Sprintf("%d", total)
}

// getPodLastExit 所有容器中 finishedAt 最晚的 lastState.terminated，格式「原因(退出码) 时间」；无则 "-"
// finishedAt 为 RFC3339 字符串，同一格式下字典序即时间序
func getPodLastExit(m map[string]interface{}) string {
	var latestAt, latest string
	for _, cs := range nestedSlice(m, "status", "containerStatuses") {
		csm, ok := cs.(map[string]interface{})
		if !ok {
			continue
		}
		last, _ := csm["lastState"].(map[string]interface{})
		term, _ := last["terminated"].(map[string]interface{})
		if term == nil {
			continue
		}
		at := getStr(term, "finishedAt")
		if latest != "" && at <= latestAt {
			continue
		}
		reason := getStr(term, "reason")
		if reason == "" {
			reason = "Unknown"
		}
		code, _ := term["exitCode"].(float64)
		latestAt = at
		latest = fmt.Sprintf("%s(%d) %s", reason, int(code), at)
	}
	if latest == "" {
		return "-"
	}
	return latest
}

func getServicePorts(m map[string]interface{}) string {
	spec, ok := m["spec"].(map[string]interface{})
	if !ok {
		return "<none>"
	}
	ports, ok := spec["ports"].([]interface{})
	if !ok || len(ports) == 0 {
		return "<none>"
	}
	var parts []string
	for _, p := range ports {
		pm, ok := p.(map[string]interface{})
		if !ok {
			continue
		}
		port := int(getFloat(pm, "port"))
		protocol := getStr(pm, "protocol")
		if protocol == "" {
			protocol = "TCP"
		}
		nodePort := int(getFloat(pm, "nodePort"))
		if nodePort > 0 {
			parts = append(parts, fmt.Sprintf("%d:%d/%s", port, nodePort, protocol))
		} else {
			parts = append(parts, fmt.Sprintf("%d/%s", port, protocol))
		}
	}
	return strings.Join(parts, ",")
}

func getIngressHosts(m map[string]interface{}) string {
	spec, ok := m["spec"].(map[string]interface{})
	if !ok {
		return "<none>"
	}
	rules, ok := spec["rules"].([]interface{})
	if !ok {
		return "<none>"
	}
	var hosts []string
	for _, r := range rules {
		rm, ok := r.(map[string]interface{})
		if !ok {
			continue
		}
		if h := getStr(rm, "host"); h != "" {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		return "*"
	}
	return strings.Join(hosts, ",")
}
