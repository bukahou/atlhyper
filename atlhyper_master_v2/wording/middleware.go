package wording

// MiddlewareCopy 集群里的一套数据库、缓存出了问题时的说法；页面用同样的几段。Problems、Notes 的键是 model.MiddlewareStatus* 的代号
type MiddlewareCopy struct {
	Titled   string            // {system} {problem}
	Unknown  string            // 不记得是哪一样时
	Problems map[string]string // 哪一样不对
	Notes    map[string]string // 多少：{pod} {n} {limit} {pct}
	Silent   string            // 落后的是多久没有收到主的数据：{pod} {seconds}
	Several  string            // {n} 几个实例都这样
	Also     string            // {problem} {note}
	Back     string            // 好了
	Gone     string            // 集群里没有这一套了
	Off      string            // 自动采集关了
}

// Title 是哪一套、出了什么事
func (m *MiddlewareCopy) Title(system, code string) string {
	problem := m.Problems[code]
	if problem == "" {
		problem = m.Unknown
	}
	return Fill(m.Titled, "system", system, "problem", problem)
}

var zhMiddleware = MiddlewareCopy{
	Titled: "{system} {problem}", Unknown: "出问题了",
	Problems: map[string]string{
		"memory_full": "内存快满了", "connections_full": "连接快满了", "connections_rejected": "连接满了，拒绝过新的", "link_down": "主从断开了", "lagging": "从的落后主的很多",
		"behind": "从的落后主的很久", "account_stopped": "给的只读账号不灵了",
		"unreachable": "连不上了", "stores_down": "有存储节点不在了", "stores_disconnected": "有存储节点没有声音", "low_space": "存储节点快没有空间了",
		"replicas_missing": "有数据少了副本", "evicting": "淘汰得比平时多很多",
	},
	Notes: map[string]string{
		"memory_full":          "{pod} 用了 {n}，是上限 {limit} 的 {pct}%；它满了不会淘汰旧的，再写就报错",
		"connections_full":     "{pod} 有 {n} 个连接，是上限 {limit} 个的 {pct}%",
		"connections_rejected": "{pod} 最近十分钟拒绝了 {n} 个连接",
		"link_down":            "{pod} 收不到主的数据",
		"lagging":              "{pod} 落后 {n}",
		"unreachable":          "{pod} 原来连得上",
		"behind":               "{pod} 落后 {seconds} 秒，已经连着十分钟以上",
		"account_stopped":      "{pod} 原来收得到，现在它拒绝了这个账号；多半是换过密码，放在 Secret 里的没有跟着换",
		"stores_down":          "{n} 个存储节点",
		"stores_disconnected":  "{n} 个存储节点",
		"low_space":            "{n} 个存储节点",
		"replicas_missing":     "{n} 块数据",
		"evicting":             "{pod} 每分钟淘汰 {n} 个，平时最忙的时候 {limit} 个",
	},
	Silent: "{pod} 有 {seconds} 秒没有收到主的数据", Several: "（共 {n} 个实例这样）", Also: "另外{problem}：{note}",
	Back: "回到平时的样子了", Gone: "集群里已经没有这一套了", Off: "自动采集关了，现在怎样看不到",
}

var jaMiddleware = MiddlewareCopy{
	Titled: "{system}：{problem}", Unknown: "問題が起きています",
	Problems: map[string]string{
		"memory_full": "メモリがまもなく上限です", "connections_full": "接続数がまもなく上限です", "connections_rejected": "接続数が上限に達し、新しい接続を拒否しました", "link_down": "レプリケーションが切れています", "lagging": "レプリカが大きく遅れています",
		"behind": "レプリカの遅れが続いています", "account_stopped": "読み取り専用アカウントが使えなくなりました",
		"unreachable": "接続できなくなりました", "stores_down": "ストレージノードが失われています", "stores_disconnected": "ストレージノードの応答がありません", "low_space": "ストレージノードの空きが少なくなっています",
		"replicas_missing": "レプリカが足りないデータがあります", "evicting": "キーの追い出しが普段より大幅に多くなっています",
	},
	Notes: map[string]string{
		"memory_full":          "{pod} の使用量は {n}（上限 {limit} の {pct}%）。満杯になっても古いキーを追い出さず、書き込みがエラーになります",
		"connections_full":     "{pod} の接続は {n}（上限 {limit} の {pct}%）",
		"connections_rejected": "{pod} は直近 10 分で {n} 件の接続を拒否しました",
		"link_down":            "{pod} がプライマリのデータを受け取れていません",
		"lagging":              "{pod} が {n} 遅れています",
		"unreachable":          "{pod} は以前は接続できていました",
		"behind":               "{pod} が {seconds} 秒遅れ、10 分以上続いています",
		"account_stopped":      "{pod} は以前は取得できていましたが、このアカウントを拒否するようになりました。パスワードを変更し、Secret の中身が古いままの可能性があります",
		"stores_down":          "ストレージノード {n} 台",
		"stores_disconnected":  "ストレージノード {n} 台",
		"low_space":            "ストレージノード {n} 台",
		"replicas_missing":     "データ {n} 個",
		"evicting":             "{pod} の追い出しは毎分 {n} 件、普段の最も多い時間帯は {limit} 件",
	},
	Silent: "{pod} は {seconds} 秒間プライマリのデータを受け取っていません", Several: "（計 {n} 台が同じ状態）", Also: "ほかに「{problem}」：{note}",
	Back: "普段の状態に戻りました", Gone: "クラスターにこの一式はもうありません", Off: "自動収集がオフになり、現在の状態は分かりません",
}

var enMiddleware = MiddlewareCopy{
	Titled: "{system}: {problem}", Unknown: "something is wrong",
	Problems: map[string]string{
		"memory_full": "memory almost full", "connections_full": "connections almost full", "connections_rejected": "out of connections, new ones were refused", "link_down": "replication is broken", "lagging": "a replica is far behind",
		"behind": "a replica has been behind for a while", "account_stopped": "the read-only account no longer works",
		"unreachable": "cannot be reached any more", "stores_down": "a storage node is gone", "stores_disconnected": "a storage node is not responding", "low_space": "a storage node is low on space",
		"replicas_missing": "some data is short of replicas", "evicting": "evicting far more than usual",
	},
	Notes: map[string]string{
		"memory_full":          "{pod} uses {n}, {pct}% of its {limit} limit; it does not evict old keys, so writes will fail once it is full",
		"connections_full":     "{pod} has {n} {n|connection|connections}, {pct}% of its limit of {limit}",
		"connections_rejected": "{pod} refused {n} {n|connection|connections} in the last 10 minutes",
		"link_down":            "{pod} gets no data from the primary",
		"lagging":              "{pod} is {n} behind",
		"unreachable":          "{pod} could be reached before",
		"behind":               "{pod} is {seconds} {seconds|second|seconds} behind and has been for over 10 minutes",
		"account_stopped":      "{pod} used to report, but now rejects this account; the password was probably changed and the one in the Secret was not",
		"stores_down":          "{n} storage {n|node|nodes}",
		"stores_disconnected":  "{n} storage {n|node|nodes}",
		"low_space":            "{n} storage {n|node|nodes}",
		"replicas_missing":     "{n} {n|piece|pieces} of data",
		"evicting":             "{pod} evicts {n} {n|key|keys} a minute; {limit} in its usual busiest hours",
	},
	Silent: "{pod} has had no data from the primary for {seconds} {seconds|second|seconds}", Several: " ({n} {n|instance|instances} like this)", Also: "also {problem}: {note}",
	Back: "back to how it usually is", Gone: "it is no longer in the cluster", Off: "automatic collection is off, so its state is unknown",
}
