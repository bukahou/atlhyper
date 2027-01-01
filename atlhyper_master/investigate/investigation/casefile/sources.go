// Package casefile 给模型写材料：一起事件查齐全部证据（evidence.go），写成后台摘要、深度分析、复盘三处共用的上下文。
// 只读、只写字，不决定要不要查、不存报告；要用的依赖都在 Sources 里，由 investigation 装配
package casefile

import (
	"time"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/objectstate"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/model/testtools"
)

// log 与 investigation 同一个模块名：查一次调查的日志不用看两处
var log = logger.Module("AIOps-Enricher")

// Sources 给模型写材料要用的只读依赖。Enricher 持有这一份：造它时给已经有的，其余由各个 Set* 填（有的在启动之后才填）；
// 没填的各处照「没接上」处理。⛔ 不拷贝一份传出去：后填的会丢
type Sources struct {
	IncidentRepo database.AIOpsIncidentRepository
	ReportRepo   database.AIReportRepository  // 报告持久化（可选）
	Store        datahub.Store                // 数据存储（读取 OTelSnapshot，可选）
	PodSeries    objectstate.PodSeriesReader  // 可选：事件 Pod 的内存曲线进调查上下文
	NodeHistory  objectstate.AgentQuerySource // 可选：调查上下文的节点走势在快照盖不住时经 Agent 查节点历史
	Events       EventHistoryReader           // 持久化 K8s event（可选）
	// TestTools 测试工具名单：调查上下文里去掉名单命名空间的对象；主体在其中的事件不自动调查（空 = 不藏）
	TestTools testtools.List

	// Location 给模型的事件时间按哪个时区写（运维时区，与页面、通知同一个显示时区）；nil = UTC
	Location *time.Location

	// 深度分析的工具授权，由装配方按「谁能看 AI 报告」给：按报告读者的权限（nil = 工具一律拒绝）；AnalysisLevel 是这一级（自动触发时审计里记它）
	AnalysisAllow ai.PermissionCheck
	AnalysisLevel int
	PlanSource    PlanLister               // 可选：事件里的方案（批准、执行与结果）进上下文
	Targets       ConditionTargetDescriber // 可选：条件开的事件，条件盯的对象进上下文
	ProbeTargets  ProbeTargetReader        // 可选：自带检测开的事件，检测目标的探测配置进上下文
	EntryPaths    entrypath.IncidentPaths  // 可选：入口事件从外面到入口经过的组件进上下文
	Platform      PlatformHealthReader     // 可选：节点与入口的事件，集群底层的四行进上下文
	Writing       WritingLanguageSource    // 可选：后台调查与复盘的写作语言（不接按默认语言）
	Links         LinkReader               // 可选：拓扑归并的源头与受影响事件进上下文
	Details       IncidentDetailReader     // 可选：自动深度分析先等一小段，到点据此判断很快自己恢复（不接时不等）
	Tools         ToolInvoker              // 可选：初步看法的材料带上容器上一次运行的日志（last_run_logs.go）
	Code          *codeContext             // 可选：调查上下文的「代码位置」一节与交报告时核对代码位置（不接时没有这一节）
}

// DisplayZone 交给模型的时间用的时区（没设时按 UTC，与上下文的说明一致）
func (src *Sources) DisplayZone() *time.Location {
	if src.Location == nil {
		return time.UTC
	}
	return src.Location
}
