package aiops

// SubjectEvidence 这一轮主体的判断依据：只按这一轮新到的证据算出的风险。
// SubjectRisk.Evidence 为 nil 时这一轮的证据全部是新的（RFinal 就是依据）
type SubjectEvidence struct {
	// FreshRFinal 去掉这一轮没有新证据的那几项（同一批请求再读到的服务统计）之后的风险；
	// 抬升类的判断（开立、升级、复发、严重度升档）只认它，回落仍按 RFinal（沿用的判定与上一次相同）
	FreshRFinal float64
}

// BasisRFinal 抬升类判断所依据的风险：带了 Evidence 时取只按新证据算的，否则就是 RFinal
func (r *SubjectRisk) BasisRFinal() float64 {
	if r.Evidence != nil {
		return r.Evidence.FreshRFinal
	}
	return r.RFinal
}

// apmServiceMetrics 来自服务统计（Agent 的服务列表那一路）的指标：统计通道与确定性通道各几项
var apmServiceMetrics = map[string]bool{
	"apm_rps":              true,
	"apm_error_rate":       true,
	MetricAPMP99Latency:    true,
	"apm_high_error_rate":  true,
	"apm_high_p99_latency": true,
}

// IsAPMServiceMetric 这项指标来自服务统计
func IsAPMServiceMetric(metric string) bool { return apmServiceMetrics[metric] }
