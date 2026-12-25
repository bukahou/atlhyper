package wording

// ClockCopy 集群的时钟与主控差得多、链路只采了一部分时的说法
type ClockCopy struct {
	Title         string
	Behind, Ahead string // {m} {s}：慢、快几分几秒
	SampledTitle  string
	Sampled       string // {n}：只剩平时的百分之几
}

var zhClock = ClockCopy{
	Title:        "集群时钟不对",
	Behind:       "检测照常，不急：集群的时钟比主控慢 {m} 分 {s} 秒，日志、链路、事件上写的时刻都差这么多。请检查两边机器的对时（NTP）",
	Ahead:        "检测照常，不急：集群的时钟比主控快 {m} 分 {s} 秒，日志、链路、事件上写的时刻都差这么多。请检查两边机器的对时（NTP）",
	SampledTitle: "链路数据只剩一部分",
	Sampled:      "检测照常，不急：只剩平时的约 {n}%，多半是采样改了（入口数到的请求没有少）。没改过采样的话，看看采集器有没有丢数据。请求数、失败数会跟着变小，错误率与延迟照常看",
}

var jaClock = ClockCopy{
	Title:        "クラスターの時計のずれ",
	Behind:       "検知は通常どおりで、急ぎではありません。クラスターの時計がコントローラーより {m} 分 {s} 秒遅れていて、ログ・トレース・イベントの時刻はその分ずれています。両側のマシンの時刻同期（NTP）を確認してください",
	Ahead:        "検知は通常どおりで、急ぎではありません。クラスターの時計がコントローラーより {m} 分 {s} 秒進んでいて、ログ・トレース・イベントの時刻はその分ずれています。両側のマシンの時刻同期（NTP）を確認してください",
	SampledTitle: "トレースが一部しか届いていません",
	Sampled:      "検知は通常どおりで、急ぎではありません。普段の約 {n}% しか届いておらず、サンプリングの変更と思われます（入口のリクエスト数は減っていません）。変更していない場合は、コレクターでデータが落ちていないか確認してください。リクエスト数・失敗数は小さく見えますが、エラー率とレイテンシは通常どおり見られます",
}

var enClock = ClockCopy{
	Title:        "Cluster clock is off",
	Behind:       "Not urgent, detection still works: the cluster’s clock is {m} min {s} s behind the controller’s, so times on logs, traces and events are off by that much. Check time sync (NTP) on both sides",
	Ahead:        "Not urgent, detection still works: the cluster’s clock is {m} min {s} s ahead of the controller’s, so times on logs, traces and events are off by that much. Check time sync (NTP) on both sides",
	SampledTitle: "Only part of the traces are arriving",
	Sampled:      "Not urgent, detection still works: only about {n}% of the usual traces arrive, most likely because sampling was changed (ingress request counts did not drop). If nobody changed it, check whether the collector drops data. Request and failure counts look smaller; error rate and latency still hold",
}
