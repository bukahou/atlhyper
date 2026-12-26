package model

// BriefCalm 总览平时那一块：四个数、对外 P95 的曲线
type BriefCalm struct {
	KPIs  []BriefKPI `json:"kpis"`
	Curve BriefCurve `json:"curve"`
	Watch BriefWatch `json:"watch"`
	// Last7d 最近 7 天开始的事件几起（计划内的不算，与事件页同一个数）；没读到为 null
	Last7d *int `json:"last7d"`
}

// BriefWatch 不急，但值得看一眼的几件：还没到开事件的程度
type BriefWatch struct {
	Items []BriefWatchItem `json:"items"` // 最要紧的在前，同一个对象合成一条
	More  int              `json:"more"`  // 没列出来的还有几件
	// Missing 没取到的来源（BriefPartServices / BriefPartRisk / BriefPartSLO）；都取到为空数组
	Missing []string `json:"missing"`
	// Outdated 数据不是现在的（失联、监控断了、读不到）：列出来的是断之前的，没有列也不等于没有
	Outdated bool `json:"outdated"`
}

// BriefWatchItem 值得看一眼的一件：哪个对象、怎么了
type BriefWatchItem struct {
	Type      string   `json:"type"` // service / pod / node / ingress …
	Namespace string   `json:"namespace"`
	Name      string   `json:"name"`
	Host      string   `json:"host"` // 入口对应的域名；对不上、不是入口时为空串
	Notes     []Phrase `json:"notes"`
}

// BriefKPI 四个数之一：对外请求 / 失败的请求 / 对外的 P95 / 节点最高用量
type BriefKPI struct {
	Key   string   `json:"key"`   // rps / failed / p95 / node
	Value *float64 `json:"value"` // 没有数据为 null
	Unit  string   `json:"unit"`  // rps / count / ms / percent
	// Of 节点最高用量是哪一样：memory / disk；别的为空串
	Of   string `json:"of"`
	Tone Tone   `json:"tone"`
	// Note 数旁边那半句：和最近 1 小时比、一共几个请求、是哪台节点
	Note Phrase `json:"note"`
}

// BriefCurve 对外的 P95 最近 1 小时
type BriefCurve struct {
	Window DataWindow `json:"window"`
	// Minutes 每分钟一格（UTC 的 RFC 3339），P95Ms 与它一一对应，缺的为 null
	Minutes []string   `json:"minutes"`
	P95Ms   []*float64 `json:"p95Ms"`
	// Usual 这一小时多在的范围（去掉两头）；点太少为 null
	Usual *BriefRange `json:"usual"`
	// Peak 明显高出去的那一处；没有为 null
	Peak *BriefPeak `json:"peak"`
	// Releases 这一小时里的发布，最近的在前
	Releases []BriefRelease `json:"releases"`
}

// BriefRange 一段范围（毫秒）
type BriefRange struct {
	LowMs  float64 `json:"lowMs"`
	HighMs float64 `json:"highMs"`
}

// BriefPeak 曲线冲得最高的那一处
type BriefPeak struct {
	At      string  `json:"at"`
	Ms      float64 `json:"ms"`
	Minutes int     `json:"minutes"` // 高出范围几分钟
	Back    bool    `json:"back"`    // 后来回到范围里了
}

// BriefRelease 曲线上标的一次发布
type BriefRelease struct {
	At   string `json:"at"`
	Name string `json:"name"` // 应用名；只有一个组件时是那个工作负载
}
