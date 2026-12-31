package wording

import "strings"

// HardwareCopy 一台机器的盘或内存要坏了的说法；页面用同样的几段。键是 model.HealthCode、model.HealthPart 的代号
type HardwareCopy struct {
	Titled   string            // {host} {item} {problem}
	Unknown  string            // 不记得是哪一样时：{host}
	Items    map[string]string // 哪一样东西：{name}
	Problems map[string]string // 怎样了
	Model    string            // {model}
	Notes    map[string]string // 多少：{n} {from}
	Todo     map[string]string // 该做什么
	Also     string            // {item} {problem}
	More     string            // {n}
	Back     string            // 好了
	Gone     string            // 盘换掉了、机器没有了
	Off      string            // 读不到它的盘了
}

// Item 哪一样东西
func (h *HardwareCopy) Item(part, name string) string {
	return strings.TrimSpace(Fill(h.Items[part], "name", name))
}

// Title 是哪一台、哪一样东西、怎样了
func (h *HardwareCopy) Title(host, part, name, code string) string {
	if h.Problems[code] == "" || h.Items[part] == "" {
		return Fill(h.Unknown, "host", host)
	}
	return Fill(h.Titled, "host", host, "item", h.Item(part, name), "problem", h.Problems[code])
}

var zhHardware = HardwareCopy{
	Titled: "{host}：{item} {problem}", Unknown: "{host} 的盘或内存要坏了",
	Items: map[string]string{"disk": "盘 {name}", "array": "软 RAID {name}", "pool": "ZFS 池 {name}", "memory": "内存"},
	Problems: map[string]string{
		"read_only": "已经只能读了", "failing": "自己报了要坏", "sectors_growing": "读不出的扇区在变多", "array_inactive": "没有起来", "array_missing": "少了盘",
		"pool_failed": "用不了了", "pool_degraded": "少了盘", "memory_uncorrected": "出了纠不回来的错", "spare_low": "备用块快用完了",
		"wearing_out": "寿命快到头了", "wear_high": "寿命快用完了", "memory_corrected": "纠错变多了",
	},
	Model: "型号 {model}",
	Notes: map[string]string{
		"read_only":          "写不进去了",
		"failing":            "是盘的自检结论，不是我们猜的",
		"sectors_growing":    "从 {from} 个变到 {n} 个",
		"array_inactive":     "上面的数据现在用不了",
		"array_missing":      "一共 {from} 块，少了 {n} 块；数据还在",
		"pool_failed":        "上面的数据现在用不了",
		"pool_degraded":      "数据还在",
		"memory_uncorrected": "最近一天 {n} 次，会让程序出错、机器重启",
		"spare_low":          "还剩 {n}%，低过它自己定的 {from}%",
		"wearing_out":        "照现在的写法大约还能用 {n} 天",
		"wear_high":          "用掉了 {n}%，多半还能用一阵",
		"memory_corrected":   "最近一天 {n} 次；都纠回来了，数据没有错",
	},
	Todo: map[string]string{
		"read_only":          "先把还读得到的数据拷出来，再换盘",
		"failing":            "先备份，尽快换盘",
		"sectors_growing":    "先备份，准备换盘",
		"array_inactive":     "到机器上看 cat /proc/mdstat，找出缺哪几块",
		"array_missing":      "先备份，再把盘补上：再坏一块就可能丢数据",
		"pool_failed":        "到机器上跑 zpool status，看是哪几块盘",
		"pool_degraded":      "先备份，再跑 zpool status 找出是哪块、换掉它",
		"memory_uncorrected": "找出是哪一条内存，换掉它",
		"spare_low":          "先备份，准备换盘",
		"wearing_out":        "不会当场坏，先安排换盘",
		"wear_high":          "确认有备份，安排换盘",
		"memory_corrected":   "一直这样的话，换掉那一条内存",
	},
	Also: "另外{item} {problem}", More: "还有 {n} 样",
	Back: "都回到平时的样子了", Gone: "那块盘已经不在这台机器上了", Off: "超过一天读不到它的盘，现在怎样看不到",
}

var jaHardware = HardwareCopy{
	Titled: "{host}：{item} {problem}", Unknown: "{host} のディスクまたはメモリが故障しかけています",
	Items: map[string]string{"disk": "ディスク {name}", "array": "ソフトウェア RAID {name}", "pool": "ZFS プール {name}", "memory": "メモリ"},
	Problems: map[string]string{
		"read_only": "が読み取り専用になりました", "failing": "が自ら故障を予告しています", "sectors_growing": "で読めないセクターが増えています", "array_inactive": "が起動していません", "array_missing": "でディスクが欠けています",
		"pool_failed": "が使えなくなりました", "pool_degraded": "でディスクが欠けています", "memory_uncorrected": "で訂正できないエラーが起きました", "spare_low": "の予備ブロックが残りわずかです",
		"wearing_out": "の寿命がまもなく尽きます", "wear_high": "の寿命が残りわずかです", "memory_corrected": "のエラー訂正が増えています",
	},
	Model: "型番 {model}",
	Notes: map[string]string{
		"read_only":          "もう書き込めません",
		"failing":            "ディスク自身の診断結果です",
		"sectors_growing":    "{from} 個から {n} 個に増えました",
		"array_inactive":     "上のデータは今使えません",
		"array_missing":      "全 {from} 台のうち {n} 台が欠けています。データは残っています",
		"pool_failed":        "上のデータは今使えません",
		"pool_degraded":      "データは残っています",
		"memory_uncorrected": "直近 1 日で {n} 回。プログラムの異常や再起動の原因になります",
		"spare_low":          "残り {n}%、ディスク自身が決めた {from}% を下回っています",
		"wearing_out":        "今の書き込み方だと、あと約 {n} 日です",
		"wear_high":          "{n}% を使いました。多くはまだしばらく使えます",
		"memory_corrected":   "直近 1 日で {n} 回。すべて訂正済みで、データは正しいままです",
	},
	Todo: map[string]string{
		"read_only":          "まだ読めるデータをコピーしてから、ディスクを交換してください",
		"failing":            "まずバックアップを取り、早めにディスクを交換してください",
		"sectors_growing":    "まずバックアップを取り、交換を準備してください",
		"array_inactive":     "マシン上で cat /proc/mdstat を見て、欠けているディスクを探してください",
		"array_missing":      "まずバックアップを取り、ディスクを補ってください。もう 1 台壊れるとデータを失うおそれがあります",
		"pool_failed":        "マシン上で zpool status を実行し、どのディスクか確認してください",
		"pool_degraded":      "まずバックアップを取り、zpool status でどのディスクか確認して交換してください",
		"memory_uncorrected": "どのメモリかを特定して交換してください",
		"spare_low":          "まずバックアップを取り、交換を準備してください",
		"wearing_out":        "すぐには壊れません。交換の予定を立ててください",
		"wear_high":          "バックアップを確認し、交換の予定を立ててください",
		"memory_corrected":   "続くようなら、そのメモリを交換してください",
	},
	Also: "ほかに{item} {problem}", More: "ほかに {n} 件",
	Back: "すべて普段の状態に戻りました", Gone: "そのディスクはもうこのマシンにありません", Off: "1 日以上ディスクを読めていないため、今の状態は分かりません",
}

var enHardware = HardwareCopy{
	Titled: "{host}: {item} {problem}", Unknown: "{host}: a disk or memory is failing",
	Items: map[string]string{"disk": "disk {name}", "array": "software RAID {name}", "pool": "ZFS pool {name}", "memory": "memory"},
	Problems: map[string]string{
		"read_only": "is read-only now", "failing": "says it is about to fail", "sectors_growing": "has more and more unreadable sectors", "array_inactive": "is not running", "array_missing": "is missing disks",
		"pool_failed": "is unusable", "pool_degraded": "is missing disks", "memory_uncorrected": "had errors it could not correct", "spare_low": "is almost out of spare blocks",
		"wearing_out": "is near the end of its life", "wear_high": "has used up most of its life", "memory_corrected": "is correcting more errors",
	},
	Model: "model {model}",
	Notes: map[string]string{
		"read_only":          "nothing can be written to it",
		"failing":            "this is the disk’s own verdict",
		"sectors_growing":    "from {from} to {n}",
		"array_inactive":     "the data on it is not available now",
		"array_missing":      "{n} of {from} disks missing; the data is still there",
		"pool_failed":        "the data on it is not available now",
		"pool_degraded":      "the data is still there",
		"memory_uncorrected": "{n} in the last day; they make programs fail and machines restart",
		"spare_low":          "{n}% left, below the disk’s own limit of {from}%",
		"wearing_out":        "about {n} days left at the current rate of writing",
		"wear_high":          "{n}% used; most disks still work for a while",
		"memory_corrected":   "{n} in the last day; all corrected, no data is wrong",
	},
	Todo: map[string]string{
		"read_only":          "copy off what can still be read, then replace the disk",
		"failing":            "back up first, then replace the disk soon",
		"sectors_growing":    "back up first and get a replacement ready",
		"array_inactive":     "run cat /proc/mdstat on the machine to see which disks are missing",
		"array_missing":      "back up first, then add a disk back: losing one more could lose data",
		"pool_failed":        "run zpool status on the machine to see which disks",
		"pool_degraded":      "back up first, then run zpool status to find the disk and replace it",
		"memory_uncorrected": "find out which memory module it is and replace it",
		"spare_low":          "back up first and get a replacement ready",
		"wearing_out":        "it will not fail on the spot; plan a replacement",
		"wear_high":          "make sure there is a backup and plan a replacement",
		"memory_corrected":   "if it keeps going, replace that memory module",
	},
	Also: "also, {item} {problem}", More: "{n} more",
	Back: "everything is back to normal", Gone: "that disk is no longer in this machine", Off: "its disks have not been readable for over a day, so how they are now is unknown",
}
