// observe_logs.go query_logs 的结果 → 给模型的与存库的。

package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/common/truncate"
)

// logsForModel 日志最多留 maxLogs 条，正文按字符截断；解析不了报错（⛔ 原样交出）。
// 里面有容器日志（没有服务名的）时与直接读 Pod 日志同一条规则：正文只交给同步等待方，存库的那一份换成占位，审计记下带了这一类
func logsForModel(ctx context.Context, raw string) (string, error) {
	var qr struct {
		Logs          []json.RawMessage `json:"logs"`
		Total         int64             `json:"total"`
		ContainerLogs int64             `json:"containerLogs"`
	}
	if err := json.Unmarshal([]byte(raw), &qr); err != nil {
		return "", fmt.Errorf("解析日志结果失败: %w", err)
	}
	logs := make([]map[string]any, 0, min(len(qr.Logs), maxLogs))
	fromContainers := false
	for _, entryRaw := range qr.Logs {
		if len(logs) == maxLogs {
			break
		}
		var entry map[string]any
		if err := json.Unmarshal(entryRaw, &entry); err != nil {
			return "", fmt.Errorf("解析日志条目失败: %w", err)
		}
		if body, ok := entry["body"].(string); ok {
			entry["body"] = truncate.Runes(body, maxLogBodyRunes, "(truncated)")
		}
		fromContainers = fromContainers || isContainerLog(entry)
		logs = append(logs, entry)
	}
	page := func() (string, error) {
		out := map[string]any{
			"logs": logs, "total": qr.Total, "showing": len(logs),
			"hint": fmt.Sprintf("共 %d 条日志，显示最近 %d 条", qr.Total, len(logs)),
		}
		if qr.ContainerLogs > 0 {
			out["containerLogsHidden"] = qr.ContainerLogs
		}
		return marshal(out)
	}
	full, err := page()
	if err != nil || !fromContainers {
		return full, err
	}
	if inv, ok := toolkit.InvocationFrom(ctx); ok {
		inv.RecordIncluded(toolkit.LabelContainerLogs)
	}
	for _, entry := range logs {
		if isContainerLog(entry) {
			entry["body"] = logsNotStoredText
		}
	}
	stored, err := page()
	if err != nil {
		return "", err
	}
	return toolkit.WithStored(full, stored)
}

// isContainerLog 没有服务名 = 从容器的标准输出收来的（应用自己上报的一定带服务名）
func isContainerLog(entry map[string]any) bool {
	name, _ := entry["serviceName"].(string)
	return name == ""
}
