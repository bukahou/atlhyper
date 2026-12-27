package wording

// TimedCopy 写得出多久、什么时候的几句；写不出的用 SummaryCopy 里同名的那一句
type TimedCopy struct {
	// ReoccurringIn 反复出现，这一轮多久里第几次、每次大约多久：{span} {n} {each} {rest}
	ReoccurringIn string
	// ReoccurringBlinks 同上，每次不到一分钟：{span} {n} {rest}
	ReoccurringBlinks string
	CertToday         string // {host} {at}：不到一天就过期
	CertGone          string // {host} {at}：过期了
	// ConditionTooLow 反复过线，这一阵子的数一直就在线的上下（ConditionTooHigh：低于线才报的）：{span} {low} {high}
	ConditionTooLow, ConditionTooHigh string
	// TelemetryNoDataFor 监控数据断了多久：{span}
	TelemetryNoDataFor, TelemetryQueryFailedFor string
	// MissedOne 断着的时候坏过又好了的：{back}（监控数据又有了）{list}；MissedMany 不止一个
	MissedOne, MissedMany string
	// MissedKinds 怎么坏的（aiops.Trouble）→ {name} {n}
	MissedKinds map[string]string
}

var zhTimed = TimedCopy{
	ReoccurringIn:           "{span}里第 {n} 次了，每次大约 {each}：{rest}",
	ReoccurringBlinks:       "{span}里第 {n} 次了，每次不到 1 分钟：{rest}",
	CertToday:               "{host} 的证书不到一天就过期（{at}），没有续期的迹象",
	CertGone:                "{host} 的证书已经过期（{at}）",
	ConditionTooLow:         "；最近 {span}一直在 {low}–{high} 之间，这条线多半定得太低",
	ConditionTooHigh:        "；最近 {span}一直在 {low}–{high} 之间，这条线多半定得太高",
	TelemetryNoDataFor:      "已经 {span}没有新的监控数据，应用好不好现在不知道：先看 Station 里的采集器",
	TelemetryQueryFailedFor: "存监控数据的 ClickHouse 已经 {span}查不了，应用好不好现在不知道：先看它在不在跑",
	MissedOne:               "{back}；断着的时候 {list}，已经好了",
	MissedMany:              "{back}；断着的时候 {list}，都已经好了",
	MissedKinds:             map[string]string{"failing": "{name} 失败过大约 {n} 分钟", "slow": "{name} 慢过大约 {n} 分钟"},
}

var jaTimed = TimedCopy{
	ReoccurringIn:           "{span}で {n} 回目、毎回およそ {each}：{rest}",
	ReoccurringBlinks:       "{span}で {n} 回目、毎回 1 分未満：{rest}",
	CertToday:               "{host} の証明書はあと 1 日以内に期限切れです（{at}）。更新の形跡がありません",
	CertGone:                "{host} の証明書は期限切れです（{at}）",
	ConditionTooLow:         "。直近 {span}はずっと {low}–{high} の範囲で、このしきい値は低すぎる可能性が高いです",
	ConditionTooHigh:        "。直近 {span}はずっと {low}–{high} の範囲で、このしきい値は高すぎる可能性が高いです",
	TelemetryNoDataFor:      "新しい監視データが {span}届いていません。アプリの状態は今わかりません：まず Station のコレクターを確認してください",
	TelemetryQueryFailedFor: "監視データを保存する ClickHouse を {span}照会できません。アプリの状態は今わかりません：まず ClickHouse が動いているか確認してください",
	MissedOne:               "{back}。途絶中に {list}、すでに回復済み",
	MissedMany:              "{back}。途絶中に {list}、いずれも回復済み",
	MissedKinds:             map[string]string{"failing": "{name} が約 {n} 分間失敗", "slow": "{name} が約 {n} 分間遅延"},
}

var enTimed = TimedCopy{
	ReoccurringIn:           "Happened {n} times in {span}, about {each} each: {rest}",
	ReoccurringBlinks:       "Happened {n} times in {span}, less than a minute each: {rest}",
	CertToday:               "The certificate of {host} expires in less than a day ({at}), with no sign of renewal",
	CertGone:                "The certificate of {host} has expired ({at})",
	ConditionTooLow:         "; it has stayed between {low} and {high} for the last {span}, so this line is probably set too low",
	ConditionTooHigh:        "; it has stayed between {low} and {high} for the last {span}, so this line is probably set too high",
	TelemetryNoDataFor:      "No new monitoring data for {span}, so AtlHyper can’t tell whether your apps are fine: check the collector in the Station first",
	TelemetryQueryFailedFor: "ClickHouse, which stores the monitoring data, hasn’t answered queries for {span}, so AtlHyper can’t tell whether your apps are fine: check whether it is running",
	MissedOne:               "{back}; meanwhile {list}, fine again now",
	MissedMany:              "{back}; meanwhile {list}, all fine again now",
	MissedKinds:             map[string]string{"failing": "{name} failed for about {n} min", "slow": "{name} was slow for about {n} min"},
}
