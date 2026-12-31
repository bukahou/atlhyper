package model

// MiddlewareAccess 一套要只读账号才看得到自己的数的怎么给：每一步都写好了，照着抄。里面只有占位的密码
type MiddlewareAccess struct {
	// Mounted 为假：Station 的清单里没有挂放账号的那个 Secret，要先换成新的安装包；这时没有 Steps
	Mounted bool                  `json:"mounted"`
	Keys    []MiddlewareAccessKey `json:"keys"`
	// Placeholder 几步里占着密码位置的那个词
	Placeholder string `json:"placeholder"`
	// Encrypted 它只接受加密的连接时，放进 Secret 的命令里要多加的那几个参数；没有 Steps 时为空串
	Encrypted string                 `json:"encrypted"`
	Steps     []MiddlewareAccessStep `json:"steps"` // 照先后
}

// MiddlewareAccessKey 在 Secret 里的一份：键的前半段，与已经放了的哪里不对（model_v3/middleware 的 Account*），没有不对为空串。
// 主从是两个工作负载的一套有两份
type MiddlewareAccessKey struct {
	Key     string `json:"key"`
	Problem string `json:"problem"`
}

// MiddlewareAccessStepCode 是哪一步
type MiddlewareAccessStepCode string

const (
	MiddlewareAccessCreate  MiddlewareAccessStepCode = "create"  // 在它自己里面建只读账号
	MiddlewareAccessPut     MiddlewareAccessStepCode = "put"     // 放进 Station 那个命名空间的 Secret
	MiddlewareAccessRestart MiddlewareAccessStepCode = "restart" // 重启 Station
)

// MiddlewareAccessStep 一步要执行的
type MiddlewareAccessStep struct {
	Code MiddlewareAccessStepCode `json:"code"`
	Text string                   `json:"text"`
}
