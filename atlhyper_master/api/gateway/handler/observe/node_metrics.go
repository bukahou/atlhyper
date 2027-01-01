// Package handler Gateway HTTP 处理器
//
// node_metrics.go - 节点指标 API 处理器
//
// 数据源: OTelSnapshot（内存直读）+ Ring Buffer / Concentrator / Command(CH)
// 替代原 SQLite node_metrics_latest/node_metrics_history 表
package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// NodeMetricsHandler 节点指标处理器
//
// 依赖:
//   - querySvc: OTelSnapshot 读取（实时指标 + Ring Buffer + Concentrator）
//   - ops: Command 发送（>60min 历史查询 → Agent → ClickHouse）
//   - bus: 等待 Command 结果
type NodeMetricsHandler struct {
	querySvc ObserveQuery
	ops      ObserveOps
	changes  NodeChanges
	machines MachineReader
	queries  *commandQuery
}

// MachineReader 按编号认一台不在 K8s 里的机器
type MachineReader interface {
	GetMachine(ctx context.Context, id string) (*model.MachineDetail, error)
}

// NewNodeMetricsHandler 创建节点指标处理器
func NewNodeMetricsHandler(querySvc ObserveQuery, ops ObserveOps, changes NodeChanges, machines MachineReader) *NodeMetricsHandler {
	return &NodeMetricsHandler{
		querySvc: querySvc,
		ops:      ops,
		changes:  changes,
		machines: machines,
		queries:  newCommandQuery(ops),
	}
}

// History GET /api/v2/node-metrics/{name}/history：一个节点的指标历史
func (h *NodeMetricsHandler) History(w http.ResponseWriter, r *http.Request) {
	h.getHistory(w, r, r.PathValue("name"))
}

// getHistory 获取节点历史数据。起点早于 8 天的由主控存着的回答（writeStored）；以内的按时间范围分 3 层取（三层给同一组，见 nodeHistoryKeys）:
//   - ≤15min: Ring Buffer（10s 精度）
//   - ≤60min: Concentrator 预聚合（1min 精度）
//   - >60min: Command → Agent → ClickHouse
func (h *NodeMetricsHandler) getHistory(w http.ResponseWriter, r *http.Request, nodeName string) {
	clusterID := r.URL.Query().Get("cluster_id")
	if clusterID == "" {
		writeInvalidQuery(w, "cluster_id is required")
		return
	}

	// 解析时间范围
	span, stored, ok := historySpan(w, r, 24)
	if !ok {
		return
	}
	if stored {
		h.writeStored(w, r, clusterID, nodeName, span)
		return
	}
	res := model.NodeMetricsHistoryResponse{NodeName: nodeName, Start: span.start, End: span.end, HistorySpan: model.HistorySpan{Source: model.HistoryLive},
		NICDrops: nicDropMarks(r.Context(), h.changes, clusterID, nodeName, span.start, span.end)}
	if span.fixed { // 前两层只有最近一小时
		h.getHistoryFromCH(w, r, clusterID, res, span)
		return
	}
	minutes := span.minutes()

	// 层 1: Ring Buffer（≤15min）— 10s 精度
	if minutes <= 15 {
		since := time.Now().Add(-time.Duration(minutes) * time.Minute)
		entries, err := h.querySvc.GetOTelTimeline(r.Context(), clusterID, since)
		if err == nil && len(entries) > 0 {
			data := buildNodeHistoryFromTimeline(entries, nodeName)
			if hasData(data) {
				res.Data = data
				handler.WriteJSON(w, http.StatusOK, res)
				return
			}
		}
	}

	// 层 2: Concentrator 预聚合（≤60min）— 1min 精度
	if minutes <= 60 {
		if otel, err := h.querySvc.GetOTelSnapshot(r.Context(), clusterID); err == nil && otel != nil {
			for _, ns := range otel.NodeMetricsSeries {
				if ns.NodeName == nodeName {
					points := filterNodePointsByMinutes(ns.Points, minutes)
					res.Data = buildNodeHistoryFromConcentrator(points)
					handler.WriteJSON(w, http.StatusOK, res)
					return
				}
			}
		}
	}

	// 层 3: Command → Agent → ClickHouse（>60min）
	h.getHistoryFromCH(w, r, clusterID, res, span)
}

// writeStored 早于现查够得着的：由主控存着的回答，不下发。host 是节点名，或外面的机器的主机标识（它没有网卡断开的记录）
func (h *NodeMetricsHandler) writeStored(w http.ResponseWriter, r *http.Request, clusterID, host string, span chartSpan) {
	res, err := h.querySvc.MachineHistory(r.Context(), clusterID, host, span.start, span.end)
	if err != nil {
		handler.WriteInternalError(w, "读更长的历史失败", err)
		return
	}
	if _, outside := machine.NameOfHost(host); !outside {
		res.NICDrops = nicDropMarks(r.Context(), h.changes, clusterID, host, res.Start, res.End)
	}
	handler.WriteJSON(w, http.StatusOK, res)
}

// getHistoryFromCH 通过 Command 管道从 ClickHouse 获取历史数据；res 是已填好的其余各项
func (h *NodeMetricsHandler) getHistoryFromCH(w http.ResponseWriter, r *http.Request, clusterID string, res model.NodeMetricsHistoryResponse, span chartSpan) {
	window := span.window()
	params := command.QueryMetricsParams{
		SubAction: command.MetricsGetHistory,
		NodeName:  res.NodeName,
		Since:     window.Since, StartTime: window.StartTime, EndTime: window.EndTime,
	}

	raw, err := h.queries.run(r.Context(), clusterID, command.ActionQueryMetrics, params, cacheTTLForMinutes(span.minutes()))
	if err != nil {
		writeQueryError(w, err)
		return
	}

	if err := json.Unmarshal(raw, &res.Data); err != nil {
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "Station 返回的历史数据无法解析")
		return
	}
	span.within(res.Data)

	handler.WriteJSON(w, http.StatusOK, res)
}

// ==================== 历史数据构建辅助函数 ====================

// nodeHistoryKeys 历史里的各条曲线，与 Station 从 ClickHouse 给的同一组（1 小时以内没有 tempMax：每格只有一个读数）。
// cpu 拆成 cpuUser / cpuSystem / cpuIOWait / cpuOther，diskIO（主磁盘）拆成读与写，network（在用网卡）拆成收与发：合起来就是前面那一条
var nodeHistoryKeys = []string{"cpu", "cpuUser", "cpuSystem", "cpuIOWait", "cpuOther", "memory", "disk", "temp", "memPressure",
	"diskIO", "diskRead", "diskWrite", "network", "netRx", "netTx"}

func newNodeHistory(size int) map[string][]model.TimeSeriesPoint {
	data := make(map[string][]model.TimeSeriesPoint, len(nodeHistoryKeys))
	for _, key := range nodeHistoryKeys {
		data[key] = make([]model.TimeSeriesPoint, 0, size)
	}
	return data
}

// appendSplit 一个时刻的 CPU、读写、收发：合计与拆开的
func appendSplit(add func(key string, v float64), cpu, user, system, iowait, rx, tx float64) {
	add("cpu", cpu)
	add("cpuUser", user)
	add("cpuSystem", system)
	add("cpuIOWait", iowait)
	add("cpuOther", metrics.CPUOtherPct(cpu, user, system, iowait))
	add("network", rx+tx)
	add("netRx", rx)
	add("netTx", tx)
}

// buildNodeHistoryFromTimeline 从 Ring Buffer 时间线构建历史数据
func buildNodeHistoryFromTimeline(entries []cluster.OTelEntry, nodeName string) map[string][]model.TimeSeriesPoint {
	data := newNodeHistory(0)
	for _, e := range entries {
		if e.Snapshot == nil {
			continue
		}
		for _, node := range e.Snapshot.MetricsNodes {
			if node.NodeName != nodeName || !node.HasRates(metrics.SectionCPU) { // 与预聚合同一个规则：CPU 还不知道的那一份不画成 0
				continue
			}
			ts := e.Timestamp.UTC().Format(time.RFC3339)
			add := func(key string, v float64) {
				data[key] = append(data[key], model.TimeSeriesPoint{Timestamp: ts, Value: v})
			}
			rx, tx := node.ActiveBytesPerSec()
			appendSplit(add, node.CPU.UsagePct, node.CPU.UserPct, node.CPU.SystemPct, node.CPU.IOWaitPct, rx, tx)
			add("memory", node.Memory.UsagePct)
			if d := node.GetPrimaryDisk(); d != nil {
				add("disk", d.UsagePct)
				add("diskIO", d.ReadBytesPerSec+d.WriteBytesPerSec)
				add("diskRead", d.ReadBytesPerSec)
				add("diskWrite", d.WriteBytesPerSec)
			}
			add("temp", node.Temperature.CPUTempC)
			add("memPressure", node.PSI.MemSomePct)
			break
		}
	}
	return data
}

// buildNodeHistoryFromConcentrator 从 Concentrator 预聚合时序构建历史数据
func buildNodeHistoryFromConcentrator(points []cluster.NodeMetricsPoint) map[string][]model.TimeSeriesPoint {
	data := newNodeHistory(len(points))
	for _, p := range points {
		ts := p.Timestamp.UTC().Format(time.RFC3339)
		add := func(key string, v float64) {
			data[key] = append(data[key], model.TimeSeriesPoint{Timestamp: ts, Value: v})
		}
		appendSplit(add, p.CPUPct, p.UserPct, p.SystemPct, p.IOWaitPct, p.NetRxBps, p.NetTxBps)
		add("memory", p.MemPct)
		add("disk", p.DiskPct)
		add("diskIO", p.DiskReadBps+p.DiskWriteBps)
		add("diskRead", p.DiskReadBps)
		add("diskWrite", p.DiskWriteBps)
		add("temp", p.CPUTempC)
		add("memPressure", p.MemSomePct) // 有进程在等内存的时间占比（PSI some）
	}
	return data
}

// hasData 检查历史数据是否有内容
func hasData(data map[string][]model.TimeSeriesPoint) bool {
	for _, points := range data {
		if len(points) > 0 {
			return true
		}
	}
	return false
}
