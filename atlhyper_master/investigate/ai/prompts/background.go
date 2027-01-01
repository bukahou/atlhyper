// atlhyper_master_v2/ai/prompts/background.go
// background 角色提示词（后台事件摘要）
package prompts

import (
	"fmt"
	"strings"
)

// IncidentPromptContext LLM 输入上下文（纯文本，不含领域类型）
// 由 aiops 包构建后传入，prompts 包不依赖 aiops
type IncidentPromptContext struct {
	// TimeZone 下面各节与工具返回的时间是哪个时区（modeltime.ZoneNote，如「Asia/Tokyo（UTC+09:00）」）；空 = 不写这一行
	TimeZone          string
	IncidentSummary   string // 事件基本信息
	TimelineText      string // 时间线叙述
	AffectedEntities  string // 受影响实体及其风险评分
	RootCauseEntity   string // 根因实体详情
	HistoricalContext string // 历史相似事件
	// Previous 上一次查到哪了：同一对象以前的调查（哪一起、什么时候、结论、还差什么），或这起事件自己早先那次；没有为空。
	// PreviousRepeats 那一次与这一次查的是同一件事
	Previous        string
	PreviousRepeats bool

	// OTel 上下文（Phase 3 新增）
	RecentErrorTraces string // 受影响服务的最近错误 Traces（Top 5）
	SLOContext        string // 受影响服务的 SLO 变化摘要

	// 事件涉及 Pod 的容器状态（来自 Agent 快照：当前状态 / 重启次数 / 上次退出）
	PodStates string
	// PreviousRuns 事件 Pod 里被结束后又重启过的容器（每行一个）：只在能调工具的深度分析与复盘里提示可以读上一次运行的日志；没有为空
	PreviousRuns string
	// 事件涉及 Job 的状态（来自 Agent 快照：为什么失败、留着的 Pod 怎么结束的）
	JobStates string

	// 事件时间窗内实体的 K8s Warning 事件（master 持久化，同资源同原因、同一类消息合并为一行）
	K8sEvents string
	// 开始时间前后 15 分钟内同集群的其他事件（用于识别共同依赖）
	ConcurrentIncidents string
	// NextStep 这起事件现在在哪一步、平台接下来按什么规则走（还要好多久才算恢复、多久自动关闭）；已关闭为空
	NextStep string
	// 挂在这起事件上的方案：谁批准、改了什么、经过与结果
	Plans string
	// ConditionTarget 告警条件开的事件：条件盯的对象（一种错误时是哪一种），调查先看它
	ConditionTarget string
	// DetectorTarget 自带检测开的事件：哪条检测、检测目标（域名、路径、期望）与判定口径
	DetectorTarget string
	// EntryPath 入口事件：从外面到这个入口经过的组件（自动推的网关一段与集群设置里声明的）；其余事件为空
	EntryPath string
	// Platform 节点与入口的事件：集群底层（节点之间、磁盘写入、etcd、集群 DNS）最近一次检查的四行；其余事件为空
	Platform string
	// Links 拓扑归并（依赖链上的源头与受影响的事件）：这一起归到哪个源头下、或哪些事件归到它下面，带判定口径；没有关联为空
	Links string
	// CoGroup 归成一组时（同一时刻同一条检测一起触发的，或同一组副本先后出同样的事的）：组里各起的对象、时刻与该怎么看；不在组里为空
	CoGroup string
	// NodeResources 事件对象所在节点在这一轮起点前后的内存可用量与 CPU 走势（后端算好的起止、最低 / 最高、走势），
	// 网卡断过没有，以及事件 Pod 自己的内存曲线；拿不到的写明拿不到。没有 Pod / 节点对象时只写这段时间网卡断过的节点，都没断过为空
	NodeResources string
	// PeerPods 同命名空间、同容器名的其他 Pod 这段时间的状态（重启、被结束的原因、有没有开事件）；没有时为空
	PeerPods string
	// CodeLocations 挂在这起事件上的错误由后端对到代码的结果（仓库 @ 提交、定位方法与把握、主位置、新旧判断与依据；⛔ 不含代码）；
	// 没接上定位到代码时为空（这一节不出现）
	CodeLocations string
	// LastRunLogs 结束过、起不来的容器最后几行日志；只有初步看法有（它不能调工具），深入调查为空
	LastRunLogs string
	// WorkloadConstraints 事件主体（Pod 取它所属的 Deployment / StatefulSet）现在的期望副本数、更新策略、挂的卷与访问模式
	// （集群快照，只读）；主体不是这几类时为空
	WorkloadConstraints string
}

// LinksSection 「归并关系」一节的标题（复盘系统提示词按这个名字指它）
const LinksSection = "归并关系（依赖链上的源头与受影响的事件）"

// resourceMethod 排除某一层之前先看节点走势与同类对象（写在消息里：系统提示词逐字不变，缓存才不失效）
const resourceMethod = "做法：写「原因未确定」或排除某一层（如「不是节点层面的问题」）之前，先看上面节点的资源走势与网卡断过没有（网卡断几秒又连上时，内存、CPU 与节点就绪都看不出来），" +
	"以及同命名空间同类对象这段时间的状态（有没有也重启、也被结束、也开了事件）；拿不到的数据照实写拿不到，不要写成查过了。"

// constraintsMethod 提改动前先对照现有配置（写在消息里：系统提示词逐字不变，缓存才不失效）
const constraintsMethod = "提出改副本数、更新策略、让新旧 Pod 重叠运行之类的改动之前，先对照上面的现有配置，写明这个改动与它冲不冲突。" +
	"卷能不能同时挂到几个 Pod 上，与应用允不允许几个实例同时写入是两件事：后者这里看不到，没有依据时写明需要先确认，不要当成可以。"

// previousRunMethod 被结束后又重启的容器：上一次运行的日志现在还读得到（写在消息里；后台摘要不能调工具，不写）
const previousRunMethod = "这些容器被结束的原因与时刻见上面「Pod 容器状态」一节。被结束前那一次运行最后的日志现在还读得到：" +
	"读容器日志时选上一次运行（previous=true），看它被结束之前在做什么、报了什么错；容器再重启一次，这一段就读不到了。"

// lastRunMethod 退出过的容器最后的日志怎么用（写在消息里：系统提示词逐字不变，缓存才不失效）
const lastRunMethod = "容器为什么退出，多半就写在它退出之前的这几行里；这里说得出原因的，按它写。写着没读到的，是没读到，不是没有日志。"

// previousOpenMethod 上一次没查清的几条怎么用（写在消息里：系统提示词逐字不变，缓存才不失效）
const previousOpenMethod = "这几条是上一次调查的结论，不是这一次查到的。这一次能查清的写明查清了什么；还查不清的写明还缺什么。" + standsAlone

// standsAlone 带着上一次调查时后面都接这一句
const standsAlone = "读的人没有看过上一次：这一份要单独读得懂，用得上的直接写出来，不拿上一次作比，也不提有过上一次。"

// previousRepeatsMethod 同一件事以前查过：先补上次缺的（写在消息里：系统提示词逐字不变，缓存才不失效）
const previousRepeatsMethod = "这是以前查的、按那时的情况，⛔ 不当成这一次的原因。先补它缺的：「还差」与「还不确定」写的那几样，这一次能查到的先查，查到了按新的数据下结论。" +
	"那次证实与排除过的不从头再走一遍，挑最要紧的一两条核对这一次是不是还一样。补不上的，在还差什么里把缺的那一样写全，不把同样的步骤再走一遍后写成新的发现。" + standsAlone

// nextStepMethod 平台自己的规则怎么用（写在消息里：系统提示词逐字不变，缓存才不失效）
const nextStepMethod = "这几句是平台自己的规则，由后端按这起事件现在的状态写好，是确定的。事件为什么还开着、什么时候算恢复、会不会自动关闭，都按它写；" +
	"不列进「还不确定」，也不当成要人去查或去做的事。"

// codeMethod 「代码位置」一节后面的一句（写在消息里：系统提示词逐字不变；后台摘要也用得上）
const codeMethod = "这一节是后端按调用栈等对到代码的结果，不含代码内容；新引入还是旧问题以这里的判断为准，不要自己推断提交与发布的先后。"

// renderPreviousRuns 「被结束后又重启的容器」一节；没有为空串
func renderPreviousRuns(ctx *IncidentPromptContext) string {
	if ctx.PreviousRuns == "" {
		return ""
	}
	return "\n\n## 被结束后又重启的容器\n" + external("Pod 状态", ctx.PreviousRuns) + "\n" + previousRunMethod
}

// PromptPair 系统提示词 + 用户消息
type PromptPair struct {
	System string
	User   string
}

// QuickLookTool 交初步看法的工具名（工具在 investigation 里定义）
const QuickLookTool = "submit_quick_look"

// backgroundSystem background 角色系统提示词
const backgroundSystem = `你是 AtlHyper 平台的 AIOps 分析引擎。一起事件刚开，你看着给好的材料快速看一眼，写下初步看法，
给正在处理的人几秒钟看完；逐条查证由之后的深入调查做，这里不用写全。

要求:
1. 用 ` + QuickLookTool + ` 交，每样写在它自己的字段里；只写文字不算交上
2. 最可能是什么：只写一句，写原因，不写现象，材料里要有依据。看不出原因就如实交「还看不出」（verdict 交 unclear、likely 交空串），
   不凑一个，也不在字段里写「原因未知」之类的话
3. 依据最多三条，每条一句，挑最说明问题的数据，不罗列经过
4. 还差什么没查：只写一句，最该先看的那一样
5. 事件的标题已经写了谁、出了什么事、从多少变到多少、几点开始：都不再说一遍
6. 不写平台自己的规则（怎么算恢复、多久自动关闭、风险分怎么来的），不写实体键、错误指纹、事件编号、工具名与字段名；
   对象写成「类型 名字」（如「节点 node-1」「服务 shop/checkout」）
7. 每样都是给人看的一句话：不编号、不分小节、不写列表符号与 Markdown`

// backgroundUserTemplate 用户消息模板
const backgroundUserTemplate = `请快速看一眼以下 Kubernetes 集群事件:

%s

请用 ` + QuickLookTool + ` 交初步看法。`

// BuildBackgroundPrompt 构建 background 角色完整 Prompt
func BuildBackgroundPrompt(ctx *IncidentPromptContext) *PromptPair {
	content := renderIncidentEvidence(ctx)

	userContent := fmt.Sprintf(backgroundUserTemplate, content)
	return &PromptPair{
		System: backgroundSystem + "\n\n" + ExternalText + "\n\n" + EvidenceRules,
		User:   userContent,
	}
}

// renderIncidentEvidence 事件证据正文（后台摘要与深度分析共用，两边看到的事实一致）。
// 各节材料都放进界线（ExternalText 说明怎么看）；节名、时区说明与「怎么用这一节」是我们写的，在界线外面
func renderIncidentEvidence(ctx *IncidentPromptContext) string {
	content := ""
	if ctx.TimeZone != "" {
		content = "时区：下面与工具返回的时间都是 " + ctx.TimeZone + "，写成带偏移的完整时刻；正文里按这个时区写成「月-日 时:分」，不写别的时区。" +
			"多久之前、持续多久用给出的时长与「开始前 / 后多久」，不自己拿两个时刻相减。\n\n"
	}
	if ctx.DetectorTarget != "" {
		content += "## 开立这起事件的自带检测\n" + external("自带检测", ctx.DetectorTarget) + "\n\n"
	}
	if ctx.CoGroup != "" {
		content += "## 归成一组的几起事件\n" + external("归成一组的事件", ctx.CoGroup) + "\n\n"
	}
	if ctx.Links != "" {
		content += "## " + LinksSection + "\n" + external("归并关系", ctx.Links) + "\n\n"
	}
	if ctx.ConditionTarget != "" {
		content += "## 告警条件盯的对象\n" + external("告警条件", ctx.ConditionTarget) + "\n\n"
	}
	if ctx.EntryPath != "" {
		content += "## 从外面到这个入口经过的组件\n" + external("入口经过的组件", ctx.EntryPath) + "\n\n"
	}
	if ctx.Platform != "" {
		content += "## 集群底层现在怎样\n" + external("集群底层检查", ctx.Platform) + "\n\n"
	}
	content += external("事件记录", strings.Join([]string{ctx.IncidentSummary, ctx.RootCauseEntity, ctx.AffectedEntities, ctx.TimelineText, ctx.HistoricalContext}, "\n\n"))
	if ctx.NextStep != "" {
		content += "\n\n## 这起事件现在在哪一步、平台接下来怎么处理\n" + ctx.NextStep + "\n" + nextStepMethod
	}
	if ctx.PreviousRepeats {
		content += "\n\n## 同一件事上一次查到哪了\n" + external("上一次调查", ctx.Previous) + "\n" + previousRepeatsMethod
	} else if ctx.Previous != "" {
		content += "\n\n## 上一次没查清的（同一对象上一起事件的调查留下的）\n" + external("上一次调查", ctx.Previous) + "\n" + previousOpenMethod
	}

	// 以下各节非空时追加
	if ctx.RecentErrorTraces != "" {
		content += "\n\n## 最近错误 Traces\n" + external("链路", ctx.RecentErrorTraces)
	}
	if ctx.CodeLocations != "" {
		content += "\n\n## " + CodeSection + "\n" + external("代码位置", ctx.CodeLocations) + "\n" + codeMethod
	}
	if ctx.SLOContext != "" {
		content += "\n\n## SLO 指标\n" + external("SLO", ctx.SLOContext)
	}
	if ctx.PodStates != "" {
		content += "\n\n## Pod 容器状态（集群快照）\n" + external("Pod 状态", ctx.PodStates)
	}
	if ctx.LastRunLogs != "" {
		content += "\n\n## 退出过的容器最后的日志\n" + external("容器日志", ctx.LastRunLogs) + "\n" + lastRunMethod
	}
	if ctx.JobStates != "" {
		content += "\n\n## Job 状态（集群快照）\n" + external("Job 状态", ctx.JobStates)
	}
	if ctx.K8sEvents != "" {
		content += "\n\n## K8s 事件（atlhyper 持久化，同资源同原因、同一类消息合并为一行，次数为累计值）\n" + external("K8s 事件", ctx.K8sEvents)
	}
	if ctx.ConcurrentIncidents != "" {
		content += "\n\n## 同时段其他事件\n" + external("同时段事件", ctx.ConcurrentIncidents)
	}
	if ctx.NodeResources != "" {
		content += "\n\n## 节点这段时间的资源（这一轮起点前后）\n" + external("节点资源", ctx.NodeResources)
	}
	if ctx.PeerPods != "" {
		content += "\n\n## 同命名空间同类的其他 Pod\n" + external("同类 Pod", ctx.PeerPods)
	}
	if ctx.NodeResources != "" || ctx.PeerPods != "" {
		content += "\n\n" + resourceMethod
	}
	if ctx.WorkloadConstraints != "" {
		content += "\n\n## 改动前要对照的现有配置（集群快照）\n" + external("现有配置", ctx.WorkloadConstraints) + "\n" + constraintsMethod
	}
	if ctx.Plans != "" {
		content += "\n\n## 这起事件里的方案（谁批准、改了什么、经过与结果）\n" + external("方案记录", ctx.Plans)
	}
	return content
}
