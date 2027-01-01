package folderlimit

// crowded 平铺的 Go 文件超过 30 个的文件夹与为什么不拆。写「待拆」的是早晚要分开的
var crowded = map[string]string{
	// 一览表式的：一种东西一个文件，要找哪个直接看文件名，分成几堆反而要先猜在哪一堆
	"atlhyper_master/shared/model":          "一种返回内容一个文件",
	"atlhyper_master/api/convert":           "一种对象的换算一个文件",
	"atlhyper_master/store/database":        "一张表的读写接口一个文件",
	"atlhyper_master/store/database/repo":   "一张表一个文件",
	"atlhyper_master/store/database/sqlite": "一张表一个文件",
	"atlhyper_master/investigate/ai/tools":  "AI 可调用的工具，一个工具一两个文件",
	"atlhyper_station/repository/k8s":       "一种 K8s 对象一个文件",
	"model/cluster":                         "一种 K8s 对象一个文件",
	"model/apm":                             "一种数据一个文件",

	// 拆不开的：里面的文件都围着同一样东西
	"atlhyper_master/shared/aiops":           "大半是一种类型一个文件，检测、调查、方案、通知、页面都在用",
	"atlhyper_master/detect/aiops/core":      "一个引擎走一轮的二十步，有先后；拆成几个包就要把引擎的状态传来传去",
	"atlhyper_master/detect/aiops/sustained": "都围着一个跟踪器与同一份读数",
	"atlhyper_master/resolve/actions":        "一个方案从提出到收尾，都挂在同一个状态推进上",

	// 几件事混在一起的
	"atlhyper_master/api/query":                 "待拆：几个领域的查询混着",
	"atlhyper_master/api/gateway/handler":       "待拆：事件、方案、代码、机器的接口混着",
	"atlhyper_master/investigate/investigation": "待拆：跑调查的、给模型写材料的、各种不查的判断混着",
	"atlhyper_station/repository/ch/query":      "待拆：日志、机器、指标、AI 调用、容量的查询混着",
}

// deep 从程序的文件夹往下超过 4 层的文件夹与理由
var deep = map[string]string{}
