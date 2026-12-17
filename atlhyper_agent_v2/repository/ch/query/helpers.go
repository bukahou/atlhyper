// Package query ClickHouse 按需查询仓库实现
package query

import (
	"math"
	"strings"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/metrics"
)

// rawPoint ClickHouse 原始时序数据点（用于 rate 计算）
type rawPoint struct {
	Time  time.Time
	Value float64
}

// computeRateSeries 从累积 counter 序列计算逐点速率
//
// 对于 ClickHouse otel_metrics_sum 表中的 counter 类型指标（如 CPU seconds、网络字节数），
// 需要将累积值转换为每秒速率。
//
// 处理 counter reset: 如果后一个值小于前一个值，视为计数器重置，使用后一个值作为增量。
func computeRateSeries(points []rawPoint) []metrics.Point {
	if len(points) < 2 {
		return nil
	}
	result := make([]metrics.Point, 0, len(points)-1)
	for i := 1; i < len(points); i++ {
		dt := points[i].Time.Sub(points[i-1].Time).Seconds()
		if dt <= 0 {
			continue
		}
		delta := points[i].Value - points[i-1].Value
		if delta < 0 {
			delta = points[i].Value // counter reset
		}
		result = append(result, metrics.Point{
			Timestamp: points[i].Time,
			Value:     delta / dt,
		})
	}
	return result
}

// parseDurationNanos 将纳秒 Duration 转换为毫秒
func parseDurationNanos(nanos int64) float64 {
	return float64(nanos) / 1e6
}

// safeDivPct 安全百分比计算
func safeDivPct(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return (a / b) * 100
}

// clamp 将值限制在 [min, max] 范围
func clamp(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// roundTo 四舍五入到指定小数位（NaN/Inf → 0）
func roundTo(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}

// roundRPS 对 RPS 值智能舍入
//
// 大窗口（如 1d/7d/30d）下 RPS 可能非常小（如 373/86400 = 0.004），
// 固定 2 位小数会丢失为 0。此函数保留至少 2 位有效数字：
//
//	1.234  → 1.23  (2 位小数足够)
//	0.123  → 0.12
//	0.0043 → 0.0043 (自动扩展到 4 位)
func roundRPS(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	// 至少保留 2 位有效数字
	digits := 2
	if v < 1 {
		digits = 2 - int(math.Floor(math.Log10(v)))
		if digits > 6 {
			digits = 6
		}
	}
	pow := math.Pow(10, float64(digits))
	return math.Round(v*pow) / pow
}

// cumulativeToDifferential 将 Prometheus 风格累积桶计数转换为差分计数
//
// 输入: [10, 25, 40, 50] (cumulative: ≤b0, ≤b1, ≤b2, ≤b3)
// 输出: [10, 15, 15, 10] (differential: [0,b0], (b0,b1], (b1,b2], (b2,b3])
func cumulativeToDifferential(counts []uint64) []uint64 {
	if len(counts) == 0 {
		return counts
	}
	diff := make([]uint64, len(counts))
	diff[0] = counts[0]
	for i := 1; i < len(counts); i++ {
		if counts[i] >= counts[i-1] {
			diff[i] = counts[i] - counts[i-1]
		}
		// else: counter anomaly, keep 0
	}
	return diff
}

// sinceInterval 将 time.Duration 转换为 ClickHouse INTERVAL 秒数
func sinceSeconds(since time.Duration) int64 {
	s := int64(since.Seconds())
	if s <= 0 {
		s = 300 // 默认 5 分钟
	}
	if max := int64(maxQueryWindow.Seconds()); s > max {
		s = max
	}
	return s
}

// maxQueryWindow 相对时间窗的上限（与 Master 侧一致的 30 天）：执行方自己守门，
// ClickHouse 由 dev / prod 共用，不能让一条指令扫几年的数据
const maxQueryWindow = 30 * 24 * time.Hour

// resourceAttrExpr 一个资源属性的取值：先新后旧，第一个非空的（apm.ResourceAttr.From 的 SQL 写法）。
// alias 是 JOIN 里的表别名，单表查询传空串
func resourceAttrExpr(alias string, a apm.ResourceAttr) string {
	col := "ResourceAttributes"
	if alias != "" {
		col = alias + "." + col
	}
	names := a.Names()
	at := func(n string) string { return col + "[" + sqlString(n) + "]" }
	expr := at(names[len(names)-1])
	for i := len(names) - 2; i >= 0; i-- {
		expr = "if(" + at(names[i]) + " != '', " + at(names[i]) + ", " + expr + ")"
	}
	return expr
}

// serviceNamespaceExpr 服务所在命名空间的取值表达式：优先 service.namespace，其次 k8s.namespace.name，
// 都没有时记为 default。主控按「命名空间 + 服务名」拼服务实体键，所以凡是按服务分组、结果要对上
// 服务实体的查询（APM 服务、拓扑、按服务的错误日志数）都用本函数，⛔ 不各自内联。
// （身份与 K8s 落点分开、不再落 default 是服务实体键带环境那一步的事；在那之前保持与现有的键一致）
// alias 是 JOIN 里的表别名，单表查询传空串
func serviceNamespaceExpr(alias string) string {
	byService := resourceAttrExpr(alias, apm.ResAttrServiceNamespace)
	byPod := resourceAttrExpr(alias, apm.ResAttrK8sNamespace)
	return "if(" + byService + " != '', " + byService + ", if(" + byPod + " != '', " + byPod + ", 'default'))"
}

// envExpr 服务的环境（deployment.environment.name，旧名 deployment.environment）；没报时为空串（未标环境）
func envExpr(alias string) string { return resourceAttrExpr(alias, apm.ResAttrEnvironment) }

// k8sNamespaceExpr 数据实际来自哪个 K8s 命名空间（K8s 落点；与服务的命名空间是两回事）；没有为空串
func k8sNamespaceExpr(alias string) string { return resourceAttrExpr(alias, apm.ResAttrK8sNamespace) }

// instanceExpr 实例（apm.InstanceOf）：Pod 名，没有时 service.instance.id；都没有为空串
func instanceExpr() string {
	pod, inst := resourceAttrExpr("", apm.ResAttrK8sPod), resourceAttrExpr("", apm.ResAttrServiceInstance)
	return "if(" + pod + " != '', " + pod + ", " + inst + ")"
}

// workloadRefExpr 资源属性标的工作负载「种类/名字」（apm.K8sWorkloadOf，按 apm.K8sWorkloadAttrs 的顺序认第一个非空的）；
// 两项拼成一个值取，保证出自同一行（apm.SplitWorkloadRef 拆）。都没标时为空串
func workloadRefExpr() string {
	parts := make([]string, 0, 2*len(apm.K8sWorkloadAttrs)+1)
	for _, w := range apm.K8sWorkloadAttrs {
		v := resourceAttrExpr("", w.Attr)
		parts = append(parts, v+" != ''", "concat("+sqlString(w.Kind+apm.WorkloadRefSep)+", "+v+")")
	}
	return "multiIf(" + strings.Join(append(parts, "''"), ", ") + ")"
}

// serviceEnvCond 按服务（服务名、可选的命名空间与环境）筛的条件。namespace 为空 = 不分命名空间；
// env 为 nil = 不分环境（全部），指向空串 = 只要没报环境的
func serviceEnvCond(service, namespace string, env *string) ([]string, []any) {
	conds, args := []string{"ServiceName = ?"}, []any{service}
	if namespace != "" {
		conds = append(conds, serviceNamespaceExpr("")+" = ?")
		args = append(args, namespace)
	}
	if env != nil {
		conds = append(conds, envExpr("")+" = ?")
		args = append(args, *env)
	}
	return conds, args
}
