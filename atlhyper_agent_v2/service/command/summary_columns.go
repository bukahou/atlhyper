// summary_columns.go 节点、网络、存储、配置、事件这几类资源的列，与没有专门定义的资源用的通用列。

package command

import "fmt"

// ============================================================
// 各资源类型的列定义
// ============================================================

func nodeColumns() []column {
	return []column{
		{"NAME", extractName},
		{"STATUS", func(m map[string]interface{}) string {
			return getNodeStatus(m)
		}},
		{"ROLES", func(m map[string]interface{}) string {
			return getNodeRoles(m)
		}},
		{"VERSION", func(m map[string]interface{}) string {
			return nestedStr(m, "status", "nodeInfo", "kubeletVersion")
		}},
		{"AGE", extractAge},
	}
}

func serviceColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"TYPE", func(m map[string]interface{}) string {
			return nestedStr(m, "spec", "type")
		}},
		{"CLUSTER-IP", func(m map[string]interface{}) string {
			return nestedStr(m, "spec", "clusterIP")
		}},
		{"PORTS", func(m map[string]interface{}) string {
			return getServicePorts(m)
		}},
		{"AGE", extractAge},
	}
}

func ingressColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"HOSTS", func(m map[string]interface{}) string {
			return getIngressHosts(m)
		}},
		{"AGE", extractAge},
	}
}

func pvcColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"STATUS", func(m map[string]interface{}) string {
			return nestedStr(m, "status", "phase")
		}},
		{"VOLUME", func(m map[string]interface{}) string {
			return nestedStr(m, "spec", "volumeName")
		}},
		{"CAPACITY", func(m map[string]interface{}) string {
			return nestedStr(m, "status", "capacity", "storage")
		}},
		{"AGE", extractAge},
	}
}

func pvColumns() []column {
	return []column{
		{"NAME", extractName},
		{"CAPACITY", func(m map[string]interface{}) string {
			return nestedStr(m, "spec", "capacity", "storage")
		}},
		{"STATUS", func(m map[string]interface{}) string {
			return nestedStr(m, "status", "phase")
		}},
		{"CLAIM", func(m map[string]interface{}) string {
			ns := nestedStr(m, "spec", "claimRef", "namespace")
			name := nestedStr(m, "spec", "claimRef", "name")
			if ns == "" && name == "" {
				return "<none>"
			}
			return ns + "/" + name
		}},
		{"AGE", extractAge},
	}
}

func namespaceColumns() []column {
	return []column{
		{"NAME", extractName},
		{"STATUS", func(m map[string]interface{}) string {
			return nestedStr(m, "status", "phase")
		}},
		{"AGE", extractAge},
	}
}

func configMapColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"DATA", func(m map[string]interface{}) string {
			if data, ok := m["data"].(map[string]interface{}); ok {
				return fmt.Sprintf("%d", len(data))
			}
			return "0"
		}},
		{"AGE", extractAge},
	}
}

func eventColumns() []column {
	return []column{
		{"TYPE", func(m map[string]interface{}) string {
			return getStr(m, "type")
		}},
		{"REASON", func(m map[string]interface{}) string {
			return getStr(m, "reason")
		}},
		{"OBJECT", func(m map[string]interface{}) string {
			kind := nestedStr(m, "involvedObject", "kind")
			name := nestedStr(m, "involvedObject", "name")
			return fmt.Sprintf("%s/%s", kind, name)
		}},
		{"MESSAGE", func(m map[string]interface{}) string {
			msg := getStr(m, "message")
			if len(msg) > 80 {
				return msg[:80] + "..."
			}
			return msg
		}},
		{"AGE", func(m map[string]interface{}) string {
			ts := getStr(m, "lastTimestamp")
			if ts == "" {
				ts = nestedStr(m, "eventTime")
			}
			return formatAge(ts)
		}},
	}
}

func genericColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"AGE", extractAge},
	}
}
