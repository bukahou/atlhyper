// action_plan_criteria.go 达标判据：看哪几项、从什么时候开始看。

package model

// 成功条件的指标
const (
	CriterionAvailable = "workload.available" // 可用副本数 / 期望副本数（1 = 全部可用）
	CriterionRestarts  = "workload.restarts"  // 观察期内这个工作负载的 Pod 新增的重启次数
	CriterionOOMKills  = "workload.oom_kills" // 观察期内因内存超限被终止的次数
	// CriterionServiceP99 服务的 P99 延迟（毫秒），按判定窗口（滚动完成到期满）经 Agent 现查
	CriterionServiceP99 = "service.p99_ms"
	// CriterionServiceErrorRate 服务的错误率（0–1），同上
	CriterionServiceErrorRate = "service.error_rate"
)

// IsServiceCriterion 这个指标是不是服务指标（期满时按判定窗口现查；有它时从滚动完成起盯）
func IsServiceCriterion(metric string) bool {
	return metric == CriterionServiceP99 || metric == CriterionServiceErrorRate
}

// 条件是怎么来的
const (
	CriterionSourceDefault  = "default"  // 每个方案都有的两条（副本全部可用、没有容器被终止）
	CriterionSourceIncident = "incident" // 按方案挂的事件里出过的信号加的
	CriterionSourceChange   = "change"   // 不挂事件的方案按改动加的（改内存 → 不再因内存超限被终止）
)

// PlanCriterion 一个成功条件：观察期结束时 metric op value 成立（只增不减的指标观察期内随时可判没达标）
type PlanCriterion struct {
	Metric    string  `json:"metric"`
	EntityKey string  `json:"entityKey"`
	Op        string  `json:"op"` // eq / lte / gte
	Value     float64 `json:"value"`
	// Source 条件是怎么来的（CriterionSource*）
	Source string `json:"source"`
	// Service 服务指标对的链路服务名（EntityKey 是它的服务实体键）；其余为空串
	Service string `json:"service"`
	// Baseline 服务指标的平时值（AIOps 基线 EMA，Value 是平时上沿）；其余为 0
	Baseline float64 `json:"baseline"`
	// MinSamples 服务指标的判定窗口里至少要多少个请求，少了记「数据不够」、不改回；其余为 0
	MinSamples int64 `json:"minSamples"`
}

// 观察从什么时候起算
const (
	WatchFromExecuted    = "executed"     // 执行完成
	WatchFromRolloutDone = "rollout_done" // 滚动完成（有服务指标条件时：滚动期间新旧 Pod 混着接请求，那段不算）
)

// 条件的说明（ActionPlan.CriteriaNote）
const (
	// CriteriaNoteBaselineCold 事件里有延迟 / 错误率的信号，但这个服务还没有平时的数（基线冷启动）：这次不判服务指标
	CriteriaNoteBaselineCold = "baseline_cold"
	// CriteriaNoteNoService 事件里有延迟 / 错误率的信号，但认不出这个对象对应哪个服务：这次不判服务指标
	CriteriaNoteNoService = "no_service"
)

// WatchFromOf 按条件推出观察从什么时候起算：有服务指标条件时从滚动完成起
func WatchFromOf(criteria []PlanCriterion) string {
	for _, c := range criteria {
		if IsServiceCriterion(c.Metric) {
			return WatchFromRolloutDone
		}
	}
	return WatchFromExecuted
}
