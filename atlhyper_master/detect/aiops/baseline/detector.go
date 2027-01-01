// atlhyper_master_v2/aiops/baseline/detector.go
// EMA + 3σ 异常检测算法
package baseline

import (
	"math"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// Detect 对单个指标执行异常检测
// 返回更新后的状态和异常结果（冷启动期间只在持续超硬线时有结果，见 coldStartBreach；其余为 nil）
func Detect(state *aiops.BaselineState, value float64, now int64) (*aiops.BaselineState, *aiops.AnomalyResult) {
	state.Count++
	alpha := aiops.DefaultAlpha

	// 冷启动：统计检测只学习不判；硬线照判（加防抖）
	if state.Count <= aiops.ColdStartMinCount {
		// 零值计数器快速通道：
		// restart_count / not_ready_containers 等指标正常值恒为 0，
		// 连续 10 个零值建立基线后，首个非零值立即触发正常检测
		// 注意：先检查快速通道条件，再更新 ConsecutiveZero
		if state.ConsecutiveZero >= int64(aiops.ColdStartZeroFastTrack) && value > 0 {
			// 快速通道：基线已确定为 0，跳到正常检测（不在此处更新 EMA，由下方统一处理）
			state.Count = int64(aiops.ColdStartMinCount) + 1
		} else {
			if value == 0 {
				state.ConsecutiveZero++
			} else {
				state.ConsecutiveZero = 0
			}
			// 标准冷启动：更新 EMA 但不产出结果
			if state.Count == 1 {
				state.EMA = value
				state.Variance = 0
			} else {
				state.EMA = alpha*value + (1-alpha)*state.EMA
				diff := value - state.EMA
				state.Variance = alpha*diff*diff + (1-alpha)*state.Variance
			}
			state.UpdatedAt = now
			return state, coldStartBreach(state, value, now)
		}
	}

	// 先用「本次观测之前」的分布做判定，再更新状态。
	//
	// 顺序很关键：旧实现先更新 EMA 与方差、再比较，等于让观测参与
	// 定义自己的正常范围 —— 一个大偏离会先抬高自身的 σ，再用被抬高的
	// σ 去衡量自己，偏离被系统性压低（EMA 侧 3.3%，方差侧更多：
	// 上例 4.00σ 被压到 3.27σ，少 18%）。这正是「方差自我毒化」，
	// 也是 2026-08-29 压测中渐进劣化始终测不出的机制之一。
	// EWMA 控制图的标准做法：以先验分布判定，判定后再吸收观测。
	oldEMA := state.EMA
	// σ 取下限（与「平时的范围」同一个）：从没波动过的指标 σ=0，错误率平时一直是 0 的服务
	// 出 1 个错、P99 一直不变的服务慢一点点，都会按偏离无穷多个 σ 判成异常
	deviation := deviationOf(state.MetricName, value, oldEMA, state.Variance)

	// 判定完成，更新状态
	state.EMA = alpha*value + (1-alpha)*state.EMA
	diff := value - oldEMA
	state.Variance = alpha*diff*diff + (1-alpha)*state.Variance
	state.UpdatedAt = now

	// 归一化到 [0, 1]
	score := sigmoid(deviation, aiops.AnomalyThreshold, aiops.SigmoidK)

	// 绝对阈值兜底：渐进劣化会被 EMA 学成常态（温水煮青蛙），
	// 统计通道对此结构性失明，须由静态硬线补上。详见 AbsoluteThresholds。
	absoluteBreach := false
	if limit, ok := aiops.AbsoluteThresholds[state.MetricName]; ok && value >= limit {
		absoluteBreach = true
		// 与统计分数取较大值 —— 硬线是下限，不是上限
		if guardScore := absoluteBreachScore(value, limit); guardScore > score {
			score = guardScore
		}
	}

	result := &aiops.AnomalyResult{
		EntityKey:      state.EntityKey,
		MetricName:     state.MetricName,
		CurrentValue:   value,
		Baseline:       oldEMA,
		Deviation:      deviation,
		Score:          score,
		IsAnomaly:      deviation > aiops.AnomalyThreshold || absoluteBreach,
		AbsoluteBreach: absoluteBreach,
		DetectedAt:     now,
	}

	return state, result
}

// deviationOf 这个数偏离平时几个 σ
func deviationOf(metric string, value, ema, variance float64) float64 {
	sigma := aiops.UsualSigma(metric, ema, variance)
	switch {
	case value < ema && aiops.OnlyHigherIsWorse(metric):
		return 0 // 在好转
	case sigma > 1e-9:
		return math.Abs(value-ema) / sigma
	case math.Abs(value-ema) > 1e-9:
		// 取了下限仍为 0：从未波动过的计数类（平时值是 0，或不设下限的累计重启次数），任何变化都无穷显著。
		// 不可简单返回 0 —— 那会让 restart_count 从 0 跳到 5 也判正常。
		return aiops.MaxDeviation
	}
	return 0 // 方差为 0 且值未变：确实无偏离
}

// absoluteBreachScore 触硬线的分数：触线必须给出与严重性匹配的分数，否则加权后够不到 incident 线。
// 基准 AbsoluteBreachScore，按超出比例线性升至 1.0（超一倍即满分）
func absoluteBreachScore(value, limit float64) float64 {
	excess := 0.0
	if limit > 0 {
		excess = (value - limit) / limit
	}
	if excess > 1 {
		excess = 1
	}
	return aiops.AbsoluteBreachScore + (1-aiops.AbsoluteBreachScore)*excess
}

// coldStartBreach 冷启动期的硬线（防抖规则见 aiops.ColdStartBreachPoints）：这一点超线且这一段够长时给出触线结果，
// 否则 nil。基线还在学，结果里的基线写硬线本身、偏离记 0（统计上还判不了）。
// 同一时刻再到的点、时刻倒退的点不算新的一点；不超线或断开太久时这一段作废
func coldStartBreach(state *aiops.BaselineState, value float64, now int64) *aiops.AnomalyResult {
	limit, ok := aiops.AbsoluteThresholds[state.MetricName]
	if !ok || value < limit {
		state.BreachSince, state.BreachLastAt, state.BreachPoints = 0, 0, 0
		return nil
	}
	maxGap := int64(aiops.ColdStartBreachMaxGap / time.Second)
	switch {
	case state.BreachPoints == 0 || now-state.BreachLastAt > maxGap:
		state.BreachSince, state.BreachLastAt, state.BreachPoints = now, now, 1
	case now > state.BreachLastAt:
		state.BreachLastAt = now
		state.BreachPoints++
	}
	span := int64(aiops.ColdStartBreachSpan / time.Second)
	if state.BreachPoints < aiops.ColdStartBreachPoints || state.BreachLastAt-state.BreachSince < span {
		return nil
	}
	return &aiops.AnomalyResult{
		EntityKey:      state.EntityKey,
		MetricName:     state.MetricName,
		CurrentValue:   value,
		Baseline:       limit,
		Score:          absoluteBreachScore(value, limit),
		IsAnomaly:      true,
		AbsoluteBreach: true,
		DetectedAt:     now,
	}
}

// sigmoid 归一化函数
// score = 1 / (1 + exp(-k * (deviation - threshold)))
func sigmoid(deviation, threshold, k float64) float64 {
	return 1.0 / (1.0 + math.Exp(-k*(deviation-threshold)))
}
