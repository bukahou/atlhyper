package model

// TraceSteps 一条链路画给人看的样子：每一步是谁做的、花了多久，时间花在哪几个服务，请求经过了谁
type TraceSteps struct {
	// Services 这条链路里的服务，花时间多的在前
	Services []TraceService `json:"services"`
	Steps    []TraceStep    `json:"steps"`
	// Runs 同一层挨着的、同一种小调用，页面收成一行「×N」
	Runs []TraceRun `json:"runs"`
	// Others 不在最费时的那条路上的（TraceStep.OnSlowPath 为假的）有几步、自己一共花了多久
	Others TraceOthers `json:"others"`
	Path   TracePath   `json:"path"`
}

// TraceService 一个服务在这条链路里花的时间：它的各步自己花的（减去里面各步盖住的），等数据库、等外面的也算它的
type TraceService struct {
	Name        string  `json:"name"`
	Namespace   string  `json:"namespace"`
	Environment string  `json:"environment"`
	Ms          float64 `json:"ms"`
	// Pct 占各服务加起来的百分之几（同时进行的各算各的）
	Pct float64 `json:"pct"`
	// Mostly 主要花在哪：TraceMostly*；没有哪一样过半时为空串
	Mostly string `json:"mostly"`
}

// 一个服务的时间主要花在哪（TraceService.Mostly）
const (
	TraceMostlyDatabase = "database"
	TraceMostlyExternal = "external"
	TraceMostlyOwn      = "own"
)

// 一步是什么（TraceStep.Kind）
const (
	TraceStepService  = "service"  // 一个服务收下的请求：被别人调用，或是入口
	TraceStepInternal = "internal" // 服务自己里面的一段
	TraceStepDatabase = "database" // 查数据库、读写缓存
	TraceStepExternal = "external" // 调了一个没有自己记录的对方
)

// TraceStep 瀑布图上的一行
type TraceStep struct {
	// ID 这一步的段（两边各记了一段的是被调方那一段）；CallerID 调用方那一段，没有为空串
	ID       string `json:"id"`
	CallerID string `json:"callerId"`
	Depth    int    `json:"depth"`
	Kind     string `json:"kind"`
	// Service 是谁做的（Services 里的第几个）；查数据库、调外面的是发起它的那个服务
	Service int `json:"service"`
	// Target 数据库的种类，或外面的对方；其余为空串。Mark 数据库图标里的字
	Target string `json:"target"`
	Mark   string `json:"mark"`
	// Text 做了什么，写短的；FullText 完整的
	Text     string `json:"text"`
	FullText string `json:"fullText"`
	// OffsetMs、DurationMs 条画在哪：两边各记了一段的按调用方等了多久
	OffsetMs   float64 `json:"offsetMs"`
	DurationMs float64 `json:"durationMs"`
	// CalleeMs 两边各记了一段时，被调方自己记的耗时；其余为 null
	CalleeMs   *float64 `json:"calleeMs"`
	Failed     bool     `json:"failed"`
	Slowest    bool     `json:"slowest"`
	OnSlowPath bool     `json:"onSlowPath"`
}

// TraceRun 收成一行的几步：从 First 起连着的 Count 步
type TraceRun struct {
	First string `json:"first"`
	Count int    `json:"count"`
	Text  string `json:"text"`
	// ElapsedMs 从第一步开始到最后结束的那一步结束
	ElapsedMs float64 `json:"elapsedMs"`
}

// TraceOthers 最费时的那条路以外的
type TraceOthers struct {
	Steps int     `json:"steps"`
	Ms    float64 `json:"ms"`
}

// TracePath 这条请求经过了谁：从左到右按调用的先后分列
type TracePath struct {
	Columns int             `json:"columns"`
	Nodes   []TracePathNode `json:"nodes"`
	Links   []TracePathLink `json:"links"`
}

// TracePathNode 经过的一个：服务，或服务用到的数据库、外面的对方
type TracePathNode struct {
	Key  string `json:"key"`
	Kind string `json:"kind"` // TraceStepService / TraceStepDatabase / TraceStepExternal
	// Service 服务时是 Services 里的第几个；其余为 -1
	Service int    `json:"service"`
	Target  string `json:"target"`
	Mark    string `json:"mark"`
	Column  int    `json:"column"`
	Failed  bool   `json:"failed"`
	Slowest bool   `json:"slowest"`
	// Calls 被调用几次；WaitMs 调它的一共等了多久（几个调用方的加起来）
	Calls  int     `json:"calls"`
	WaitMs float64 `json:"waitMs"`
}

// TracePathLink 谁调了谁：几次、一共等了多久
type TracePathLink struct {
	Source string  `json:"source"`
	Target string  `json:"target"`
	Count  int     `json:"count"`
	Ms     float64 `json:"ms"`
}
