// command/summary.go
// List 响应摘要 — 将 K8s API JSON 转为 kubectl get 风格的表格
// 目的: 大幅压缩 list 结果体积，让 AI 看到全量资源列表而不被截断
package command

import (
	"encoding/json"
	"fmt"
	"strings"
)

// summarizeList 将 K8s list JSON 转为表格文本
// 返回类似:
//
//	Nodes (6):
//	NAME         STATUS  ROLES                  VERSION          AGE
//	node-1    Ready   control-plane,master   v1.33.5+k3s1    112d
//	...
func summarizeList(data []byte) string {
	var obj map[string]interface{}
	if err := json.Unmarshal(data, &obj); err != nil {
		return string(data)
	}

	items, ok := obj["items"].([]interface{})
	if !ok {
		return string(data)
	}

	// 获取资源类型 (e.g. "NodeList" → "Node")
	kind := ""
	if k, ok := obj["kind"].(string); ok {
		kind = strings.TrimSuffix(k, "List")
	}

	// 根据 Kind 选择列定义
	columns := getColumns(kind)
	if columns == nil {
		// 未知类型: 回退到紧凑 JSON
		return string(data)
	}

	// 提取表格数据
	var rows [][]string
	for _, item := range items {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		row := make([]string, len(columns))
		for i, col := range columns {
			row[i] = col.Extract(m)
		}
		rows = append(rows, row)
	}

	// 格式化表格
	return formatTable(kind, columns, rows)
}

// column 列定义
type column struct {
	Header  string
	Extract func(item map[string]interface{}) string
}

// getColumns 根据资源类型返回列定义
func getColumns(kind string) []column {
	switch kind {
	case "Node":
		return nodeColumns()
	case "Pod":
		return podColumns()
	case "Deployment":
		return deploymentColumns()
	case "Service":
		return serviceColumns()
	case "StatefulSet":
		return statefulSetColumns()
	case "DaemonSet":
		return daemonSetColumns()
	case "Ingress":
		return ingressColumns()
	case "Job":
		return jobColumns()
	case "CronJob":
		return cronJobColumns()
	case "PersistentVolumeClaim":
		return pvcColumns()
	case "PersistentVolume":
		return pvColumns()
	case "Namespace":
		return namespaceColumns()
	case "ConfigMap":
		return configMapColumns()
	case "Event":
		return eventColumns()
	case "ReplicaSet":
		return replicaSetColumns()
	case "HorizontalPodAutoscaler":
		return hpaColumns()
	default:
		// 通用: NAME, NAMESPACE, AGE
		return genericColumns()
	}
}

// formatTable 格式化对齐表格
func formatTable(kind string, columns []column, rows [][]string) string {
	if len(rows) == 0 {
		return fmt.Sprintf("%s: 0 items", kind)
	}

	// 计算每列最大宽度
	widths := make([]int, len(columns))
	for i, col := range columns {
		widths[i] = len(col.Header)
	}
	for _, row := range rows {
		for i, cell := range row {
			if len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}

	var sb strings.Builder

	// 标题行
	sb.WriteString(fmt.Sprintf("%s (%d):\n", kind, len(rows)))

	// 表头
	for i, col := range columns {
		if i > 0 {
			sb.WriteString("  ")
		}
		sb.WriteString(fmt.Sprintf("%-*s", widths[i], col.Header))
	}
	sb.WriteString("\n")

	// 数据行
	for _, row := range rows {
		for i, cell := range row {
			if i > 0 {
				sb.WriteString("  ")
			}
			sb.WriteString(fmt.Sprintf("%-*s", widths[i], cell))
		}
		sb.WriteString("\n")
	}

	return sb.String()
}
