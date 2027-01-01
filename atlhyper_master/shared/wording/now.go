package wording

// NowCopy 出了什么事、现在怎样：通知第一句用的说法。先说坏成什么样（带数），再说还接不接得了请求，再说是谁引起的
type NowCopy struct {
	ContainerIs string // {reason}
	Restarted   string
	NodeIs      map[string]string // 节点出事的原因 → 一句
	NodeDown    string            // 一台节点上的几起：节点怎么了（不就绪、重启过都算）
	EventIs     map[string]string // K8s 事件的原因 → 出了什么事

	// 工作负载还有几个副本能用：{n} 要几个、{down} 断了几个、{left} 还剩几个
	ServingNone    string
	ServingNoneOne string // 本来就只要一个
	ServingSome    string
	ServingAll     string
	ServingAllOne  string // 本来就只要一个
	ServingAgain   string // 反复被终止的，这一刻又都在跑：多半还会断
	NewVersionDown string // {why}：坏的只是没起来的新版本，旧的都在接
	PodDeleting    string // 旧的在删，新的还没起来
	PodDeleted     string // 只是在删
	ServingWas     string // {left}：变得更重之前还剩几个

	LevelNow         map[string]string // 按单位写现在的数：{v} 带着单位
	Seconds          string            // {v}：一秒以上的耗时
	NoRequests       string
	WithUsual        string // {now} {usual}
	WithUsualMost    string
	WithUsualLeast   string
	NoneWithUsual    string
	TimesUsual       string // {now} {n} {usual}：比平时多出好几倍的条数
	WithAccepted     string
	Operation        string // {operation} {now} {usual}
	OperationNew     string // {operation} {now}
	OperationSeldom  string // {operation} {now} {times}
	OnlyOperation    string // {operation} {share} {what}：慢的只是这一个接口，what 是它的数
	WholeServiceFine string // 接在上面那一句后面：整个服务看不出来
	Lasting          string // {what} {span}
	StillBad         string // {what} {span}：重复提醒
	LogServices      string // {services}
	Behind           string // {object}：入口背后一个能用的副本都没有
	Raised           string // {what} {from} {to}
	RaisedTo         string // {what} {to}
	RaisedOnly       string // {from} {to}：说不出是什么问题时
	RaisedOnlyTo     string // {to}
	MemoryKilledMany string // {limit} {n} {now}
	MemoryRunsAgain  string // 反复被终止、这一刻又都在跑
	MemoryLook       string
	Unknown          string            // {overdue}
	DataBack         string            // {what} {since}：说过 Unknown 之后数据回来，还坏着
	DataBackBlind    string            // {from} {to}：接在后面，看不到的那一段
	Planned          map[string]string // 原来算哪一种计划内：{label}，后面接为什么转成故障
	OnlyCallerQuery  string            // {root}：多出来的时间花在这个数据库上，可是只看得到它一个在用
	OnlyCallerSlow   string            // {root}：同上，是外部地址
	OnlyCallerFails  string            // {root}：失败出在那里，只看得到它一个在用
	NotFrom          string            // {root}：归在它下面，但不是它带的
	NoOwnSignal      string            // 自己没有异常，是依赖的对象带的

	Recovered     string // {span}
	RecoveredWhat string // {problem} {span}
	TogetherToo   string // {n}：一起坏的另外几个也好了
	StillLeft     string // {list}
	OnlyThisBack  string // {list} {rest}：只有它好了，还有谁没好
	OthersLeft    string // {list} {rest}：前面已经说了它好了（打得开了、回到线内了）

	NoPods      string // {n}
	MemorySoon  string // {time} {now} {limit}
	MemoryHours string // {n}：几小时后
	MemoryAny   string // 随时
}

var zhNow = NowCopy{
	ContainerIs: "容器{reason}",
	Restarted:   "容器重启了",
	NodeIs:      map[string]string{"not_ready": "连不上了（不就绪）", "rebooted": "重启了"},
	NodeDown:    "不就绪或重启过",
	EventIs: map[string]string{
		"Failed": "容器起不来", "FailedScheduling": "Pod 排不上节点", "FailedMount": "存储卷挂不上", "FailedAttachVolume": "存储卷挂不上",
		"OOMKilled": "容器内存超限被终止", "BackOff": "容器起来就退出，反复重启", "CrashLoopBackOff": "容器起来就退出，反复重启",
		"Unhealthy": "健康检查不过", "NodeNotReady": "所在的节点不就绪",
	},

	ServingNone:    "{n} 个副本全断了，现在接不了请求",
	ServingNoneOne: "唯一的副本断了，现在接不了请求",
	ServingSome:    "{n} 个副本断了 {down} 个，剩下的还在接请求",
	ServingAll:     "{n} 个副本现在都在，还接得了请求",
	ServingAllOne:  "唯一的副本现在在跑，接得了请求",
	ServingAgain:   "刚又起来，现在接得了请求，多半还会断",
	NewVersionDown: "新版本起不来，旧版本还在接请求；{why}",
	PodDeleting:    "旧的 Pod 正在删，新的还没起来",
	PodDeleted:     "Pod 正在被删除",
	ServingWas:     "，刚才还剩 {left} 个",

	LevelNow:         map[string]string{"ms": "P95 {v}", "percent": "{v} 的请求失败", "per_minute": "每分钟请求数 {v}", "per_5m": "5 分钟的错误日志 {v}", "p99_ms": "P99 {v}", "avg_ms": "平均耗时 {v}", "per_second": "每秒请求数 {v}"},
	Seconds:          "{v} 秒",
	NoRequests:       "一个请求都没有",
	WithUsual:        "{now}，平时 {usual}",
	WithUsualMost:    "{now}，平时最多 {usual}",
	WithUsualLeast:   "{now}，平时至少 {usual}",
	NoneWithUsual:    "{now}，平时每分钟至少 {usual}",
	TimesUsual:       "{now}，是平时的 {n} 倍（平时 {usual}）",
	WithAccepted:     "{now}，认作新的平时的是 {usual}",
	Operation:        "主要是接口 {operation}：现在 {now}，平时 {usual}",
	OperationNew:     "主要是接口 {operation}：现在 {now}，以前没见过这个接口",
	OperationSeldom:  "主要是接口 {operation}：现在 {now}，平时很少用，之前只来过 {times} 次",
	OnlyOperation:    "接口 {operation}（占请求的 {share}%）的 {what}",
	WholeServiceFine: "整个服务的 P95 看不出变慢",
	Lasting:          "{what}，已经 {span}",
	StillBad:         "还没好，已经 {span}：{what}",
	LogServices:      "主要来自 {services}",
	Behind:           "背后的 {object} 一个就绪的都没有",
	Raised:           "{what}（变重了：{from} → {to}）",
	RaisedTo:         "{what}（变重了，现在是{to}）",
	RaisedOnly:       "变重了：{from} → {to}",
	RaisedOnlyTo:     "变重了，现在是{to}",
	MemoryKilledMany: "内存到了上限 {limit}，反复被系统终止，已经重启 {n} 次，{now}",
	MemoryRunsAgain:  "现在又在跑，多半还会再来",
	MemoryLook:       "先看它的内存曲线：一路涨上去的多半是漏，突然冲高的看那一刻在处理什么",
	Unknown:          "读不到数据，不知道好没好；{overdue}",
	DataBack:         "数据回来了，还没好：{what}；从 {since} 坏到现在",
	DataBackBlind:    "，{from} 到 {to} 读不到数据",
	NoOwnSignal:      "它自己没有异常，是它依赖的对象出了问题",
	NotFrom:          "它自己又坏了，不是 {root} 带的",
	OnlyCallerQuery:  "多出来的时间主要花在{root} 上（只看得到它一个在用，也可能是它自己的查询慢）",
	OnlyCallerSlow:   "多出来的时间主要花在{root} 上（只看得到它一个在调，也可能是它自己的问题）",
	OnlyCallerFails:  "失败主要出在{root} 上（只看得到它一个在用，也可能是它自己的问题）",
	Planned:          map[string]string{"window": "维护时段「{label}」", "cordon": "节点 {label} 封锁下线", "rollout": "发布 {label}"},

	Recovered:     "一共坏了 {span}",
	RecoveredWhat: "一共坏了 {span}（{problem}）",
	TogetherToo:   "一起坏的另外 {n} 个也好了",
	StillLeft:     "还没好的：{list}",
	OnlyThisBack:  "它好了，{list} 还没好；{rest}",
	OthersLeft:    "{list} 还没好；{rest}",

	NoPods:      "要 {n} 个副本，一个 Pod 都没有，现在接不了请求",
	MemorySoon:  "内存{time}到上限（现在 {now}，上限 {limit}），先重启能顶一阵",
	MemoryHours: "大约 {n} 小时后",
	MemoryAny:   "随时会",
}

var jaNow = NowCopy{
	ContainerIs: "コンテナ：{reason}",
	Restarted:   "コンテナが再起動しました",
	NodeIs:      map[string]string{"not_ready": "接続できません（NotReady）", "rebooted": "再起動しました"},
	NodeDown:    "が NotReady または再起動",
	EventIs: map[string]string{
		"Failed": "コンテナを起動できません", "FailedScheduling": "Pod を配置できるノードがありません", "FailedMount": "ボリュームをマウントできません", "FailedAttachVolume": "ボリュームをマウントできません",
		"OOMKilled": "コンテナがメモリ超過で強制終了されました", "BackOff": "コンテナが起動してもすぐ終了し、再起動を繰り返しています", "CrashLoopBackOff": "コンテナが起動してもすぐ終了し、再起動を繰り返しています",
		"Unhealthy": "ヘルスチェックに失敗しています", "NodeNotReady": "配置先のノードが NotReady です",
	},

	ServingNone:    "レプリカ {n} 件すべて停止、今はリクエストを受けられません",
	ServingNoneOne: "唯一のレプリカが停止、今はリクエストを受けられません",
	ServingSome:    "レプリカ {n} 件のうち {down} 件が停止、残りはリクエストを受けています",
	ServingAll:     "レプリカ {n} 件は今そろっていて、リクエストを受けられます",
	ServingAllOne:  "唯一のレプリカは今動いていて、リクエストを受けられます",
	ServingAgain:   "たった今また起動し、リクエストは受けられますが、また落ちる可能性が高いです",
	NewVersionDown: "新しいバージョンが起動できません。旧バージョンはまだリクエストを受けています（{why}）",
	PodDeleting:    "古い Pod を削除中で、新しい Pod はまだ起動していません",
	PodDeleted:     "Pod を削除中",
	ServingWas:     "（直前までは残り {left} 件）",

	LevelNow:         map[string]string{"ms": "P95 {v}", "percent": "リクエストの {v} が失敗", "per_minute": "毎分のリクエスト {v}", "per_5m": "5 分間のエラーログ {v}", "p99_ms": "P99 {v}", "avg_ms": "平均応答時間 {v}", "per_second": "毎秒のリクエスト {v}"},
	Seconds:          "{v} 秒",
	NoRequests:       "リクエストが 1 件も来ていません",
	WithUsual:        "{now}、普段は {usual}",
	WithUsualMost:    "{now}、普段は最大 {usual}",
	WithUsualLeast:   "{now}、普段は少なくとも {usual}",
	NoneWithUsual:    "{now}。普段は毎分少なくとも {usual}",
	TimesUsual:       "{now}、普段の {n} 倍（普段は {usual}）",
	WithAccepted:     "{now}、新しい普段として登録された値は {usual}",
	Operation:        "主にエンドポイント {operation}：現在 {now}、普段は {usual}",
	OperationNew:     "主にエンドポイント {operation}：現在 {now}、これまで見たことのないエンドポイントです",
	OperationSeldom:  "主にエンドポイント {operation}：現在 {now}、普段はほとんど使われず、これまで {times} 回だけです",
	OnlyOperation:    "エンドポイント {operation}（リクエストの {share}%）の {what}",
	WholeServiceFine: "サービス全体の P95 には表れていません",
	Lasting:          "{what}（{span}続いています）",
	StillBad:         "まだ直っていません（{span}経過）：{what}",
	LogServices:      "主に {services}",
	Behind:           "背後の {object} に準備のできたレプリカが 1 件もありません",
	Raised:           "{what}（重大度：{from} → {to}）",
	RaisedTo:         "{what}（重大度：{to}になりました）",
	RaisedOnly:       "悪化しました。重大度：{from} → {to}",
	RaisedOnlyTo:     "悪化しました。重大度：{to}",
	MemoryKilledMany: "メモリが上限 {limit} に達し、強制終了を繰り返しています（再起動 {n} 回）。{now}",
	MemoryRunsAgain:  "今はまた動いていますが、再発する可能性が高いです",
	MemoryLook:       "まずメモリの推移を確認してください：上がり続けていればリークの可能性が高く、急に跳ね上がっていればその時点の処理を調べます",
	Unknown:          "データを読めず、直ったか分かりません。{overdue}",
	DataBack:         "データが戻りましたが、まだ直っていません：{what}。{since} から続いています",
	DataBackBlind:    "（{from} から {to} まではデータを読めませんでした）",
	NoOwnSignal:      "この対象自体に異常はなく、依存先に問題があります",
	NotFrom:          "別の問題です。{root} が原因ではありません",
	OnlyCallerQuery:  "増えた時間は主に{root}（見える呼び出し元はこれだけなので、自身のクエリが遅い可能性もあります）",
	OnlyCallerSlow:   "増えた時間は主に{root}（見える呼び出し元はこれだけなので、自身の問題の可能性もあります）",
	OnlyCallerFails:  "失敗は主に{root}（見える呼び出し元はこれだけなので、自身の問題の可能性もあります）",
	Planned:          map[string]string{"window": "メンテナンス時間帯「{label}」", "cordon": "ノード {label} の計画停止", "rollout": "{label} のリリース"},

	Recovered:     "合計 {span}続きました",
	RecoveredWhat: "合計 {span}続きました（{problem}）",
	TogetherToo:   "一緒に問題が起きた {n} 件も復旧",
	StillLeft:     "まだ直っていない対象：{list}",
	OnlyThisBack:  "これは直りましたが、{list} はまだ直っていません。{rest}",
	OthersLeft:    "{list} はまだ直っていません。{rest}",

	NoPods:      "必要なレプリカ {n} 件に対し Pod が 1 つもなく、今はリクエストを受けられません",
	MemorySoon:  "メモリが{time}上限に達します（現在 {now}、上限 {limit}）。再起動でいったんしのげます",
	MemoryHours: "約 {n} 時間後に",
	MemoryAny:   "いつでも",
}

var enNow = NowCopy{
	ContainerIs: "Container {reason}",
	Restarted:   "Container restarted",
	NodeIs:      map[string]string{"not_ready": "Can’t be reached (not ready)", "rebooted": "Rebooted"},
	NodeDown:    "not ready or rebooted",
	EventIs: map[string]string{
		"Failed": "Container can’t start", "FailedScheduling": "No node can take the Pod", "FailedMount": "Volume can’t be mounted", "FailedAttachVolume": "Volume can’t be mounted",
		"OOMKilled": "Container OOM killed", "BackOff": "Container exits right after starting, over and over", "CrashLoopBackOff": "Container exits right after starting, over and over",
		"Unhealthy": "Health check fails", "NodeNotReady": "Its node is not ready",
	},

	ServingNone:    "all {n} replicas are down, can’t serve requests now",
	ServingNoneOne: "its only replica is down, can’t serve requests now",
	ServingSome:    "{down} of {n} replicas down, the rest still serve requests",
	ServingAll:     "all {n} {n|replica|replicas} up right now, still serving requests",
	ServingAllOne:  "its only replica is up right now and serving requests",
	ServingAgain:   "just started again and serving requests for now, but will probably go down again",
	NewVersionDown: "The new version can’t start, the old version is still serving requests; {why}",
	PodDeleting:    "The old Pod is being deleted and the new one isn’t up yet",
	PodDeleted:     "Pod being deleted",
	ServingWas:     " ({left} {left|was|were} left before)",

	LevelNow:         map[string]string{"ms": "P95 {v}", "percent": "{v} of requests failing", "per_minute": "{v} requests per minute", "per_5m": "{v} error logs in 5 min", "p99_ms": "P99 {v}", "avg_ms": "Average latency {v}", "per_second": "{v} requests per second"},
	Seconds:          "{v} s",
	NoRequests:       "No requests at all",
	WithUsual:        "{now}, usually {usual}",
	WithUsualMost:    "{now}, usually at most {usual}",
	WithUsualLeast:   "{now}, usually at least {usual}",
	NoneWithUsual:    "{now}, usually at least {usual} per minute",
	TimesUsual:       "{now}, {n}× the usual {usual}",
	WithAccepted:     "{now}, accepted as the new usual: {usual}",
	Operation:        "mostly endpoint {operation}: {now} now, usually {usual}",
	OperationSeldom:  "mostly endpoint {operation}: {now} now, rarely used, only {times} requests before",
	OperationNew:     "mostly endpoint {operation}: {now} now, not seen before",
	OnlyOperation:    "{what} on endpoint {operation} ({share}% of requests)",
	WholeServiceFine: "the P95 of the whole service does not show it",
	Lasting:          "{what}, for {span}",
	StillBad:         "Still not fixed after {span}: {what}",
	LogServices:      "mostly from {services}",
	Behind:           "{object} behind it has no ready replica",
	Raised:           "{what} (got worse: {from} → {to})",
	RaisedTo:         "{what} (got worse: now {to})",
	RaisedOnly:       "Got worse: {from} → {to}",
	RaisedOnlyTo:     "Got worse: now {to}",
	MemoryKilledMany: "Memory hit its limit of {limit} and it keeps getting killed, {n} restarts so far; {now}",
	MemoryRunsAgain:  "running again now, but it will most likely happen again",
	MemoryLook:       "Look at its memory curve first: a steady climb is usually a leak; after a sudden spike, check what it was handling at that moment",
	Unknown:          "No data, so it’s unclear whether it is fixed; {overdue}",
	DataBack:         "Data is back and it’s still not fixed: {what}; bad since {since}",
	DataBackBlind:    ", no data from {from} to {to}",
	NoOwnSignal:      "Nothing wrong with the object itself; something it depends on has a problem",
	NotFrom:          "a separate problem, not caused by {root}",
	OnlyCallerQuery:  "most of the extra time is spent in {root} (this is the only caller visible, so its own queries may be slow)",
	OnlyCallerSlow:   "most of the extra time is spent in {root} (this is the only caller visible, so the problem may be its own)",
	OnlyCallerFails:  "most of the failures come from {root} (this is the only caller visible, so the problem may be its own)",
	Planned:          map[string]string{"window": "the maintenance window “{label}”", "cordon": "maintenance on node {label}", "rollout": "the release of {label}"},

	Recovered:     "after {span}",
	RecoveredWhat: "after {span} ({problem})",
	TogetherToo:   "the {n} that broke with it recovered too",
	StillLeft:     "not fixed yet: {list}",
	OnlyThisBack:  "this one is fine again, but {list} isn’t fixed yet; recovered {rest}",
	OthersLeft:    "but {list} isn’t fixed yet; recovered {rest}",

	NoPods:      "{n} {n|replica|replicas} wanted, but there is not a single Pod, can’t serve requests now",
	MemorySoon:  "Memory reaches its limit {time} ({now} now, limit {limit}). A restart buys some time",
	MemoryHours: "in about {n}h",
	MemoryAny:   "any moment now",
}
