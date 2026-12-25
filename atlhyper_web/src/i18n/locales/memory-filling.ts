/**
 * 「内存快到上限」：事件页那张卡片的文字，与设置页「怎么判断」那一段
 */
export interface MemoryFillingCopy {
  title: string;
  /** {container} {pod} {now} {limit} {since} {perHour} */
  now: string;
  /** {from} {to} */
  full: string;
  /** {n}：一起在涨的有几个 Pod */
  pods: string;
  limitLine: string;
  earliest: string;
  latest: string;
  empty: string;
  advice: string;
}

export const memoryFillingZh: MemoryFillingCopy = {
  title: "内存快到上限",
  now: "{pod} 的容器 {container}：现在 {now}，上限 {limit}；从 {since} 起平均每小时涨 {perHour}",
  full: "照这样涨，大约 {from} 到 {to} 之间到上限，到了会被系统终止",
  pods: "一共 {n} 个 Pod 在涨，这是最先到的一个",
  limitLine: "上限 {limit}",
  earliest: "最早",
  latest: "最晚",
  empty: "还没有内存数据",
  advice: "现在重启能顶一阵，内存从头算起；再查它为什么一直涨。确实需要这么多的，调高上限。曲线看的是最近一次启动以来，最多一天",
};

export const memoryFillingJa: MemoryFillingCopy = {
  title: "メモリが上限に近づいています",
  now: "{pod} のコンテナ {container}：現在 {now}、上限 {limit}。{since} から 1 時間あたり平均 {perHour} 増えています",
  full: "このまま増えると {from} 〜 {to} ごろに上限に達し、強制終了されます",
  pods: "合計 {n} 件の Pod で増えており、最も早く達するものです",
  limitLine: "上限 {limit}",
  earliest: "早ければ",
  latest: "遅くとも",
  empty: "メモリのデータがまだありません",
  advice: "再起動すればメモリは最初からになり、いったんしのげます。そのうえで増え続ける原因を調べてください。本当に必要な量であれば上限を引き上げます。グラフは直近の起動以降、最長 1 日分です",
};

export const memoryFillingEn: MemoryFillingCopy = {
  title: "Memory about to reach its limit",
  now: "Container {container} in {pod}: {now} now, limit {limit}, up {perHour} per hour on average since {since}",
  full: "At this rate it reaches the limit between {from} and {to}, and is then killed",
  pods: "{n|Pod|Pods} growing; this is the first to get there",
  limitLine: "Limit {limit}",
  earliest: "Earliest",
  latest: "Latest",
  empty: "No memory data yet",
  advice: "A restart buys some time because memory starts over; then find out why it keeps growing. If it really needs this much, raise the limit. The curve covers the time since the last start, up to one day",
};

/** 设置页「怎么判断」：{ahead} {rise} {near} {days} {usualDays} {fresh} {long} */
export const memoryFillingHow = {
  zh: "设了内存上限的容器，照现在的样子涨下去，{ahead}以内会到上限，就提前通知一次，写明大约几点到；之后一天提醒一次。\n要连着涨满 {rise}、用到上限的 {near}% 以上，还要明显高过它最近 {usualDays} 天里自己停下来过的最高处。整整涨了一天、中间没落回来过的，用到 {long}% 就说。认识不满 {days} 天的工作负载还不知道它涨到哪里会停，用到 {fresh}% 才说。\n刚启动涨一段就停住的、回收之后落回来的、白天涨夜里回落的不算；定时任务不看。已经在上限附近突然冲上去的来不及提前说，到了上限由「容器出问题」通知。用量取自 metrics-server，没装的集群看不了。\n不再涨了、重启了、上限调高了，就算恢复",
  ja: "メモリ上限を設定したコンテナが、このまま増えると{ahead}以内に上限に達するとき、事前に 1 度通知し、いつごろ達するかを書きます。その後は 1 日 1 回です。\n{rise}続けて増えていて、上限の {near}% 以上を使い、さらに直近 {usualDays} 日のうちに自然に止まった最高値を明らかに超えていることが条件です。丸 1 日増え続けて一度も下がっていないものは {long}% から対象です。見始めて {days} 日未満のワークロードは、どこで止まるかまだ分からないため {fresh}% からです。\n起動直後に増えて止まるもの、回収後に下がるもの、昼に増えて夜に下がるものは対象外で、定期ジョブは見ません。上限の近くから急に跳ね上がった場合は事前に通知できず、上限に達した時点で「コンテナの異常」が通知します。使用量は metrics-server から取るため、入っていないクラスタでは見られません。\n増加が止まる、再起動する、上限が引き上げられると回復とします",
  en: "When a container with a memory limit would reach it within {ahead} at the current rate, it is notified once in advance with roughly when that happens, then once a day.\nIt must have grown for {rise} without a break, use at least {near}% of the limit, and be clearly above the highest level where it stopped on its own in the last {usualDays} days. One that grew for a whole day without falling back counts from {long}%. For a workload seen for less than {days} days, where it stops isn’t known yet, so it counts from {fresh}%.\nMemory that grows after a start and then stops, falls back after a collection, or rises by day and falls at night doesn’t count, and scheduled jobs aren’t watched. A sudden jump from near the limit can’t be announced in advance; “Container problems” reports it when the limit is hit. Usage comes from metrics-server, so clusters without it aren’t watched.\nIt counts as recovered once memory stops growing, the container restarts or the limit is raised",
};
