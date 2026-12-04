// atlhyper_master_v2/gateway/handler/observe.go
// 可观测性查询 Handler — 共用结构体、缓存、执行方法
//
// 各信号域 Handler 方法分布在:
//
//	observe_metrics.go     — MetricsSummary / MetricsNodes / MetricsNodeDetail / MetricsHardware
//	observe_logs.go        — LogsQuery / LogsHistogram / LogsSummary
//	observe_apm.go         — TracesList / TracesDetail / TracesCorrelations / APMServiceSeries
//	traces_overview.go     — TracesOverview
//	observe_freshness.go   — Freshness
//	genai.go               — GenAIUses / GenAICalls / GenAICall / GenAIContent
//	runtime.go             — ServiceRuntime
//	node_metrics.go        — 节点指标历史（NodeMetricsHandler.History）
//	observe_*_helpers.go   — 时序辅助函数
package observe

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/genai"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// ObserveHandler 可观测性查询 Handler
//
// Dashboard + Detail 端点（13 个）直读快照/预聚合时序，
// 仅 TracesDetail + LogsQuery（2 个）保留 Command 机制。
// ObserveQuery 本包所需的最小查询能力。
//
// 组合现成的 service.QueryOTel（本包 13 个端点里 12 个只用它）加一个
// GetSnapshot。此前持有完整 service.Query（65 个方法）—— 违反接口隔离：
// handler 不该看见它用不到的 AIOps / K8s / Admin 查询。
type ObserveQuery interface {
	service.QueryOTel
	GetSnapshot(ctx context.Context, clusterID string) (*cluster.ClusterSnapshot, error)
	// ServiceUsualRanges 运行时曲线上的「平时的范围」（服务的基线）
	ServiceUsualRanges(ctx context.Context, clusterID, namespace, name string) ([]model.ServiceMetricRange, error)
}

// ObserveOps 本包所需的最小写入能力（仅 TracesDetail / LogsQuery 走 Command）。
type ObserveOps interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

type ObserveHandler struct {
	svc      ObserveOps
	querySvc ObserveQuery
	queries  *commandQuery
	genai    *genai.Service // 「AI 应用」页的组装（数据经同一个查询通道）
}

// NewObserveHandler 创建 ObserveHandler
func NewObserveHandler(svc ObserveOps, querySvc ObserveQuery) *ObserveHandler {
	queries := newCommandQuery(svc)
	return &ObserveHandler{
		svc:      svc,
		querySvc: querySvc,
		queries:  queries,
		genai:    genai.NewGenAIService(queries),
	}
}

// ================================================================
// 统一执行方法
// ================================================================

func (h *ObserveHandler) executeQuery(
	w http.ResponseWriter, r *http.Request,
	clusterID, action string,
	params command.QueryParams,
	cacheTTL time.Duration,
) {
	data, err := h.queries.run(r.Context(), clusterID, action, params, cacheTTL)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    data,
	})
}

// writeSnapshotMissing 读快照出错（500）与还没有快照（404 no_snapshot）分开报：查失败不能说成「还没数据」
func writeSnapshotMissing(w http.ResponseWriter, err error) {
	if err != nil && !errors.Is(err, model.ErrSnapshotNotReady) {
		handler.WriteInternalError(w, "读取观测数据失败", err)
		return
	}
	handler.WriteViewError(w, http.StatusNotFound, handler.CodeNoSnapshot, "数据尚未就绪")
}

// requireClusterID 提取并校验 cluster_id 参数
func requireClusterID(r *http.Request) (string, bool) {
	clusterID := r.URL.Query().Get("cluster_id")
	return clusterID, clusterID != ""
}

// maxWindowMinutes 观测查询的时间窗上限，与前端最长的预设（30d）一致。
// ClickHouse 由 dev / prod 共用：不设上限时一个请求就能拖慢所有环境
const maxWindowMinutes = 30 * 24 * 60

func clampWindowMinutes(m int) int {
	if m > maxWindowMinutes {
		return maxWindowMinutes
	}
	return m
}

// parseTimeRangeMinutes 解析时间范围字符串（15m、1h、720h、7d）为分钟数，超过上限按上限
func parseTimeRangeMinutes(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	d, err := command.ParseSince(s)
	if err != nil || d < time.Minute {
		return 0, false
	}
	return clampWindowMinutes(int(d.Minutes())), true
}

// windowMinutesParam 读整数分钟参数：缺省或不合法用 def，超过上限按上限
func windowMinutesParam(r *http.Request, key string, def int) int {
	m, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || m <= 0 {
		return def
	}
	return clampWindowMinutes(m)
}

// windowHoursParamMinutes 读整数小时参数并换成分钟：缺省或不合法用 defHours，超过上限按上限
func windowHoursParamMinutes(r *http.Request, key string, defHours int) int {
	h, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || h <= 0 {
		return defHours * 60
	}
	if h > maxWindowMinutes/60 {
		return maxWindowMinutes
	}
	return h * 60
}

// cacheTTLForMinutes 根据查询时间范围返回合适的缓存 TTL
func cacheTTLForMinutes(minutes int) time.Duration {
	switch {
	case minutes <= 60:
		return 30 * time.Second
	case minutes <= 360:
		return 2 * time.Minute
	case minutes <= 1440:
		return 5 * time.Minute
	default:
		return 10 * time.Minute
	}
}
