// atlhyper_master_v2/model/search.go
// ⌘K 搜索（C7）：从快照与事件库里找对象；页面跳转在前端，不进接口
package model

import "errors"

// 搜索结果的种类
const (
	SearchService  = "service"
	SearchPod      = "pod"
	SearchNode     = "node"
	SearchWorkload = "workload"
	SearchIngress  = "ingress"
	SearchIncident = "incident"
	SearchError    = "error" // 一种错误（Entity.ID 是指纹）
	// SearchMiddleware 一套数据库、缓存（Entity.ID 是中间件清单里的编号）
	SearchMiddleware = "middleware"
)

// 搜索词长度、条数
const (
	MaxSearchQuery   = 64
	DefaultSearchMax = 20
	MaxSearchLimit   = 50
)

// ErrSearchQuery 搜索词为空或太长
var ErrSearchQuery = errors.New("搜索词要 1–64 个字")

// SearchEntity 结果指向的对象（前端按 kind 与这里的字段生成地址）
type SearchEntity struct {
	// ResourceKind 工作负载的 K8s 类型（小写：deployment / statefulset / daemonset / cronjob）；其它种类为空串
	ResourceKind string `json:"resourceKind"`
	Namespace    string `json:"namespace"`
	Name         string `json:"name"`
	// ID 事件、错误、中间件的编号；其它种类为空串
	ID string `json:"id"`
}

// SearchSubtitleErrorCall 调用别人出的错、调用者没有 traces.read：第二行只写服务与「调用别人，路径登录后可见」（不带被调的路径）
const SearchSubtitleErrorCall = "errorCall"

// SearchSubtitle 第二行写什么：代码 + 参数（文案由前端按语言出）
type SearchSubtitle struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params"`
}

// SearchHit 一条结果
type SearchHit struct {
	Kind     string         `json:"kind"`
	Entity   SearchEntity   `json:"entity"`
	Label    string         `json:"label"`
	Subtitle SearchSubtitle `json:"subtitle"`
	// Tone 出问题的标出来：crit / warn / 空串（只用对象自己的状态，不另设门槛）
	Tone string `json:"tone"`
}

// SearchResult 搜索结果（按匹配程度排好）
type SearchResult struct {
	Hits []SearchHit `json:"hits"`
	// Truncated 还有更多没列出
	Truncated bool `json:"truncated"`
	// Unavailable 这次没搜到的那几类（读失败）：resources = 集群资源（快照）/ incidents = 事件；其余照常给
	Unavailable []string `json:"unavailable"`
}

// 搜索里可能读不到的几类（SearchResult.Unavailable）
const (
	SearchSourceResources = "resources"
	SearchSourceIncidents = "incidents"
	SearchSourceErrors    = "errors"
)
