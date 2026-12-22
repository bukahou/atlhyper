/**
 * 错误页与错误详情的中文文案。日文在 ui-errors-ja.ts。
 */
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

export const errorsZh = {
  crumb: "错误",
  title: "错误",
  desc: "同一种错误合并成一条。看它是新出现的还是老问题、什么时候开始的、影响了多少请求。",
  all: "全部",
  service: "服务",
  allServices: "全部服务",
  /** 「服务」下拉的一项：名字唯一时 */
  serviceOption: "{name}（{count}）",
  /** 同名的在几个命名空间里时带上命名空间 */
  serviceOptionNs: "{name} · {namespace}（{count}）",
  states: { new: "新出现", back: "又出现", rising: "变多", ongoing: "持续", known: "已知" } as Record<string, string>,
  classes: { server: "服务端的", client: "调用方的问题" } as Record<string, string>,
  clientRising: "调用方的问题（4xx 等）变多了：{n} 种这段时间共 {count} 次，是过去 {days} 天同一时段平均的 {factor} 倍以上。不开事件、不标红；认证或路由出了问题时常常这样，值得看一眼。",
  clientRisingShow: "只看调用方的问题",
  related: { downstream: "下游 {service} 也出错（同一个操作，多半是同一次失败）", upstream: "上游 {service} 调它时也出错（同一个操作，多半是同一次失败）", open: "看那一种" } as Record<string, string>,
  stats: {
    kinds: "错误种类",
    kindsUnit: "种",
    kindsChanged: "{fresh} 种新出现、{back} 种又出现、{rising} 种变多",
    kindsCalm: "都是持续的老问题",
    occurrences: "出现次数",
    occurrencesUnit: "次",
    occurrencesNote: "这段时间",
    requests: "出错的请求",
    requestsNote: "出过错的那些服务的请求里",
    top: "最集中的服务",
    topNote: "{n} 次，占 {pct}%",
    none: "没有",
  },
  chart: {
    title: "每个时段的错误次数",
    sub: "新出现或又出现的那几种单独一种颜色",
    fresh: "新出现或又出现的",
    old: "其余",
    empty: "这段时间没有出错。",
    unit: "{n} 次",
  },
  table: {
    title: "全部错误",
    aside: "按次数排 · 点一行看出错的位置",
    colError: "错误",
    colService: "服务",
    colCount: "这段时间",
    colAffected: "影响的请求",
    colFirst: "第一次出现",
    colLast: "最近一次",
    empty: "这段时间没有出错。",
    emptyState: "这段时间没有这种状态的错误。",
    call: "调用 {peer}：{operation}",
    callHidden: "调用别人：{operation}",
    callPathHidden: "调用别人（{method}，路径登录后可见）",
    callPathHiddenNoMethod: "调用别人（路径登录后可见）",
    status: "状态码 {code}",
    count: "{n} 次",
    affected: "{n} 条 · {pct}%",
    contentHidden: "登录后能看到错误信息原文、调的是谁与被调的路径。",
    truncated: "种类太多，只算了次数最多的那些。",
  },
  howClass:
    "怎么分两类：调用别人时对方回了 4xx（如查不到记录的 404、没登录的 401），按 OpenTelemetry 的约定在调用的那一段记成出错 —— 对调用方而言没成功，但不等于被调的服务坏了，归到「调用方的问题」；AtlHyper 的 AI 调工具时参数不对、查不到对象被退回给模型重来的，也归这一类。其余（5xx、超时、连不上、异常）是「服务端的」。服务的错误率、SLO 与这一页「需要注意」的判断只看服务端的。",
  howSame:
    "怎么算「同一种」：同一个服务里，错误类型相同、出错的操作相同，就合成一条；调用别人时出的错，再按调的是谁分开。操作有路由模板时按模板算，没有时路径里的编号折成 {id}（/tracks/1 与 /tracks/1892 算同一个）。错误信息里的编号、地址这些会变的部分不参与比较。没有带错误类型的，按服务和操作分开。",
  rules: {
    back: "「又出现」：停了 {hours} 小时以上又有了。",
    rising: "「变多」：次数是过去 {days} 天同一时段平均的 {factor} 倍以上。",
    noRising: "这段时间超过一天，不比同一时段，也就不标「变多」。",
  },
  detail: {
    notFound: "找不到这一种错误。可能已经过了保留期，或者刚出现、还没记下来（一两分钟后再看）。",
    quiet: "这段时间没有出现",
    regrouped: "这种错误是按旧的分法记的，分法改了以后还没再出现过：同一批错误现在可能记在别的种类下。",
    regroupedLink: "看 {service} 现在的错误",
    // 打开的是按命名空间与环境分开之前的链接：数是几种合起来的，下面列出现在分成的几种
    // 这一种怎么分成了几种（后端给 splitBy 码）
    splitInto: {
      namespace_env: "错误现在按命名空间与环境分开记：这一种现在分成了 {n} 种，下面的数是它们合起来的。",
      exception_type: "异常类型现在也认同一段的日志记录：这一种里异常记在日志上的，按异常类型分出了 {n} 种，下面的数只算还留在这一种里的。",
    } as Record<string, string>,
    splitOpen: { namespace_env: "看 {namespace} · {env}", exception_type: "看 {type}" } as Record<string, string>,
    actions: { traces: "看链路", logs: "看日志", ask: "问 AtlHyper", known: "标为已知", isKnown: "已标为已知", knownToast: "已标为已知", failed: "没标上，请重试", askQ: "{service} 的「{type}」错误（{operation}）是怎么回事？为什么会出现，该怎么处理？", askQNoType: "{service} 的错误（{operation}）是怎么回事？为什么会出现，该怎么处理？" },
    stats: {
      count: "这段时间",
      countUnit: "次",
      countSince: "这一回 {at} 起",
      affected: "影响的请求",
      affectedUnit: "条",
      affectedNote: "{service} 的请求里占 {pct}%",
      first: "第一次出现",
      episodes: "一共出现过",
      episodesUnit: "回",
      episodesNote: "每一回之间至少停了 {hours} 小时",
    },
    chart: { title: "每个时段出现几次", killed: "同一段时间这个服务被终止的容器", kill: "{at} · {pod}（{reason}）", empty: "这段时间没有出现。" },
    dims: { title: "都出在哪", aside: "出错的请求有什么共同点", fields: { pod: "Pod", version: "版本", node: "节点" } as Record<string, string>, empty: "这段时间没有出错的请求。", only: "都出在{list}。", onlyItem: "{field} {value}", onlySep: "、" },
    stack: {
      title: "出错的位置",
      aside: "从出错的那一行往外，一层一层是谁调用的",
      top: "出错在这里",
      lib: "另外 {n} 层是框架和标准库",
      showLib: "展开",
      // 在这个服务的仓库里、但文件是生成的那一帧
      generated: "生成的代码",
      hideLib: "收起",
      empty: "没有调用栈（或格式认不出来），按操作归类。",
      truncated: "层数太多，只列了前面的。",
      codeLocation: "日志里记的源码位置：{at}",
      // 异常来自哪里（后端给码）
      source: { span_event: "异常来自 span 事件", log_record: "异常来自日志记录", status_message: "只有状态" } satisfies Record<Exclude<NonNullable<Schemas["ErrorSampleView"]["errorSource"]>, "">, string> as Record<Exclude<NonNullable<Schemas["ErrorSampleView"]["errorSource"]>, "">, string>,
    },
    episodes: { title: "以前出现过的", aside: "同一种错误的每一回", started: "{at} 起 · {n} 次", ongoing: "还在出现", ended: "{at} 结束", incident: "看事件", empty: "还没有记下的回合（刚出现的要等一两分钟）。" },
    samples: { title: "样例请求", aside: "全部链路 →", duration: "{at} · {ms}", empty: "这段时间没有出错的请求。", root: "请求 {operation}（{service}）", peer: "调 {peer}", status: "状态码 {code}" },
    logs: { title: "同一条请求的日志", aside: "全部日志 →", empty: "这条样例请求没有日志。" },
    locks: { content: "出错的位置与样例请求要登录后才能看。访客能看到次数和趋势；代码位置和错误信息里可能带业务数据。", logs: "日志的内容要登录后才能看。" },
  },
};
