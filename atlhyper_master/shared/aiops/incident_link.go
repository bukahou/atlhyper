// incident_link.go 事件之间的关联：按拓扑归并的依据路径、关联两端的摘要，与同一对象前后相接的另一起。

package aiops

import "time"

// ==================== 拓扑归并 ====================

// LinkPathStep 归组依据路径上的一步：从受影响事件的成员沿依赖走到源头事件的成员
type LinkPathStep struct {
	EntityKey string `json:"entityKey"`
	Edge      string `json:"edge"` // 到达这一步经过的边：""（起点）/ calls / selects / runs_on / routes_to / logs_from
	// Name、Environment 显示用（EntityLabel）：读出时按 EntityKey 填，不依赖库里存的
	Name        string `json:"name"`
	Environment string `json:"environment"`
	// Type 对象的类型：整个集群的错误日志（logs）没有自己的名字，页面按类型写
	Type string `json:"type"`
}

// LabelPath 按各步的实体键填上显示用的名字与环境（就地改）
func LabelPath(path []LinkPathStep) {
	for i := range path {
		path[i].Name, path[i].Environment = EntityLabel(path[i].EntityKey)
		path[i].Type = ExtractEntityType(path[i].EntityKey)
	}
}

// RootLongBefore 比源头晚这么久以上才坏的，自己也通知。一件事往外扩散，先后多半在十来分钟以内；隔了十五分钟以上，
// 源头那条通知早已看过、处理过，后来又坏了什么不在里面，就算真是同一个原因也值得再说一声
const RootLongBefore = 15 * time.Minute

// IncidentLink 受影响事件归到源头事件
type IncidentLink struct {
	ClusterID      string `json:"clusterId"`
	IncidentID     string `json:"incidentId"`     // 受影响事件
	Subject        string `json:"subject"`        // 受影响事件的主体（通知里列影响范围用）
	RootIncidentID string `json:"rootIncidentId"` // 源头事件；空 = 解除关联
	// NearIncidentID 源头早就开着（RootLongBefore 以上）时，与它前后脚坏的那个上游；没有为空。只给通知用，不落库
	NearIncidentID string         `json:"-"`
	Path           []LinkPathStep `json:"path"`
	At             time.Time      `json:"at"`
}

// IncidentLinkRef 关联另一端的事件摘要
type IncidentLinkRef struct {
	IncidentID       string         `json:"incidentId"`
	Subject          string         `json:"subject"`
	SubjectType      string         `json:"subjectType"`
	SubjectNamespace string         `json:"subjectNamespace"`
	SubjectName      string         `json:"subjectName"`
	State            EntityState    `json:"state"`
	Severity         string         `json:"severity"`
	Path             []LinkPathStep `json:"path,omitempty"`     // 详情里给：从受影响事件走到源头的依赖路径
	LinkedAt         *time.Time     `json:"linkedAt,omitempty"` // 详情里给
	// StartedAt、RootCause 那一起的开始与根因实体（根因实体只给故障链画那一行用，不进接口）
	StartedAt time.Time `json:"startedAt"`
	RootCause string    `json:"-"`
	// EndedAt 异常结束的时刻；还在异常中、不知道何时结束为 nil（不进接口）
	EndedAt *time.Time `json:"-"`
	// What 出了什么事；没有记下的旧事件为 null
	What *IncidentWhat `json:"what"`
	// Detector 自带检测开立的：哪一项、哪个网址（没存下「出了什么事」的旧事件按证据写时要它，不进接口）
	Detector *IncidentDetector `json:"-"`
	// Onset 那一起的根因实体的信号开始变坏的时刻（与故障链上源头一环同一种时刻；查询层补，取不到为零值，不进接口）
	Onset time.Time `json:"-"`
	// Recurrence 那一起恢复后又出过几次问题；Segments 出过不止一次时真的坏着的各段（查询层补，取不到、只坏过一次的为空）。都不进接口
	Recurrence int               `json:"-"`
	Segments   []IncidentSegment `json:"-"`
}

// IncidentNeighbor 同一对象前后相接的另一起（恢复后稳定够久又出问题另开的）：编号与起止
type IncidentNeighbor struct {
	ID        string     `json:"id"`
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt"` // 异常结束（最后一次进入恢复观察）的时刻；还在异常中为 null
	// GapSeconds 两起之间稳定了多久：前一起恢复 → 后一起开始（前一起没记下恢复时刻时为 null）
	GapSeconds *int64 `json:"gapSeconds"`
}
