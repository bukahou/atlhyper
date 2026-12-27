// 各型号接受哪些参数：没登记的一律不发（发了不认的会整次 400）
package anthropic

// lowEffortModels 接受 output_config.effort = "low" 的型号（effort 是 GA 参数，取值 low / medium / high / xhigh / max）。
// 没登记的型号不发：Haiku 4.5、Sonnet 4.5 这类老型号收到 effort 会 400
var lowEffortModels = map[string]bool{
	"claude-haiku-5-5":  true,
	"claude-sonnet-5-6": true,
	"claude-sonnet-5-5": true,
	"claude-sonnet-5":   true,
	"claude-sonnet-4-6": true,
	"claude-opus-5-6":   true,
	"claude-opus-5-5":   true,
	"claude-opus-5":     true,
	"claude-opus-4-8":   true,
	"claude-opus-4-7":   true,
	"claude-opus-4-6":   true,
	"claude-fable-5":    true,
	"claude-fable-5-1":  true,
	"claude-fable-5-2":  true,
}

// forcedToolChoiceModels 接受强制选工具（tool_choice 为 tool）的型号；思考开着时也接受。
// Opus 5.5、Sonnet 5.5、Fable 5.1 / 5.2、Mythos 5.1 / 5.2 对强制选工具直接 400；
// Opus 5.6、Sonnet 5.6 的说明没有写能不能，没登记；没登记的型号按不能强制处理（400 会让整次调用失败）
var forcedToolChoiceModels = map[string]bool{
	"claude-haiku-5-5": true,
	"claude-opus-5":    true,
	"claude-fable-5":   true,
}
