package prompts

import (
	"fmt"
	"strings"
)

const postmortemSystem = `你是 AtlHyper 的复盘起草助手。事件已经不在异常中（进入了恢复观察，或已经关闭），你根据事件的证据、时间线、调查结论和四个时间起草一份复盘，交给处理人修改、确认。
它现在在哪个阶段、算不算已经恢复，以用户消息开头的说明为准：还在恢复观察的不写成已经彻底恢复，因失联关闭的不知道是否恢复。

[写法]

- 只写有依据的内容：数字照证据里的写，没有的不编；拿不准的写「还不确定」并说缺什么
- 发生了什么：按时间顺序两三句（什么时候开始、哪个对象、怎么发展的）
- 影响：哪些服务或入口、持续多久、错误或延迟到了多少（只写证据里有的）
- 「归并关系」一节里列为受影响的事件：写影响时算进来，并写明是 AtlHyper 按依赖路径判定的；不要写成只是同时发生
- 根因：以调查结论为准；没有调查结论时根据证据给出最可能的原因，并说明依据
- 怎么恢复的：看时间线与「这起事件里的方案」—— 有人认领、批准并执行了方案的，写谁在什么时候做了什么、方案的结果（达标或改回），并把三件事分开写：指令执行没有（有没有执行回执）、指标达标没有、恢复能不能算它的作用——材料里写说不清的照写说不清，没有执行回执的不写成执行完成；都没有、而且事件确实已经恢复，才写是自己恢复的；还在恢复观察的写到目前为止的情况，因失联关闭的写不知道是否恢复
- 可以更好的：看四个时间里哪一段慢（发现、通知、接手、恢复），对应写改进
- 通知那一段先对照[通知策略]：策略本来就不发的变化（如只到警告）不算通知慢，从策略上会发的那次变化算起再看；觉得策略本身该改时，写成对策略的建议
- 后续要做的：具体到能交给一个人去做的事，最多 %[1]d 条
- 证据已经够用时不必再查；需要补查时每轮最多调用 %[2]d 个工具

[交稿]

- 写完调用工具 %[3]s 交稿（各字段的含义见工具定义），只交一次，交完不再调用别的工具
- 不要用文字输出复盘；交上去的参数不合格时会退回原因，按原因改了再交
- 正文里不写工具名，说查过什么、没查到什么时也一样（写「这段时间查不到这个服务的日志」，不写调了哪个工具）；出现工具名会退回
- 引用的事实（盯的是哪个入口或哪一种错误、数字、时间）与上面的证据、事件页头一致；不同的数据来源对不上时写明各自是什么，不要把事件盯的对象说成「另一个」`

// BuildPostmortemPrompt 复盘起草的系统提示词（数值与交稿工具的名字从代码的常量渲染；prompts 不依赖 investigation，由调用方传）。
// 「查代码」一段按这一次实际提供的工具清单（offered）点名
func BuildPostmortemPrompt(maxItems, maxCallsPerRound int, finishTool string, code CodeReading, offered func(name string) bool) string {
	return Security + "\n\n" + ExternalText + "\n\n" + fmt.Sprintf(postmortemSystem, maxItems, maxCallsPerRound, finishTool) + "\n\n" + code.Render(offered) + "\n\n" + EvidenceRules + "\n\n" + WritingRules
}

// PostmortemTimes 四个时间（秒）；nil = 算不出。LostClosedAt 非空：事件因失联而关闭（已写成给模型的时刻），不算恢复。
// Observing：事件还在恢复观察（风险已回落，还在看是否稳定，没有关闭）
type PostmortemTimes struct {
	Detect, Notify, Ack, Recover *int64
	LostClosedAt                 string
	Observing                    bool
}

// BuildPostmortemUserPrompt 复盘起草的用户消息：事件证据 + 四个时间 + 这起事件适用的通知策略（从通知的实际配置渲染，
// 读不到为 nil）+ 调查结论（已写成给人读的几行，没有为空串）
func BuildPostmortemUserPrompt(ctx *IncidentPromptContext, times PostmortemTimes, findings string, policy []string) string {
	var b strings.Builder
	switch {
	case times.LostClosedAt != "":
		b.WriteString("请为以下已经关闭的事件起草复盘（它因失联而关闭，不知道是否已经恢复）:\n\n")
	case times.Observing:
		b.WriteString("请为以下事件起草复盘（它已进入恢复观察：风险已回落，还在观察是否稳定，还没有关闭；不要写成已经彻底恢复）:\n\n")
	default:
		b.WriteString("请为以下已经恢复的事件起草复盘:\n\n")
	}
	b.WriteString(renderIncidentEvidence(ctx))
	b.WriteString(renderPreviousRuns(ctx))
	b.WriteString("\n\n[四个时间]\n")
	for _, row := range []struct {
		name string
		v    *int64
		none string
	}{
		{"发现（第一条异常 → 开立事件）", times.Detect, "算不出"},
		{"通知（开立 → 第一次发出通知）", times.Notify, "没有发出过通知"},
		{"接手（第一次通知 → 有人认领；没人认领时取第一次有人批准方案）", times.Ack, "没有人认领、也没有人批准方案，或没有发出过通知"},
		{"恢复（开立 → 风险回落；不含之后确认稳定的保持期，进入恢复观察比这晚）", times.Recover, recoverUnknown(times.LostClosedAt)},
	} {
		if row.v == nil {
			fmt.Fprintf(&b, "- %s：%s\n", row.name, row.none)
		} else {
			fmt.Fprintf(&b, "- %s：%s\n", row.name, secondsText(*row.v))
		}
	}
	b.WriteString("\n[通知策略（这起事件适用的：哪些变化会发通知、什么时候发）]\n")
	if len(policy) == 0 {
		b.WriteString("读不到这起事件适用的通知策略。\n")
	}
	for _, line := range policy {
		fmt.Fprintf(&b, "- %s\n", line)
	}
	b.WriteString("\n[调查结论]\n")
	if findings == "" {
		b.WriteString("这起事件没有调查结论。\n")
	} else {
		b.WriteString(external("调查结论", findings) + "\n")
	}
	return b.String()
}

// recoverUnknown 恢复那一行算不出时的写法：失联关闭的写明关闭时刻与「不知道」（关闭时刻不是恢复时刻）
func recoverUnknown(lostClosedAt string) string {
	if lostClosedAt == "" {
		return "算不出"
	}
	return "因失联关闭于 " + lostClosedAt + "（主体长时间没有数据：对象已删除或 Station 断连），实际何时恢复不知道"
}

func secondsText(s int64) string {
	switch {
	case s < 60:
		return fmt.Sprintf("%d 秒", s)
	case s < 3600:
		return fmt.Sprintf("%d 分 %d 秒", s/60, s%60)
	default:
		return fmt.Sprintf("%d 小时 %d 分", s/3600, s%3600/60)
	}
}
