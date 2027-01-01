package archguard

// layers 主控各组的上下次序，越靠前越在下面。上面的可以用下面的，反过来不行；同一层的几组互相不用。
var layers = [][]string{
	{"shared"},
	{"store"},
	{"middleware", "self", "machines", "services", "onboard"},
	{"intake"},
	{"detect"},
	{"code", "notify", "capacity"},
	{"auth", "changes"},
	{"investigate", "commands"},
	{"resolve"},
	{"api"},
	{"wiring"},
}

// packageGroups 主控的包归哪一组。左边是 atlhyper_master 下面的文件夹，管它自己与它下面的各层：
//   - 两行都管得到时，写得更长的那一行算数
//   - 末尾带 / 的只管它下面的，不管它自己
//
// 一组一个文件夹，所以一组一行就够。最外面的 atlhyper_master 包负责把各组接起来，谁都能用，不在表里。
var packageGroups = map[string]string{
	"shared":      "shared",      // 谁都能用：共用的类型、代码、纯函数
	"store":       "store",       // 库与备份
	"middleware":  "middleware",  // 中间件
	"self":        "self",        // 主控自己：配置、自己的遥测与剖析
	"machines":    "machines",    // 集群外面的机器
	"services":    "services",    // 认出服务，看它的调用、运行时、剖析
	"onboard":     "onboard",     // 接入
	"intake":      "intake",      // 收站点送来的、存下来
	"detect":      "detect",      // 检测
	"code":        "code",        // 代码仓
	"notify":      "notify",      // 通知
	"capacity":    "capacity",    // 容量
	"auth":        "auth",        // 账号与登录
	"changes":     "changes",     // 变更
	"investigate": "investigate", // 调查与对话
	"commands":    "commands",    // 命令行
	"resolve":     "resolve",     // 处理与复盘
	"api":         "api",         // 接口与页面
	"wiring":      "wiring",      // 启动时把各组接起来：在最上面，哪一组都不能用它，只有最外面的 atlhyper_master 包用
}
