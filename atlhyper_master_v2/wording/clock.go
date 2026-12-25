package wording

// ClockCopy 集群的时钟与主控差得多时的说法
type ClockCopy struct {
	Title         string
	Behind, Ahead string // {m} {s}：慢、快几分几秒
}

var zhClock = ClockCopy{
	Title:  "集群时钟不对",
	Behind: "集群的时钟比主控慢 {m} 分 {s} 秒。检测照常；但日志、链路、事件上写的时刻都差这么多。请检查两边机器的对时（NTP）",
	Ahead:  "集群的时钟比主控快 {m} 分 {s} 秒。检测照常；但日志、链路、事件上写的时刻都差这么多。请检查两边机器的对时（NTP）",
}

var jaClock = ClockCopy{
	Title:  "クラスターの時計のずれ",
	Behind: "クラスターの時計がコントローラーより {m} 分 {s} 秒遅れています。検知は通常どおりですが、ログ・トレース・イベントの時刻はその分ずれています。両側のマシンの時刻同期（NTP）を確認してください",
	Ahead:  "クラスターの時計がコントローラーより {m} 分 {s} 秒進んでいます。検知は通常どおりですが、ログ・トレース・イベントの時刻はその分ずれています。両側のマシンの時刻同期（NTP）を確認してください",
}

var enClock = ClockCopy{
	Title:  "Cluster clock is off",
	Behind: "The cluster’s clock is {m} min {s} s behind the controller’s. Detection still works, but times on logs, traces and events are off by that much. Check time sync (NTP) on both sides",
	Ahead:  "The cluster’s clock is {m} min {s} s ahead of the controller’s. Detection still works, but times on logs, traces and events are off by that much. Check time sync (NTP) on both sides",
}
