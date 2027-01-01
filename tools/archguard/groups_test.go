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
}

// packageGroups 主控的包归哪一组。左边是 atlhyper_master_v2 下面的文件夹，管它自己与它下面的各层：
//   - 两行都管得到时，写得更长的那一行算数（ai 归 investigate，ai/modeltime 归 shared）
//   - 末尾带 / 的只管它下面的，不管它自己（aiops 归 shared，aiops/ 下面的归 detect）
//
// 最外面的 atlhyper_master_v2 包负责把各组接起来，谁都能用，不在表里。
var packageGroups = map[string]string{
	// shared 谁都能用：共用的类型、代码、纯函数
	"agentsdk/clustertoken": "shared",
	"ai/modeltime":          "shared",
	"ai/toolbase/scrub":     "shared",
	"ai/untrusted":          "shared",
	"aiops":                 "shared",
	"aiops/severity":        "shared",
	"aiops/subject":         "shared",
	"auth/opaquetoken":      "shared",
	"codeframe":             "shared",
	"gateway/clientip":      "shared",
	"goldenfile":            "shared",
	"model":                 "shared",
	"phrases":               "shared",
	"serviceresolve":        "shared",
	"slo":                   "shared",
	"wording":               "shared",

	// store 库与备份
	"backup":   "store",
	"database": "store",

	// middleware 中间件
	"middlewareaccess":   "middleware",
	"middlewarehealth":   "middleware",
	"middlewaretroubles": "middleware",
	"middlewareusers":    "middleware",

	// self 主控自己：配置、自己的遥测与剖析
	"ai/writinglang": "self",
	"config":         "self",
	"selfprofile":    "self",
	"telemetry":      "self",

	// machines 集群外面的机器
	"machines": "machines",

	// services 认出服务，看它的调用、运行时、剖析
	"callgraph":       "services",
	"entrypath":       "services",
	"genai":           "services",
	"profiles":        "services",
	"runtimeview":     "services",
	"serviceidentity": "services",
	"serviceworkload": "services",
	"tracesteps":      "services",

	// onboard 接入
	"conformance": "onboard",
	"envcheck":    "onboard",

	// intake 收站点送来的、存下来
	"agentquery":   "intake",
	"agentsdk":     "intake",
	"apmwindow":    "intake",
	"chainsource":  "intake",
	"clockdiff":    "intake",
	"datahub":      "intake",
	"hourstats":    "intake",
	"mq":           "intake",
	"podmetrics":   "intake",
	"processor":    "intake",
	"service/sync": "intake",

	// detect 检测
	"aiops/":         "detect",
	"alertcond":      "detect",
	"detector":       "detect",
	"errorgroups":    "detect",
	"hosthealth":     "detect",
	"loggap":         "detect",
	"maintenance":    "detect",
	"nodeagents":     "detect",
	"platformhealth": "detect",
	"probes":         "detect",
	"telemetrygap":   "detect",
	"whileblind":     "detect",

	// code 代码仓
	"codechanges": "code",
	"codehost":    "code",
	"codelocate":  "code",
	"github":      "code",

	// notify 通知
	"notifier": "notify",

	// capacity 容量
	"capacity": "capacity",

	// auth 账号与登录
	"auth": "auth",

	// changes 变更
	"changes":        "changes",
	"releasecompare": "changes",

	// investigate 调查与对话
	"ai":             "investigate",
	"aiops/enricher": "investigate",
	"aiops/nextstep": "investigate",
	"mcpserver":      "investigate",

	// commands 命令行
	"accountcommand": "commands",
	"backup/command": "commands",

	// resolve 处理与复盘
	"actions":      "resolve",
	"incidentflow": "resolve",
	"postmortem":   "resolve",

	// api 接口与页面
	"gateway":       "api",
	"insight":       "api",
	"model/convert": "api",
	"service":       "api",
	"webui":         "api",
}
