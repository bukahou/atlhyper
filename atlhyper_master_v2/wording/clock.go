package wording

// ClockCopy 集群的时钟与主控差得多、链路只采了一部分时的说法
type ClockCopy struct {
	Title         string
	Behind, Ahead string // {m} {s}：慢、快几分几秒
	NodeTitle     string // {object}：哪一台节点
	NodeBehind    string // {m} {s}：这台比别的机器慢、快几分几秒
	NodeAhead     string
	SampledTitle  string
	Sampled       string // {n}：只剩平时的百分之几
	FewerTitle    string
	Fewer         string // {n}：同上，没有入口可对，两种可能都写
	Back          string // {time}
}

var zhClock = ClockCopy{
	Title:        "集群时钟不对",
	Behind:       "检测照常，不急：集群的时钟比主控慢 {m} 分 {s} 秒，日志、链路、事件上写的时刻都差这么多。请检查两边机器的对时（NTP）",
	Ahead:        "检测照常，不急：集群的时钟比主控快 {m} 分 {s} 秒，日志、链路、事件上写的时刻都差这么多。请检查两边机器的对时（NTP）",
	NodeTitle:    "{object} 的时钟不对",
	NodeBehind:   "时钟比别的机器慢 {m} 分 {s} 秒，它上面的日志、链路写的时刻都差这么多。不急，检测照常；请检查这台的对时（NTP）",
	NodeAhead:    "时钟比别的机器快 {m} 分 {s} 秒，它上面的日志、链路写的时刻都差这么多。不急，检测照常；请检查这台的对时（NTP）",
	SampledTitle: "链路数据只剩一部分",
	Sampled:      "检测照常，不急：只剩平时的约 {n}%，多半是采样改了（入口数到的请求没有少）。没改过采样的话，看看采集器有没有丢数据。请求数、失败数会跟着变小，错误率与延迟照常看",
	FewerTitle:   "几个服务的请求一起少了",
	Fewer:        "好几个服务的请求同一刻都只剩平时的约 {n}%。可能真的没人访问了，也可能只是链路改成了只采一部分：先打开网站试一下，或看业务自己的数；都正常就是采样改了，不用管",
	Back:         "这几个服务的请求不比平时少了，从少下来到现在一共 {time}",
}

var jaClock = ClockCopy{
	Title:        "クラスターの時計のずれ",
	Behind:       "検知は通常どおりで、急ぎではありません。クラスターの時計がコントローラーより {m} 分 {s} 秒遅れていて、ログ・トレース・イベントの時刻はその分ずれています。両側のマシンの時刻同期（NTP）を確認してください",
	Ahead:        "検知は通常どおりで、急ぎではありません。クラスターの時計がコントローラーより {m} 分 {s} 秒進んでいて、ログ・トレース・イベントの時刻はその分ずれています。両側のマシンの時刻同期（NTP）を確認してください",
	NodeTitle:    "{object} の時計のずれ",
	NodeBehind:   "時計がほかのマシンより {m} 分 {s} 秒遅れていて、このノード上のログ・トレースの時刻はその分ずれています。検知は通常どおりで、急ぎではありません。このノードの時刻同期（NTP）を確認してください",
	NodeAhead:    "時計がほかのマシンより {m} 分 {s} 秒進んでいて、このノード上のログ・トレースの時刻はその分ずれています。検知は通常どおりで、急ぎではありません。このノードの時刻同期（NTP）を確認してください",
	SampledTitle: "トレースが一部しか届いていません",
	Sampled:      "検知は通常どおりで、急ぎではありません。普段の約 {n}% しか届いておらず、サンプリングの変更と思われます（入口のリクエスト数は減っていません）。変更していない場合は、コレクターでデータが落ちていないか確認してください。リクエスト数・失敗数は小さく見えますが、エラー率とレイテンシは通常どおり見られます",
	FewerTitle:   "複数のサービスで同時にリクエスト減",
	Fewer:        "複数のサービスのリクエストが同時に普段の約 {n}% まで減りました。本当にアクセスが止まったか、トレースのサンプリングを変えただけかのどちらかです。まずサイトを開くか業務側の数字を確認し、正常ならサンプリングの変更なので対応は不要です",
	Back:         "これらのサービスのリクエストは普段の水準に戻りました（減っていた時間：{time}）",
}

var enClock = ClockCopy{
	Title:        "Cluster clock is off",
	Behind:       "Not urgent, detection still works: the cluster’s clock is {m} min {s} s behind the controller’s, so times on logs, traces and events are off by that much. Check time sync (NTP) on both sides",
	Ahead:        "Not urgent, detection still works: the cluster’s clock is {m} min {s} s ahead of the controller’s, so times on logs, traces and events are off by that much. Check time sync (NTP) on both sides",
	NodeTitle:    "Clock of {object} is off",
	NodeBehind:   "its clock is {m} min {s} s behind the other machines, so times on its logs and traces are off by that much. Not urgent, detection still works; check its time sync (NTP)",
	NodeAhead:    "its clock is {m} min {s} s ahead of the other machines, so times on its logs and traces are off by that much. Not urgent, detection still works; check its time sync (NTP)",
	SampledTitle: "Only part of the traces are arriving",
	Sampled:      "Not urgent, detection still works: only about {n}% of the usual traces arrive, most likely because sampling was changed (ingress request counts did not drop). If nobody changed it, check whether the collector drops data. Request and failure counts look smaller; error rate and latency still hold",
	FewerTitle:   "Several services lost requests together",
	Fewer:        "Several services fell to about {n}% of their usual requests at the same moment. Either traffic really stopped, or tracing now samples only part of it: open the site or check your own business numbers first; if they look normal, sampling was changed and there is nothing to do",
	Back:         "Requests to these services are no longer below usual, after {time}",
}
