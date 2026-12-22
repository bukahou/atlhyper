/**
 * 出错的地方到代码（错误详情「出错的位置」的第二层、「新引入还是旧问题」卡、片段、提交改了什么、修改历史）的中文文案。日文在 ui-codelocate-ja.ts。
 * 靠什么定位的、把握、原因、结论都按后端给的码取；码表绑规格生成的枚举（后端加一个码、重新生成后少键编译不过）。
 */
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];
type Table<K extends string> = Record<K, string>;
type View = Schemas["ErrorCodeView"];
type Origin = Schemas["CodeOrigin"];

// 定位的原因（「新引入还是旧问题」在定位整个失败时也按这些码说原因）
const locateReasons = {
  no_stack: "样例里没有调用栈",
  stack_unrecognized: "有调用栈，但格式认不出",
  no_own_frame: "调用栈里没有一帧在这个服务的仓库里",
  no_log_location: "日志没带源码位置（code.file.path / code.line.number）",
  no_span_code: "出错那一段没带 code.*",
  no_code_source: "不知道这个服务的仓库（在设置 · 代码来源里看缺什么、可以登记）",
  repo_not_readable: "仓库读不了（私有且不在可读名单里、不在 GitHub，或没连 GitHub）",
  revision_unknown: "不知道出错的 Pod 跑的是哪个提交",
  not_in_repo: "记下的文件在线上那个提交里找不到",
  tree_truncated: "仓库的目录树太大，GitHub 没给全（逐个试读过）",
  no_route: "出错那一段没有路由（http.route），没法按路由搜",
  search_no_match: "按路由搜不到，或搜到的不在线上那个提交里",
  search_only_tests: "按路由搜到的都是测试文件，不当成出错的地方",
  search_rate_limited: "代码搜索限流中（每分钟 10 次），稍后再看",
  github_rate_limited: "GitHub 限流中，稍后再看",
  github_failed: "调 GitHub 没成功",
  call_budget_exhausted: "这一次打开调 GitHub 的次数用完了，有几步没做",
  content_hidden: "调用栈与样例要 traces.read 才看得到",
  no_samples: "这段时间里没有样例",
  sample_revision_unknown: "认不出出错的样例跑的是哪个提交（Pod 已换掉），按服务现在线上的提交定位，行号可能对不上",
  only_generated: "对到的只有生成的代码（文件头标着不要手改），没当成出错的地方",
  generated_unchecked: "有文件没读到文件头，没判是不是生成的代码，先按自己的代码算",
} satisfies Table<View["reasons"][number]>;

export const codeLocateZh = {
  loading: "正在对到代码……",
  failed: "没对到代码（接口出错），稍后再看",
  method: {
    stack: "按调用栈定位",
    log_location: "按日志记的源码位置定位（日志写在这一行，不一定是出错的那一行）",
    span_code: "按出错那一段上记的 code.* 定位",
    search: "按路由在代码里搜到的候选（只搜默认分支，把握低）",
    none: "定位不到",
  } satisfies Table<View["method"]>,
  precision: { line: "到行", function: "到函数", candidates: "只有候选", none: "" } satisfies Table<View["precision"]>,
  reasons: locateReasons,
  source: "{repo} @ {short}",
  sampleRevision: { "": "", pod: "", history: "出错的 Pod 已换掉，按那时在线的版本", version: "出错时几个版本同时在线，按样例的版本号认出", unknown: "" } satisfies Table<Schemas["CodeSourceRef"]["sampleRevision"]>,
  match: { exact: "", ambiguous: "几处一样的文件：", not_found: "", skipped: "" } satisfies Table<Schemas["ErrorCodeFrame"]["match"]>,
  primary: "出错的地方",
  candidates: "候选",
  openFile: "在 GitHub 上看",
  snippet: {
    loading: "正在读这几行……",
    failed: "这几行没读到",
    withheld: "凭据类文件，不给内容",
    redacted: "其中疑似凭据的值已替换",
  },
  origin: {
    title: "新引入还是旧问题",
    aside: "按出错那几行最后的改动、它随哪次发布上线、这种错误第一次出现判断",
    verdict: { introduced: "新引入", preexisting: "旧问题", unknown: "判断不了" } satisfies Table<Origin["verdict"]>,
    reasons: {
      ...locateReasons,
      error_before_change: "这种错误在改这几行的提交上线之前就有了",
      code_unchanged_since_before_history: "这几行在有记录的最早一次发布之前就是这样，这种错误是之后才出现的（旧问题新发现）",
      location_not_precise: "出错的位置只有候选或只到函数，不做判断",
      revision_unknown: "不知道出错的 Pod 跑的是哪个提交",
      blame_failed: "按行追溯没成功",
      no_history: "没有这个工作负载的版本历史",
      change_not_live: "有记录的发布都不包含这个改动",
      history_too_short: "这几行与这种错误都早于有记录的最早一次发布，看不出先后",
      first_seen_unknown: "不知道这种错误第一次出现在什么时候",
      error_group_too_old: "这种错误比保留期还老，第一次出现只知道「早于」",
      github_rate_limited: "GitHub 限流中，稍后再看",
      github_failed: "调 GitHub 没成功",
      call_budget_exhausted: "这一次打开调 GitHub 的次数用完了",
      content_hidden: "调用栈与样例要 traces.read 才看得到",
    } satisfies Table<Origin["reasons"][number]>,
    lines: "看的行：{path} 第 {from}–{to} 行",
    lastChange: "这几行最后的改动",
    liveSince: "随发布上线、新版本开始运行",
    firstSeen: "这种错误第一次出现",
    beforeHistory: "早于有记录的最早一次发布（{from}）",
    notInHistory: "有记录的发布都不包含它",
    floor: "（比保留期还老，真正的更早）",
    gap: "上线后 {gap} 第一次出现",
    none: "—",
    releasesBefore: "第一次出现之前的发布",
    release: "{at} 开始运行 · {from} → {to} · {n} 个提交",
    notCompared: "{at} 开始运行 · {from} → {to} · 没比较成",
    touched: "改了栈上的文件：{files}",
    limits: "只看「这几行最后谁改的」，看不到别处改了导致这里出错；版本历史只有 AtlHyper 自己记下的那一段。",
    showCommit: "看这个提交改了什么",
    showHistory: "看这个文件的修改历史",
    hide: "收起",
  },
  // 调查报告里的代码三栏（事件详情 · 调查报告）
  report: {
    locations: "代码位置",
    origin: "新引入还是旧问题",
    originAside: "交报告时后端的判断（不是模型写的）",
    fixes: "代码修改建议",
    role: { error_site: "出错的地方", caller: "调用方", cause: "真正的原因所在", config: "配置" } satisfies Table<Schemas["InvestigationCodeLocation"]["role"]>,
    at: "{path}:{from}–{to} @ {short}",
    atLine: "{path}:{from} @ {short}",
    showLines: "看这几行",
    hideLines: "收起",
    locatedAt: "{service} 的一种错误 · 后端定位于 {at}",
    changed: "报告之后又有变化：现在的判断是「{verdict}」",
    suggestion: "建议的写法（建议，未编译未测试）",
    copy: "复制",
    copied: "已复制",
    copyFailed: "复制失败",
  },
  commit: { loading: "正在读这个提交……", failed: "这个提交没读到", files: "{shown} / {total} 个文件", filesClipped: "{shown} 个文件（GitHub 只给了一部分）", patchClipped: "（改动太长，只给了前面的）", withheld: "凭据类文件，不给改动" },
  history: {
    loading: "正在读修改历史……", failed: "修改历史没读到", empty: "从线上的提交往回，没有改这个文件的提交",
    live: { history: "随 {rev} 上线（{at} 开始运行）", before_history: "早于有记录的发布", unknown: "不知道随哪次发布上线" } satisfies Table<Schemas["CodePathCommit"]["liveBasis"]>,
  },
};
