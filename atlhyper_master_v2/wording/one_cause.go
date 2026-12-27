package wording

// one_cause.go 一个原因弄坏一片：同一分钟一起坏的、共同的入口、共同的数据库或外部地址

// OneCauseCopy 合成的那一条怎么说
type OneCauseCopy struct {
	Shared  map[string]string // 几处共同的那一处是哪一种（aiops.Shared*）→ {name}
	Trouble map[string]string // 哪一类毛病（aiops.Trouble*）→ {names}；空串 = 不知道
	// Listed 几个名字写不下：{list} {n}（一共几个）；Between 两类毛病之间；Hosts 从外面打不开的写不下：{host} {n}
	Listed  string
	Between string
	Hosts   string
	Back    string // {names}：已经好了的几个

	Probably       string // 几处是同一类毛病
	ProbablyShared string // {shared}
	Perhaps        string // 几处的毛病不一样
	PerhapsShared  string // {shared}

	TitleTogether   string // {n}
	TitleEntry      string // {object} {n}
	TitleFailing    string // {object} {n}：共同的那一处在出错
	TitleSlow       string // {object} {n}
	TitleDependency string // {object} {n}：说不准是出错还是变慢
	CallsFail       string // {now} {usual}
	CallsSlow       string // {now} {usual}

	Joined string // {list} {before}：说过之后又牵连进来的
	Left   string // {list} {n} {span}：别的好了，还剩谁
	// 都好了：{n} {names} {span}，Entry、Dependency 另有 {object}；Also 接在后面：{n}
	OverTogether   string
	OverEntry      string
	OverDependency string
	Also           string
}

var oneCauseZh = OneCauseCopy{
	Shared: map[string]string{
		"database": "都调用数据库 {name}", "external": "都调用集群外面的 {name}", "service": "都调用服务 {name}", "node": "都在节点 {name} 上",
		"release": "刚在命名空间 {name} 里一起发布过", "namespace": "都在命名空间 {name} 里",
	},
	Trouble: map[string]string{
		"": "{names}", "down": "{names} 没就绪", "crashing": "{names} 反复重启", "memory_killed": "{names} 内存超限被终止", "image": "{names} 拉不到镜像",
		"cannot_start": "{names} 容器建不起来", "unscheduled": "{names} 排不上节点", "failing": "{names} 请求失败", "slow": "{names} 变慢", "fewer": "{names} 请求少了很多",
		"unreachable": "{names} 从外面打不开", "other": "{names} 出了问题",
	},
	Listed:  "{list} 等 {n} 个",
	Between: "，",
	Hosts:   "{host} 等 {n} 个网址从外面打不开",
	Back:    "{names} 已经好了",

	Probably:       "多半是同一个原因，源头还不知道",
	ProbablyShared: "多半是同一个原因，源头还不知道，看得出它们{shared}",
	Perhaps:        "毛病不一样，可能是同一个原因，也可能是碰巧",
	PerhapsShared:  "毛病不一样，可能是同一个原因，也可能是碰巧，看得出它们{shared}",

	TitleTogether:   "{n} 个应用同一分钟一起坏了",
	TitleEntry:      "{object} 断了，{n} 个网址从外面打不开",
	TitleFailing:    "{object} 出错，连累 {n} 个服务",
	TitleSlow:       "{object} 变慢，连累 {n} 个服务",
	TitleDependency: "{object} 变慢或出错，连累 {n} 个服务",
	CallsFail:       "{now} 的调用失败，平时 {usual}",
	CallsSlow:       "调它一次 {now}，平时 {usual}",

	Joined: "又多了 {list}；先前说过的 {before}",
	Left:   "{list}，还没好，已经 {span}；一起坏的另外 {n} 个好了",

	OverTogether:   "一起坏的 {n} 个应用都好了：{names}，{span}",
	OverEntry:      "{object} 好了，{n} 个网址从外面又打得开了，{span}",
	OverDependency: "{object} 拖坏的 {n} 个服务都好了：{names}，{span}",
	Also:           "受影响的另外 {n} 个也好了",
}

var oneCauseJa = OneCauseCopy{
	Shared: map[string]string{
		"database": "すべてデータベース {name} を呼び出し", "external": "すべてクラスター外の {name} を呼び出し", "service": "すべてサービス {name} を呼び出し", "node": "すべてノード {name} 上",
		"release": "名前空間 {name} で同時にリリース直後", "namespace": "すべて名前空間 {name} 内",
	},
	Trouble: map[string]string{
		"": "{names}", "down": "{names} が準備未完了", "crashing": "{names} が再起動を繰り返し", "memory_killed": "{names} がメモリ超過で強制終了", "image": "{names} がイメージ取得失敗",
		"cannot_start": "{names} のコンテナを作成できず", "unscheduled": "{names} を配置できるノードなし", "failing": "{names} のリクエストが失敗", "slow": "{names} が遅延", "fewer": "{names} のリクエストが激減",
		"unreachable": "{names} が外から開けない", "other": "{names} に問題",
	},
	Listed:  "{list} など {n} 件",
	Between: "、",
	Hosts:   "{host} など {n} 件のサイトが外から開けない",
	Back:    "{names} は復旧",

	Probably:       "原因は同じ可能性が高いものの、発生元はまだ不明",
	ProbablyShared: "原因は同じ可能性が高いものの、発生元はまだ不明（{shared}）",
	Perhaps:        "症状が異なるため、同じ原因の可能性も、偶然重なった可能性もあります",
	PerhapsShared:  "症状が異なるため、同じ原因の可能性も、偶然重なった可能性もあります（{shared}）",

	TitleTogether:   "{n} 件のアプリが同じ 1 分以内に停止・異常",
	TitleEntry:      "{object} が停止、{n} 件のサイトが外から開けない",
	TitleFailing:    "{object} でエラー、{n} 件のサービスに影響",
	TitleSlow:       "{object} が遅延、{n} 件のサービスに影響",
	TitleDependency: "{object} が遅延またはエラー、{n} 件のサービスに影響",
	CallsFail:       "呼び出しの {now} が失敗、普段は {usual}",
	CallsSlow:       "呼び出し 1 回に {now}、普段は {usual}",

	Joined: "追加：{list}。前回お知らせした分：{before}",
	Left:   "{list}。まだ直っていません（{span}経過）。一緒に問題が起きたほかの {n} 件は復旧",

	OverTogether:   "一緒に問題が起きた {n} 件のアプリはすべて復旧：{names}。{span}",
	OverEntry:      "{object} が復旧、{n} 件のサイトは外から再び開けます。{span}",
	OverDependency: "{object} の影響を受けた {n} 件のサービスはすべて復旧：{names}。{span}",
	Also:           "影響を受けたほかの {n} 件も復旧",
}

var oneCauseEn = OneCauseCopy{
	Shared: map[string]string{
		"database": "all call database {name}", "external": "all call {name} outside the cluster", "service": "all call service {name}", "node": "all run on node {name}",
		"release": "were all just released in namespace {name}", "namespace": "are all in namespace {name}",
	},
	Trouble: map[string]string{
		"": "{names}", "down": "{names} not ready", "crashing": "{names} restarting over and over", "memory_killed": "{names} out of memory and killed", "image": "{names} can’t pull the image",
		"cannot_start": "{names} can’t create the container", "unscheduled": "{names} fit on no node", "failing": "{names} failing requests", "slow": "{names} slow", "fewer": "{names} lost most requests",
		"unreachable": "{names} can’t be opened from outside", "other": "{names} in trouble",
	},
	Listed:  "{list} ({n} in total)",
	Between: "; ",
	Hosts:   "{host} and others, {n} sites in total, can’t be opened from outside",
	Back:    "{names} recovered",

	Probably:       "probably one cause, source not known yet",
	ProbablyShared: "probably one cause, source not known yet; they {shared}",
	Perhaps:        "different problems: could be one cause, could be coincidence",
	PerhapsShared:  "different problems: could be one cause, could be coincidence; they {shared}",

	TitleTogether:   "{n} {n|app|apps} broke within the same minute",
	TitleEntry:      "{object} went down, {n} {n|site|sites} can’t be opened from outside",
	TitleFailing:    "{object} is failing and hurts {n} {n|service|services}",
	TitleSlow:       "{object} is slow and hurts {n} {n|service|services}",
	TitleDependency: "{object} is slow or failing and hurts {n} {n|service|services}",
	CallsFail:       "{now} of calls fail, usually {usual}",
	CallsSlow:       "one call takes {now}, usually {usual}",

	Joined: "Now also: {list}; told before: {before}",
	Left:   "{list}: still not fixed after {span}; the other {n} that broke with it recovered",

	OverTogether:   "All {n} {n|app|apps} that broke together recovered: {names}, {span}",
	OverEntry:      "{object} recovered, {n} {n|site|sites} can be opened from outside again, {span}",
	OverDependency: "All {n} {n|service|services} hurt by {object} recovered: {names}, {span}",
	Also:           "the other {n} affected recovered too",
}
