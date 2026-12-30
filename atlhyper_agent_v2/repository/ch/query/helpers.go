// Package query ClickHouse 按需查询仓库实现
package query

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/machine"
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
func roundTo(v float64, decimals int) float64 { return apm.RoundTo(v, decimals) }

// roundRPS 对每秒次数智能舍入（apm.RoundRPS）
func roundRPS(v float64) float64 { return apm.RoundRPS(v) }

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
// 都没有时为空串（不在 K8s 里的程序；主控的实体键用自己的占位，不与 K8s 的 default 命名空间混）。
// 主控按「命名空间 + 服务名」拼服务实体键，所以凡是按服务分组、结果要对上服务实体的查询（APM 服务、拓扑、按服务的错误日志数）
// 都用本函数，⛔ 不各自内联。
// alias 是 JOIN 里的表别名，单表查询传空串
func serviceNamespaceExpr(alias string) string {
	byService := resourceAttrExpr(alias, apm.ResAttrServiceNamespace)
	byPod := resourceAttrExpr(alias, apm.ResAttrK8sNamespace)
	return "if(" + byService + " != '', " + byService + ", " + byPod + ")"
}

// envExpr 服务的环境（deployment.environment.name，旧名 deployment.environment）；没报时为空串（未标环境）
func envExpr(alias string) string { return resourceAttrExpr(alias, apm.ResAttrEnvironment) }

// betweenServices 父段与子段（JOIN 里的两个别名）属于不同的服务。与节点同一个身份（apm.ServiceNodeID）：
// 只比名字的话，两个命名空间里同名的服务互相调用时，图上没有这条线
func betweenServices(parent, child string) string {
	differ := func(of func(alias string) string) string { return of(parent) + " != " + of(child) }
	name := func(alias string) string { return alias + ".ServiceName" }
	return "(" + differ(name) + " OR " + differ(serviceNamespaceExpr) + " OR " + differ(envExpr) + ")"
}

// k8sNamespaceExpr 数据实际来自哪个 K8s 命名空间（K8s 落点；与服务的命名空间是两回事）；没有为空串
func k8sNamespaceExpr(alias string) string { return resourceAttrExpr(alias, apm.ResAttrK8sNamespace) }

// instanceExpr 实例：Pod 名，没有时 service.instance.id（不在 K8s 里跑的程序）；都没有为空串
func instanceExpr() string {
	pod, inst := resourceAttrExpr("", apm.ResAttrK8sPod), resourceAttrExpr("", apm.ResAttrServiceInstance)
	return "if(" + pod + " != '', " + pod + ", " + inst + ")"
}

// outsideLast 列得有限的地方，外面的服务排在集群自己的后面：它们的名字与接口是机器上的应用随便写的，写得再多也不能把集群的挤出去。
// namespace 是查询里命名空间那一列的名字
func outsideLast(namespace string) string {
	return "startsWith(" + namespace + ", " + sqlString(machine.OutsideNamespace) + ")"
}

// maxMachinesOfService 一个服务最多列几台机器
const maxMachinesOfService = 32

// outsideMachinesExpr 这个服务跑在哪几台外面的机器上。集群里的服务也会写 host.name，写的是节点或 Pod，不算
func outsideMachinesExpr() string {
	return fmt.Sprintf("arraySort(groupUniqArrayIf(%d)(%s, startsWith(%s, %s)))",
		maxMachinesOfService, resourceAttrExpr("", apm.ResAttrHostName), serviceNamespaceExpr(""), sqlString(machine.OutsideNamespace))
}

// workloadRefExpr 资源属性标的工作负载「种类/名字」（按 apm.K8sWorkloadAttrs 的顺序认第一个非空的）；
// 两项拼成一个值取，保证出自同一行（apm.SplitWorkloadRef 拆）。都没标时为空串
func workloadRefExpr() string {
	parts := make([]string, 0, 2*len(apm.K8sWorkloadAttrs)+1)
	for _, w := range apm.K8sWorkloadAttrs {
		v := resourceAttrExpr("", w.Attr)
		parts = append(parts, v+" != ''", "concat("+sqlString(w.Kind+apm.WorkloadRefSep)+", "+v+")")
	}
	return "multiIf(" + strings.Join(append(parts, "''"), ", ") + ")"
}

// serviceCond 按服务（服务名与范围）筛的条件
func serviceCond(service string, scope apm.ServiceScope) ([]string, []any) {
	conds, args := scopeConds(scope)
	return append([]string{"ServiceName = ?"}, conds...), append([]any{service}, args...)
}

// scopeConds 只要这个范围里的（apm.ServiceScope.Matches 的查询写法）：命名空间为空 = 不分命名空间；
// Env 为 nil = 不分环境（全部），指向空串 = 只要没报环境的
func scopeConds(scope apm.ServiceScope) ([]string, []any) {
	var conds []string
	var args []any
	if scope.Namespace != "" {
		conds = append(conds, serviceNamespaceExpr("")+" = ?")
		args = append(args, scope.Namespace)
	}
	if scope.Env != nil {
		conds = append(conds, envExpr("")+" = ?")
		args = append(args, *scope.Env)
	}
	if scope.EnvGroup != "" {
		cond, condArgs := envGroupCond(scope.EnvGroup)
		conds = append(conds, cond)
		args = append(args, condArgs...)
	}
	return conds, args
}

// envGroupCond 只要这一组环境的，判法与 apm.EnvGroupOf 同一份（apm.EnvGroupPatternOf）
func envGroupCond(group string) (string, []any) {
	p := apm.EnvGroupPatternOf(group)
	args := make([]any, 0, len(p.Names)+1)
	for _, n := range p.Names {
		args = append(args, n)
	}
	named := "lower(" + envExpr("") + ") IN (" + strings.TrimSuffix(strings.Repeat("?, ", len(p.Names)), ", ") + ")"
	if p.Unlabeled == "" {
		return named, args
	}
	not := ""
	if p.Negate {
		not = "NOT "
	}
	return "(" + named + " OR (" + envExpr("") + " = '' AND " + not + "match(lower(" + serviceNamespaceExpr("") + "), ?)))", append(args, p.Unlabeled)
}

// hasKey 属性里有没有这个键。与「取值不为空」一起写：单写后者时 ClickHouse 要读出每一行的整份属性才知道有没有，
// 先问键的话按跳数索引（mapKeys 的 bloom_filter）整块跳过没有这个键的数据
func hasKey(column, key string) string { return "mapContains(" + column + ", " + sqlString(key) + ")" }
