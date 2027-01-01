package wording

// MachineCopy 不在 K8s 里的机器没有声音了时的说法；一句由几段接起来，页面用同样的几段（不写多久）
type MachineCopy struct {
	Title     string // {name}
	TitleSome string // {name} {n}：几台同时停的，name 是领头的那一台
	TitleAll  string // 外面的机器全都停了
	Last      string // {at} 最近一次数据
	For       string // {time} 从那以后多久
	Why       string // 只有一台：说不出是哪一种
	Disk      string // {n}
	Together  string // {names}
	TogetherN string // {n}：全都停了
	// SharedCause、CommonCause 几台一起停的多半为什么：其中几台、全部
	SharedCause, CommonCause string
	Back                     string // {time}
	Separator                string // 几个名字之间
	More                     string // {names} {n}：点名的后面还有
}

var zhMachine = MachineCopy{
	Title:       "机器 {name} 没有声音了",
	TitleSome:   "{name} 等 {n} 台机器同时没有声音了",
	TitleAll:    "外面的机器都没有声音了",
	Last:        "最近一次数据在 {at}",
	For:         "已经 {time}",
	Why:         "可能关机了、断网了，或监控程序停了，从这里分不出来",
	Disk:        "磁盘上一次是 {n}%",
	Together:    "{names} 差不多同时停的",
	TogetherN:   "一共 {n} 台，差不多同时停的",
	SharedCause: "多半是它们那边的网络，或到 AtlHyper 的入口",
	CommonCause: "多半是网络或入口，不是机器自己",
	Back:        "又有数据了，一共 {time} 没有声音",
	Separator:   "、",
	More:        "{names} 等 {n} 台",
}

var jaMachine = MachineCopy{
	Title:       "マシン {name} からデータが届いていません",
	TitleSome:   "{name} など {n} 台のマシンから同時にデータが届かなくなりました",
	TitleAll:    "クラスター外のすべてのマシンからデータが届いていません",
	Last:        "最後のデータは {at}",
	For:         "途絶えてから {time}",
	Why:         "停止、ネットワークの切断、監視プログラムの停止のどれかですが、ここからは区別できません",
	Disk:        "最後に届いたディスク使用率は {n}%",
	Together:    "{names} がほぼ同時に途絶",
	TogetherN:   "全 {n} 台がほぼ同時に途絶",
	SharedCause: "それらのネットワークか、AtlHyper への入口が原因の可能性が高いです",
	CommonCause: "マシン自体ではなく、ネットワークか入口が原因の可能性が高いです",
	Back:        "再びデータが届きました（途絶えていた時間：{time}）",
	Separator:   "、",
	More:        "{names} など {n} 台",
}

var enMachine = MachineCopy{
	Title:       "No data from machine {name}",
	TitleSome:   "No data from {name} and others: {n} machines stopped at the same time",
	TitleAll:    "No data from any of the machines outside the cluster",
	Last:        "the last data came at {at}",
	For:         "that was {time} ago",
	Why:         "it may be switched off, cut off from the network, or its monitoring programs stopped; that can’t be told from here",
	Disk:        "its disk was {n}% full at that time",
	Together:    "{names} stopped at about the same time",
	TogetherN:   "all {n} stopped at about the same time",
	SharedCause: "most likely their network, or the way in to AtlHyper",
	CommonCause: "most likely the network or the way in, not the machines themselves",
	Back:        "data is arriving again, after {time} of silence",
	Separator:   ", ",
	More:        "{names} and others, {n} in all,",
}
