// burnrate.go 燃烧率与错误预算
//
// 燃烧率是 SLO 面板里唯一能跨服务横向比较的指标：
// 一个目标 99.9% 的服务错 0.05%，和一个目标 99% 的服务错 0.05%，
// 原始错误率一样，但前者只烧了半格预算、后者连零头都算不上。
// 归一化之后「谁最危险」才有意义。
//
// 参考 Google SRE Workbook《Alerting on SLOs》的多窗口多燃烧率模型。
package slo

import (
	"math"
	"math/big"
	"strconv"
	"time"

	slomodel "AtlHyper/model_v3/slo"
)

// maxBurnRate 目标定为 100%（没有错误预算）时的燃烧率上限。
// 数学上应该是 +Inf，但那会让 JSON 序列化和前端进度条都出问题，
// 用一个明确大于所有告警阈值的有限值代替。
const maxBurnRate = 999

// 多窗口阈值。来自 Google SRE Workbook 的推荐值：
// 1h 超 14.4× 意味着 1 小时烧掉 2% 的月度预算，该立刻呼叫；
// 3d 超 1× 只是说明照这个速度会超支，放周会上看即可。
var burnRateThresholds = map[string]float64{
	"1h":  14.4,
	"6h":  6,
	"24h": 3,
	"3d":  1,
}

// BurnRateWindows 算燃烧率的四个窗口，顺序即展示顺序（短窗口在前，越靠前越紧急）
var BurnRateWindows = []string{"1h", "6h", "24h", "3d"}

// ExhaustWindow 估「多久用完」用哪个窗口的燃烧率：不长于目标窗口的最长一档（7 天目标用 3d，1 天目标用 24h）。
// 剩余预算按目标窗口算，燃烧率也只看目标窗口以内的一段，分子分母同一个口径；目标窗口比最短一档还短时 ok = false
func ExhaustWindow(targetDays int) (window string, ok bool) {
	limit := time.Duration(targetDays) * 24 * time.Hour
	for _, w := range BurnRateWindows {
		if slomodel.WindowDuration(w) <= limit {
			window, ok = w, true
		}
	}
	return window, ok
}

// BurnRateWindow 一个窗口的燃烧率判定结果
type BurnRateWindow struct {
	Window    string  `json:"window"`
	Rate      float64 `json:"rate"`
	Threshold float64 `json:"threshold"`
	Status    string  `json:"status"` // good / warn / crit
}

// ErrorBudget 错误预算（事件计数口径）
//
// 用「允许错 7 个，已经错了 1 个」而不是「剩余 85.7%」——
// 后者在低流量时极具误导性：总共 10 个请求错了 1 个，百分比很难看，
// 但实际上什么都没发生。分子分母摆出来，读的人自己能判断。
type ErrorBudget struct {
	AllowedEvents  int64   `json:"allowedEvents"`
	ConsumedEvents int64   `json:"consumedEvents"`
	RemainingPct   float64 `json:"remainingPct"`
}

// BurnRateOfCounts 燃烧率 = 实际错误率 ÷ 允许错误率，按次数与目标的十进制写法精确算（见 burnRateRat），只在返回时换成浮点。
// targetAvailability 是百分数（如 99.5 表示 99.5%）
func BurnRateOfCounts(totalRequests, badRequests int64, targetAvailability float64) float64 {
	f, _ := burnRateRat(totalRequests, badRequests, targetAvailability).Float64()
	return f
}

// burnRateRat 燃烧率的精确值：错误 × 100 ÷ (请求 × (100 − 目标))，目标按十进制写法（浮点里 100 − 99.9 不是 0.1，
// 恰好等于门槛的会算成略大于门槛）。没有请求或没有错误时为 0；目标 100%（没有预算可烧）有错时、超过上限时取 maxBurnRate。
// 错误数比请求数还多（数据不一致）时照算，不截断
func burnRateRat(totalRequests, badRequests int64, targetAvailability float64) *big.Rat {
	if totalRequests <= 0 || badRequests <= 0 {
		return new(big.Rat)
	}
	capped := big.NewRat(maxBurnRate, 1)
	allowed, ok := allowedPct(targetAvailability)
	if !ok || allowed.Sign() <= 0 {
		return capped
	}
	rate := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(badRequests), big.NewInt(100)), big.NewInt(totalRequests))
	rate.Quo(rate, allowed)
	if rate.Cmp(capped) > 0 {
		return capped
	}
	return rate
}

// allowedPct 允许出错的百分数 100 − 目标，按目标的十进制写法精确表示；目标写不成十进制数（非有限值）时 ok = false
func allowedPct(targetAvailability float64) (*big.Rat, bool) {
	target, ok := decimalRat(targetAvailability)
	if !ok {
		return nil, false
	}
	return new(big.Rat).Sub(big.NewRat(100, 1), target), true
}

// decimalRat 浮点数按它最短的十进制写法（如 99.9、14.4）表示成有理数
func decimalRat(v float64) (*big.Rat, bool) {
	return new(big.Rat).SetString(strconv.FormatFloat(v, 'f', -1, 64))
}

// CalculateErrorBudget 按事件计数算预算。
// totalRequests 为 0 时返回满预算 —— 没有流量不等于出了问题。
func CalculateErrorBudget(totalRequests, badRequests int64, targetAvailability float64) ErrorBudget {
	allowed := allowedBadEvents(totalRequests, targetAvailability)

	b := ErrorBudget{
		AllowedEvents:  allowed,
		ConsumedEvents: badRequests,
		RemainingPct:   100,
	}
	if allowed <= 0 {
		// 流量太少还凑不满一个允许出错的名额：此时没错就是满预算，
		// 有错就是超支 —— 但别把它算成 -100%，低流量下一个错误不代表服务坏了。
		if badRequests > 0 {
			b.RemainingPct = 0
		}
		return b
	}

	remaining := float64(allowed-badRequests) / float64(allowed) * 100
	if remaining < -100 {
		remaining = -100 // 显示下限，否则进度条没法画；真实计数保留在 ConsumedEvents
	}
	b.RemainingPct = remaining
	return b
}

// allowedBadEvents 允许出错的次数：floor(请求数 × (100 − 目标) / 100)，按目标的十进制写法精确计算。
// 浮点里 100 − 99.9 = 0.0999…，直接相乘再向下取整会在整数边界少一次（1,000 次请求得 0、10,000 次得 9）
func allowedBadEvents(totalRequests int64, targetAvailability float64) int64 {
	if totalRequests <= 0 {
		return 0
	}
	allowed, ok := allowedPct(targetAvailability)
	if !ok || allowed.Sign() <= 0 {
		return 0
	}
	hundred := big.NewRat(100, 1)
	allowed.Mul(allowed, new(big.Rat).SetInt64(totalRequests))
	allowed.Quo(allowed, hundred)
	// 非负有理数：分子整除分母即向下取整
	return new(big.Int).Quo(allowed.Num(), allowed.Denom()).Int64()
}

// burnRateStatus 按窗口阈值判定：严格大于阈值才算（恰好等于是 good），精确值与阈值的十进制写法比。
// 1h 窗口只有 crit 一档（超了就该呼叫），其余窗口超阈值算 warn。
func burnRateStatus(window string, rate *big.Rat) string {
	threshold, ok := burnRateThresholds[window]
	if !ok {
		return "good"
	}
	if t, ok := decimalRat(threshold); !ok || rate.Cmp(t) <= 0 {
		return "good"
	}
	if window == "1h" {
		return "crit"
	}
	return "warn"
}

// BuildBurnRateWindow 组装单个窗口的判定结果：按这一档的请求数与错误数精确判，燃烧率只在输出时取两位小数
func BuildBurnRateWindow(window string, totalRequests, badRequests int64, targetAvailability float64) BurnRateWindow {
	rate := burnRateRat(totalRequests, badRequests, targetAvailability)
	f, _ := rate.Float64()
	return BurnRateWindow{
		Window:    window,
		Rate:      round2(f),
		Threshold: burnRateThresholds[window],
		Status:    burnRateStatus(window, rate),
	}
}

// EstimateExhaustHours 按当前燃烧率，剩余预算还能撑多少小时（剩余与燃烧率都按目标窗口的预算算）。
// 只有在烧（燃烧率 > 1：比目标允许的快）且还有剩余时 ok = true；已经用完、没在烧时不给（⛔ 不用 0 表示）
func EstimateExhaustHours(remainingPct, burnRate float64, windowDays int) (hours float64, ok bool) {
	if remainingPct <= 0 || burnRate <= 1 || windowDays <= 0 {
		return 0, false
	}
	windowHours := float64(windowDays) * 24
	return round2(windowHours * (remainingPct / 100) / burnRate), true
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
