package model

// BriefCalm 总览平时那一块：三个数、值得看一眼的
type BriefCalm struct {
	KPIs  []BriefKPI `json:"kpis"`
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

// BriefKPI 三个数之一：对外请求 / 失败的请求 / 对外的 P95
type BriefKPI struct {
	Key   string   `json:"key"`   // rps / failed / p95
	Value *float64 `json:"value"` // 没有数据为 null
	Unit  string   `json:"unit"`  // rps / count / ms
	Tone  Tone     `json:"tone"`
	// Note 数旁边那半句：和最近 1 小时比、一共几个请求
	Note Phrase `json:"note"`
}
