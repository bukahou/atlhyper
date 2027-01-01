package prompts

import (
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

// CodeSection 调查上下文里后端定位的那一节的标题（系统提示词按这个名字指它）
const CodeSection = "代码位置（后端定位）"

// CodeReading 深度分析与复盘里「应用自身的问题：查代码」一段要的常量：工具名、上限。
// 由调用方从工具与定位到代码的常量传（prompts 不依赖它们）；工具名经 toolkit.Mention 按这一次实际提供的清单点名
type CodeReading struct {
	ReadFile, History, ReadCommit string // 读文件、修改历史、读一个提交的工具名
	MaxToolCalls                  int    // 一次调查里读代码的工具最多调用几次
	// SubmitTool 交代码位置与修改建议的工具（复盘没有时为空、清单上没有时同样：写进正文）
	SubmitTool         string
	MaxSuggestionLines int // 建议的写法最多几行（只在有交代码两栏的工具时用）
}

// Render 按这一次实际提供的工具清单渲染（offered 为 nil = 一个都没有）；同一份清单每次逐字相同
func (c CodeReading) Render(offered func(name string) bool) string {
	read := toolkit.Mention{Tools: []string{c.ReadFile}, Text: "（%s）", Otherwise: ""}.Render(offered)
	history := toolkit.Mention{Tools: []string{c.History}, Text: "（%s）"}.Render(offered)
	commit := toolkit.Mention{Tools: []string{c.ReadCommit}, Text: "（%s）"}.Render(offered)
	submit := toolkit.Mention{Tools: []string{c.SubmitTool}, Text: "%s"}.Render(offered)
	var b strings.Builder
	b.WriteString("[应用自身的问题：查代码]\n\n")
	b.WriteString("判断是应用自身的问题（异常出自应用代码，而不是资源、依赖、平台或配置）时：\n")
	fmt.Fprintf(&b, "- 先看上下文「%s」一节：后端已按调用栈等把出错的地方对到仓库、提交与行，并给出新引入还是旧问题的判断与依据（那一节不含代码）\n", CodeSection)
	if read != "" {
		fmt.Fprintf(&b, "- 要看代码时按线上那个提交读出错的那几行与调用它的地方%s；必要时看那几行的修改历史%s与改它的提交改了什么%s\n", read, history, commit)
	} else {
		b.WriteString("- 这一次读不了代码：只按那一节给的位置与判断写\n")
	}
	b.WriteString("- 新引入还是旧问题以后端给的判断与依据为准，不要自己推断提交与发布的先后；可以补充你从代码里看到的原因（例如同一调用链上另一个文件刚改过）\n")
	if submit != "" {
		fmt.Fprintf(&b, "- 出错的代码位置与修改建议用 %s 交，先交它再交报告（建议的写法最多 %d 行，是建议、没编译也没测试，只写要改的那几行）\n",
			submit, c.MaxSuggestionLines)
	} else {
		b.WriteString("- 出错的代码位置（仓库路径与行）与修改建议写进正文，不贴大段代码\n")
	}
	b.WriteString("- 没有代码位置、读不到代码时如实写进「还不确定」，不要编造文件或行号\n")
	if read != "" {
		fmt.Fprintf(&b, "- 一次调查里读代码的工具最多调用 %d 次，到了会返回失败；判断不是应用自身的问题时不读代码", c.MaxToolCalls)
	} else {
		b.WriteString("- 判断不是应用自身的问题时不看这一节")
	}
	return b.String()
}
