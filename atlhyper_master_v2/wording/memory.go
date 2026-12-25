package wording

// MemoryCopy 「内存快到上限」的说法：在涨的那一句、怎么结束的那几句
type MemoryCopy struct {
	Filling     string // {container} {now} {limit} {since} {perHour} {full} {pods}
	Pods        string // {n}
	Between     string // {from} {to}
	Stopped     string // {container}
	Slower      string // {container}
	Restarted   string // {container}
	LimitRaised string // {container} {old} {limit}
	NoData      string // {container}
}

var zhMemory = MemoryCopy{
	Filling:     "容器 {container} 的内存一直在涨：现在 {now}，上限 {limit}；从 {since} 起平均每小时涨 {perHour}。照这样涨，大约 {full}到上限，到了会被系统终止{pods}。先重启能顶一阵，再查它为什么一直涨",
	Pods:        "（一共 {n} 个 Pod 在涨，这是最先到的一个）",
	Between:     "{from} 到 {to} 之间",
	Stopped:     "容器 {container} 的内存不再涨了，进入恢复观察",
	Slower:      "容器 {container} 的内存涨得慢多了，照现在的速度两天之内到不了上限，进入恢复观察",
	Restarted:   "容器 {container} 重启了或换了新的 Pod，内存从头算起，进入恢复观察。还在漏的话，快到上限时会再说",
	LimitRaised: "容器 {container} 的内存上限从 {old} 调到了 {limit}，按新的上限重新看，进入恢复观察",
	NoData:      "容器 {container} 好几个小时没有内存的读数了（metrics-server 停了、或取不到），看不出还在不在涨。先不当问题，有了读数再重新看",
}

var jaMemory = MemoryCopy{
	Filling:     "コンテナ {container} のメモリが増え続けています：現在 {now}、上限 {limit}。{since} から 1 時間あたり平均 {perHour} 増えています。このまま増えると {full}に上限に達し、強制終了されます{pods}。再起動でいったんしのぎ、そのうえで増え続ける原因を調べてください",
	Pods:        "（合計 {n} 件の Pod で増えており、最も早く達するものです）",
	Between:     "{from} 〜 {to} ごろ",
	Stopped:     "コンテナ {container} のメモリの増加が止まりました。復旧後の観察に入りました",
	Slower:      "コンテナ {container} のメモリの増え方がかなり緩やかになり、今のペースなら 2 日以内に上限には達しません。復旧後の観察に入りました",
	Restarted:   "コンテナ {container} が再起動したか、新しい Pod に入れ替わり、メモリは最初から数え直しになりました。復旧後の観察に入りました。まだ漏れている場合は、上限に近づいたときに再度通知します",
	LimitRaised: "コンテナ {container} のメモリ上限が {old} から {limit} に引き上げられました。新しい上限で見直します。復旧後の観察に入りました",
	NoData:      "コンテナ {container} のメモリの値が数時間取れていません（metrics-server の停止など）。増え続けているか分からないため、いったん問題として扱わず、値が取れたら見直します",
}

var enMemory = MemoryCopy{
	Filling:     "Memory in container {container} keeps growing: {now} now, limit {limit}, up {perHour} per hour on average since {since}. At this rate it reaches the limit {full} and is killed{pods}. A restart buys some time; then find out why it keeps growing",
	Pods:        " ({n} Pods are growing; this is the first to get there)",
	Between:     "between {from} and {to}",
	Stopped:     "Memory in container {container} stopped growing. Now in the observation period",
	Slower:      "Memory in container {container} is growing much more slowly and won’t reach the limit within two days at this rate. Now in the observation period",
	Restarted:   "Container {container} restarted or was replaced by a new Pod, so its memory starts over. Now in the observation period. If it still leaks, you will hear again before it reaches the limit",
	LimitRaised: "The memory limit of container {container} went from {old} to {limit}. It is judged again against the new limit. Now in the observation period",
	NoData:      "There has been no memory reading for container {container} for hours (metrics-server is down or unreachable), so there is no telling whether it still grows. It no longer counts as a problem for now and is judged again once readings return",
}
