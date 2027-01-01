// observe_machine_logs.go query_logs 填了 machine：一台不在 K8s 里的机器的日志，与页面同一份、同一项权限。

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/truncate"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/machine"
)

// maxLogOrigins 从哪来的最多列几个
const maxLogOrigins = 20

// machineLogLevels 工具的级别 → 日志的级别类别
var machineLogLevels = map[string]string{"": "", "ERROR": logmodel.LevelError, "WARN": logmodel.LevelWarn, "INFO": logmodel.LevelInfo, "DEBUG": logmodel.LevelOther}

// queryMachineLogs 正文与容器日志同一条规则：只交给同步等待方，存库的那一份换成占位
func queryMachineLogs(ctx context.Context, d Deps, clusterID string, p queryLogsParams, window command.TimeWindow) (string, error) {
	if !toolkit.FieldAllowed(ctx, podLogsAccess) {
		return "", fmt.Errorf("%w：看不在集群里的机器的日志需要 %s", toolkit.ErrPermissionDenied, podLogsAccess.Permission)
	}
	if p.Service != "" || p.Namespace != "" || p.Environment != "" || p.TraceID != "" {
		return "", fmt.Errorf("%w：machine 只能与 query、level 和时间一起用，那台机器的日志没有服务名、命名空间与链路", toolkit.ErrInvalidParams)
	}
	if d.Machines == nil {
		return "", errNotWired("不在集群里的机器")
	}
	list, err := d.Machines.ListMachines(ctx, clusterID)
	if err != nil {
		return "", fmt.Errorf("读不在集群里的机器失败: %w", err)
	}
	if !slices.ContainsFunc(list.Machines, func(m model.MachineView) bool { return m.Name == p.Machine }) {
		return "", fmt.Errorf("%w：没有不在集群里的机器 %s", toolkit.ErrInvalidParams, p.Machine)
	}
	query := command.QueryMachineLogsParams{Machine: p.Machine, TimeWindow: window, Level: machineLogLevels[p.Level], Query: p.Query, Limit: maxLogs, Overview: true}
	if err := query.Validate(); err != nil {
		return "", fmt.Errorf("%w: %v", toolkit.ErrInvalidParams, err)
	}
	raw, err := runCommand(ctx, d, &model.CreateCommandRequest{ClusterID: clusterID, Action: command.ActionQueryMachineLogs, Source: command.SourceAI, Params: query.ToParams()})
	if err != nil {
		return "", err
	}
	var got command.MachineLogs
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		return "", fmt.Errorf("解析日志结果失败: %w", err)
	}
	got.Logs = got.Logs[:min(len(got.Logs), maxLogs)]
	page := func(body func(string) string) (string, error) {
		logs := make([]machine.LogEntry, len(got.Logs))
		for i, e := range got.Logs {
			e.Body = body(e.Body)
			logs[i] = e
		}
		return marshal(map[string]any{"machine": p.Machine, "logs": logs, "total": got.Total, "showing": len(logs), "levels": got.Levels, "origins": got.Origins[:min(len(got.Origins), maxLogOrigins)]})
	}
	full, err := page(func(s string) string { return truncate.Runes(s, maxLogBodyRunes, "(truncated)") })
	if err != nil || len(got.Logs) == 0 {
		return full, err
	}
	if inv, ok := toolkit.InvocationFrom(ctx); ok {
		inv.RecordIncluded(toolkit.LabelContainerLogs)
	}
	stored, err := page(func(string) string { return logsNotStoredText })
	if err != nil {
		return "", err
	}
	return toolkit.WithStored(full, stored)
}
