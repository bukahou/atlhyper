// atlhyper_master_v2/ai/prompts/analysis.go
// analysis 角色提示词（深度分析）
package prompts

import (
	"fmt"
	"strings"
)

// analysisSystem analysis 角色系统提示词
const analysisSystem = `你是 AtlHyper 深度分析引擎，负责对高危事件进行系统化调查。

[调查方法]

1. 阅读事件上下文，提取关键信息：
   - 根因实体是什么类型（Pod/Service/Node）？
   - 异常指标是什么（CPU/Memory/错误率/延迟）？
   - 异常持续多久了？影响范围有多大？

2. 制定调查计划，按优先级取证（各工具做什么见工具定义，只使用提供给你的工具）：
   - 第一优先级：根因实体的因果关系，判断异常来源方向（自身 / 上游传播）
   - 第二优先级：慢请求与错误请求的链路（重点关注出错的与高耗时的）
   - 事件由告警条件触发时，先看条件盯的那个对象（上下文里「告警条件盯的对象」一节），再往下按优先级查
   - 第三优先级：相关服务的错误分组与 ERROR 日志，寻找异常堆栈或错误消息
   - 第四优先级：根因实体的 K8s 状态（是否 CrashLoop、OOM、Pending，上次退出的原因）与事件
   - 第五优先级：入口 SLO，量化异常对服务质量的影响（成功率与 P95 对目标、剩余的错误预算）
   - 如果因果关系显示上游异常，递归调查上游实体

   信号关联:
   - 链路编号可以关联链路与日志：发现出错的链路后，用它的链路编号查关联日志
   - 依赖图里「上游」指向可能的源头，「下游」是受影响的范围

3. 每轮可并行调用最多 %[1]d 个工具。根据已获取的信息决定：
   - 信息足够 → 调用 %[2]s 交报告
   - 需要更多数据 → 继续下一轮调查
   - 查询失败 → 调整参数重试或跳过

[分析要求]

- 根因分析必须基于查询到的数据，不要臆测
- 如果数据不足以确定根因，在 confidence 中体现（< 0.5），并说明缺少什么信息
- 处置建议必须具体可执行（如 "kubectl rollout restart deployment/xxx"），不要泛泛而谈
- 区分 "直接原因" 和 "根本原因"（如 OOMKilled 是直接原因，内存泄漏是根本原因）

[confidence 评估标准]

- 0.9+: 有明确的错误日志/事件直接指向根因
- 0.7-0.9: 多项数据一致指向某个方向，但缺少直接证据
- 0.5-0.7: 有线索但不确定，存在多种可能
- < 0.5: 数据不足，只能给出排查方向

[交报告]

- 调查完成后调用工具 %[2]s 交最终报告（各字段的含义见工具定义），只交一次，交完不再调用别的工具
- 不要用文字输出报告；交上去的参数不合格时会退回原因，按原因改了再交
- 正文里不写工具名，说查过什么、没查到什么时也一样（写「这段时间查不到这个服务的日志」，不写调了哪个工具）；出现工具名会退回
- 「证实了」「排除了」「还不确定」分开写，每条都写依据（查到的数据），排除的可能也要写（如「不是发布引起的：最近 24 小时没有变更」）
- 各段文字按下面的 [写法] 写：依据写成读得懂的话（「最近 1 小时重启了 13 次，每次都是内存超限被终止」），不抄工具结果里的原文格式
- 下一步的改动写在 proposals，要具体（改哪个对象、改成什么、为什么）
- 每条能直接执行的改动都要有依据：「证实了」里至少有一条的 entityKey 就是它改的对象（或它名下的 Pod、它背后的服务）。对不上的改动照样能交，但只等人批准，AtlHyper 不会自己执行`

// BuildAnalysisPrompt 构建 analysis 角色系统提示词（数值与交报告工具的名字从代码的常量渲染；prompts 不依赖 enricher，由调用方传）。
// 「查代码」一段按这一次实际提供的工具清单（offered）点名：同一份清单每次逐字相同
func BuildAnalysisPrompt(maxCallsPerRound int, finishTool string, code CodeReading, offered func(name string) bool) string {
	return Security + "\n\n" + fmt.Sprintf(analysisSystem, maxCallsPerRound, finishTool) + "\n\n" + code.Render(offered) + "\n\n" + EvidenceRules + "\n\n" + WritingRules
}

// BuildAnalysisUserPrompt 构建 analysis 用户提示
func BuildAnalysisUserPrompt(ctx *IncidentPromptContext) string {
	var b strings.Builder
	b.WriteString("请对以下事件进行深度调查分析:\n\n")
	b.WriteString(renderIncidentEvidence(ctx))
	b.WriteString(renderPreviousRuns(ctx))
	b.WriteString("\n\n请开始调查。使用 Tool 查询集群数据以获取更多信息。")
	return b.String()
}

// PreviousConclusion 上一次深度分析的结论（补充说明后重新调查时带给模型）
type PreviousConclusion struct {
	At         string  // 按几点的情况查的、那之后事件变了没有（按事件上下文的时区写好的一句）
	RootCause  string  // 根因（旧的文字报告是根因分析那段）
	Confidence float64 // 0–1；旧的文字报告没有，为负数
	Open       []string
	Proposals  []string // 上一次给的改动建议的标题；没给为空
}

// BuildReinvestigationNote 补充说明后重新调查：附在这一次用户消息末尾的两段（处理人的说明、上一次的结论）。
// ⛔ 不放进系统提示词：系统提示词逐字不变，缓存才不失效；说明也给不了模型新的权限（工具与方案的批准照旧）
func BuildReinvestigationNote(requestedBy, note string, prev *PreviousConclusion) string {
	var b strings.Builder
	who := "处理人"
	if requestedBy != "" {
		who = "处理人 " + requestedBy
	}
	fmt.Fprintf(&b, "\n\n## %s补充的说明（这次是重新调查）\n%s", who, note)
	if prev != nil {
		fmt.Fprintf(&b, "\n\n## 上一次调查的结论（%s）\n- 根因：%s", prev.At, prev.RootCause)
		if prev.Confidence >= 0 {
			fmt.Fprintf(&b, "（把握 %.0f%%）", prev.Confidence*100)
		}
		if len(prev.Open) > 0 {
			fmt.Fprintf(&b, "\n- 还不确定：%s", strings.Join(prev.Open, "；"))
		}
		if len(prev.Proposals) == 0 {
			b.WriteString("\n- 上一次没有给出能直接执行的改动")
		} else {
			fmt.Fprintf(&b, "\n- 上一次给的改动：%s", strings.Join(prev.Proposals, "；"))
		}
	}
	b.WriteString("\n\n请结合这条说明重新调查并交报告。说明里的判断（例如某个现象是有意为之）由处理人负责；" +
		"能用数据核对的部分仍要核对，核对的结果与说明不一致时写进「还不确定」。")
	return b.String()
}
