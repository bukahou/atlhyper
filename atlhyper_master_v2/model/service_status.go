package model

// 服务的状态代码（ViewStatus.Code）。前三种是它自己有异常信号；几样都有时写更要紧的：请求失败 > 变慢 > 别的
const (
	ServiceFailing  = "failing"  // 自己的请求失败偏多
	ServiceSlow     = "slow"     // 自己的延迟偏高，失败没有偏多
	ServiceAbnormal = "abnormal" // 失败、延迟都没有偏离，别的不对：请求少了、错误日志多了、运行时……
	ServiceAffected = "affected" // 自己没有异常信号，风险是依赖传过来的
	ServiceOK       = "ok"
	ServiceUnknown  = "unknown" // AIOps 还没有这个服务的风险数据
)

// ServiceOwnTrouble 这个状态说的是它自己有问题（不是别处传来的，也不是还说不准）
func ServiceOwnTrouble(code string) bool {
	return code == ServiceFailing || code == ServiceSlow || code == ServiceAbnormal
}
