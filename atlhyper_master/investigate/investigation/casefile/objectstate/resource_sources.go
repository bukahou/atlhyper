// Package objectstate 给模型写的材料里「出事的对象现在什么样」那几节：Pod 与 Job 的状态、所在节点与 Pod 自己这段时间的用量、
// 同类的其他 Pod、工作负载现有的配置。只读、只写字；要用的依赖由 casefile 调用时传进来，⛔ 不引用 casefile
package objectstate

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

// log 与 investigation、casefile 同一个模块名：查一次调查的日志不用看几处
var log = logger.Module("AIOps-Enricher")

// ResourceSources 查资源证据（CollectResources）要用的只读依赖。casefile 每次组装上下文时才从 casefile.Sources 里取这三样：之后才填的用得上，没填的照「没接上」写
type ResourceSources struct {
	IncidentRepo database.AIOpsIncidentRepository // 这段时间开立的事件：同类 Pod 有没有开事件
	PodSeries    PodSeriesReader                  // nil = 没接上
	NodeHistory  AgentQuerySource                 // nil = 没接上
}
