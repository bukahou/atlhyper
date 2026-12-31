/**
 * 每次发布之后有没有变差的中文文案：总览与变更页每条发布后面那一句、服务清单行里那一句。
 * 判断、点名、先后都由后端给（ReleaseAfter / ReleaseOutcome），这里只有说法。日文在 ui-release-after-ja.ts。
 */
import type { components } from "@/types/api.gen";

type State = components["schemas"]["ReleaseAfterState"];
type Plain = Exclude<State, "still_worse" | "recovered" | "unclear" | "replaced_worse" | "already_worse" | "already_recovered" | "blip">;
type Worse = Exclude<State, Plain>;
type Kind = "gone" | "errors" | "slower";

export const releaseAfterZh = {
  services: "{n} 个服务",
  // 几个服务里只有几个是这样：「3 个请求太少，看不出」
  some: "{n} 个{text}",
  // 点名：「svc-a、svc-b 变慢了」「svc-a、svc-b、svc-c 等 6 个变慢了」
  named: "{names} {text}",
  namedMore: "{names} 等 {n} 个{text}",
  justNow: "刚发布，还在看",
  plain: {
    watching: "刚发布 {n} 分钟，还在看",
    fine_so_far: "头 {n} 分钟没有变差",
    fine: "之后没有变差",
    replaced: "{n} 分钟后又发了一版，没来得及看出来",
    few_samples: "请求太少，看不出",
    few_after_switch: "换完之后的请求太少，看不出",
    no_requests: "之后没有请求",
    no_baseline: "还不知道平时的样子，比不出",
    unread: "之后怎么样没查到",
  } satisfies Record<Plain, string> as Record<string, string>,
  worse: {
    still_worse: { gone: "发布后请求几乎没了", errors: "错误变多了", slower: "变慢了" },
    recovered: { gone: "请求几乎没了过，已经回来了", errors: "错误变多过，已经好了", slower: "变慢过，已经好了" },
    unclear: { gone: "请求几乎没了，现在看不出回来了没有", errors: "错误变多过，现在请求太少，看不出好了没有", slower: "变慢过，现在请求太少，看不出好了没有" },
    replaced_worse: { gone: "请求几乎没了，之后又发了一版", errors: "错误变多过，之后又发了一版", slower: "变慢过，之后又发了一版" },
    // 发布之前就在变差的：不是这次发布带来的
    already_worse: { gone: "发布前请求就几乎没了，之后没有变化", errors: "发布前就在出错，之后没有更多", slower: "发布前就在变慢，之后没有更慢" },
    already_recovered: { gone: "发布前请求就几乎没了，之后回来了", errors: "发布前就在出错，之后好了", slower: "发布前就在变慢，之后好了" },
    // 只在换版那几分钟：不算这次发布变差了，后面跟着 plain.fine；n 是失败了几个请求
    blip: { gone: "换版时请求断过一下", errors: "换版时出过错（失败 {n} 个请求）", slower: "换版时慢了一下" },
  } satisfies Record<Worse, Record<Kind, string>> as Record<string, Record<Kind, string>>,
  // 服务清单行里那一句：什么时候发布的、哪一项、从多少到多少
  row: {
    lead: "{at} 发布后{what}",
    slower: "变慢了：{metric} {before} → {after}",
    slowerUsual: "变慢了：{metric} {after}，平时最多 {usual}",
    gone: "请求几乎没了：每分钟 {before} 个 → {after} 个",
    errors: "错误变多了：错误率 {before} → {after}",
    errorsUsual: "错误变多了：错误率 {after}，平时最多 {usual}",
  },
};

/** 服务详情顶上那句、总览「值得看一眼」、依赖图里关于发布的几句（usePhraseText 按代码取） */
export const releaseCodesZh = {
  "watch.release_slower": "{at} 发布后变慢了：{metric} 从 {beforeMs}变成 {afterMs}，还没到报警的程度",
  "watch.release_slower_usual": "{at} 发布后变慢了：P99 到了 {afterMs}，平时最多 {usualMs}，还没到报警的程度",
  "watch.release_gone": "{at} 发布后请求几乎没了：每分钟从 {beforePerMin} 个变成 {afterPerMin} 个，看新版接不接得到请求",
  "watch.release_errors": "{at} 发布后错误变多了：错误率到了 {afterPct}%，平时最多 {usualPct}%，还没到报警的程度",
  "brief.scope_but": "其余的都和平时一样，一共看着 {services} 个服务、{hosts} 个对外网址、{nodes} 台节点。",
  "brief.release_slower": "{name} 发布后变慢了，见下面。",
  "brief.release_gone": "{name} 发布后请求几乎没了，见下面。",
  "brief.release_errors": "{name} 发布后错误变多了，见下面。",
  "brief.release_worse": "{name} 等 {count} 个服务发布后变差了，见下面。",
  "brief.unsure": "{count} 个服务还说不准，平时的样子还在学。",
  "services.ok_some": "{ok} 个服务正常。",
  "services.unsure": "{count} 个还说不准，平时的样子还在学。",
  "service.release_slower": "{at} 发布后变慢了：{metric} 从 {beforeMs} 到 {afterMs}（和发布前 {minutes} 分钟比）。",
  "service.release_slower_usual": "{at} 发布后变慢了：P99 到了 {afterMs}，平时最多 {usualMs}。",
  "service.release_gone": "{at} 发布后请求几乎没了：每分钟从 {beforePerMin} 个到 {afterPerMin} 个（和发布前 {minutes} 分钟比）。先看新版接不接得到请求：端口、路由、就绪检查。",
  "service.release_errors": "{at} 发布后错误变多了：错误率到了 {afterPct}%，平时最多 {usualPct}%。",
  "service.release_recovered": "{at} 那次发布后变差过，已经好了。",
  "service.release_unclear": "{at} 那次发布后变差过，现在的请求太少，看不出好了没有。",
  "service.release_watching": "{at} 刚发布，才过了 {minutes} 分钟，还在看有没有变差。",
  "service.release_already": "{at} 那次发布之前就在变差了，之后没有更差：不是那次发布带来的。",
  "service.release_fixed": "{at} 那次发布之前就在变差，发布之后好了。",
  "service.release_unread": "最近一次发布之后有没有变差，没查到。",
  "map.release_worse": "{count} 个服务发布之后变差了，还没好，先看 {first}。",
};
