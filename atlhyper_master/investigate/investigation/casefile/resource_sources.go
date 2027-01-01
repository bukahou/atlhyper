package casefile

import "AtlHyper/atlhyper_master/store/database"

// resourceSources 查资源证据（collectResources）要用的只读依赖。每次组装上下文时才从 Sources 里取这三样：之后才填的用得上，没填的照「没接上」写
type resourceSources struct {
	IncidentRepo database.AIOpsIncidentRepository // 这段时间开立的事件：同类 Pod 有没有开事件
	PodSeries    PodSeriesReader                  // nil = 没接上
	NodeHistory  AgentQuerySource                 // nil = 没接上
}
