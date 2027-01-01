package phrases

// 服务自己有问题、又不是变慢（CodeServiceSlow）的两句
const (
	CodeServiceFailing  = "service.failing"  // {p95Ms, errorPct}：请求失败偏多
	CodeServiceAbnormal = "service.abnormal" // {p95Ms, errorPct}：失败、延迟都没偏离，别的不对
)
