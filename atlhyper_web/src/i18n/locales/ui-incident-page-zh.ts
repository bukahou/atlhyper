/**
 * 事件详情页（/incidents/{id}）第一屏的文案：主卡（原因、怎么改、接下来做什么）、侧卡（恢复没有、影响）、时间线与收起的几块。
 * 判断与数由后端给，这里只有说法
 */
import { newUsualZh } from "./new-usual";

export const incidentPageZh = {
  ask: "问 AtlHyper",
  /** 写了补充说明点「重新调查」，后台正好在查 */
  noteNotIncluded: "已经在查了，这次的说明没有带上。写的字还留着，查完可以再交一次",
  /** 名字下面那一行：出问题的起止与多久 */
  span: { unknownEnd: "{at} 开始，不知道何时结束" },
  /** 没有深入查过时，自动写的初步看法 */
  quickLook: { title: "初步看法", likely: "最可能：{s}", unclear: "快速看过，还看不出原因", missing: "还差：{s}", old: "快速看过一眼，点开看当时写的", note: "事件开始时 AtlHyper 快速看了一眼写的（按 {time} 的情况），没有逐条查证，不是调查结论。" },
  main: {
    planned: "计划内的中断，不是故障",
    running: "AtlHyper 正在查，已经 {d}",
    queued: "AtlHyper 排着队等着查，已经等了 {d}",
    queuedWhy: "自动调查同时最多查 {n} 起，前面的查完就轮到这一起。不想等可以现在就查。",
    failed: "AtlHyper 没查完",
    none: "AtlHyper 还没查过",
    /** 没有深入查过，但自动写过一份初步看法 */
    noneQuick: "AtlHyper 还没深入查过",
    asOf: {
      recovered: "这份结论按 {time} 的情况查的，还没查完事件就恢复了，所以没有据此给出可执行的改动。",
      recurred: "这份结论按 {time} 的情况查的，还没查完事件就恢复过、又开始了新的一轮：看的是上一轮，所以没有据此给出可执行的改动，可以重新调查。",
      earlier_round: "这是上一轮的结论，按 {time} 的情况查的；事件 {since} 又开始了新的一轮，可以重新调查。",
    },
    why: "为什么断",
    how: "怎么处理",
    known: "已经知道",
    firstLook: "不想等的话，先看",
    release: "{at} 的发布，出问题前 {d}",
    releaseTags: "{name}：{from} → {to}",
    seeChange: "看改了什么",
    noRollback: "查清之前不建议直接回退",
    rerunLead: "有了新线索，补充说明让它再查一次",
  },
  /** 原因的两行，各写各的把握；没查清的写还不确定、最可能是什么、还差什么。lead：只放得下一句的地方，写明是哪一样 */
  cause: {
    lead: { root: "根本原因：{s}", direct: "直接原因：{s}（根本原因还不确定）", unclear: "没查清，最可能：{s}", gap: "没查清，还差：{s}" },
  },
  moments: {
    changed: "写这几行的提交",
    live: "随发布上线",
    first_seen: "第一次出现",
    release: "开始发布",
    started: "开始出问题",
    startedPlanned: "断开",
    reopened: "又出问题",
    overdue: "转成正常故障",
    recovered: "回落",
    recoveredPlanned: "恢复",
    closed: "确认恢复，关闭",
    notAfter: "不晚于 {at}",
  },
  fix: {
    title: "建议这样改",
    note: "AtlHyper 的建议，没编译也没测试过",
    copy: "复制",
    copied: "已复制",
    copyFailed: "没能复制",
    open: "在 GitHub 上看",
    more: "另外 {n} 条建议",
    noDiff: { no_suggestion: "", not_aligned: "这段写法和线上那个提交的原文对不上，只列出建议的写法", unreadable: "读不到线上那个提交的原文，只列出建议的写法" } as Record<string, string>,
  },
  next: { plans: "AtlHyper 能执行的改动", plansDone: "做了什么", omitted: "另有 {n} 份更早结束的没列出来。", leftover: "上一起事件留下的改动", leftoverHint: "没达标，但因为又另开了这一起，没有自动改回", leftoverFrom: "去看上一起" },
  locked: {
    title: { found: "原因查清了，要更高的权限才能看", partial: "直接原因查清了，根本原因还不确定；查到了什么要更高的权限才能看", unclear: "原因还没查清，查到了什么要更高的权限才能看", running: "AtlHyper 正在查原因，查到了什么要更高的权限才能看", failed: "原因还没查清，查到哪一步要更高的权限才能看", none: "原因还没查过" } as Record<string, string>,
    body: "你现在能看到的是什么时候出的问题、影响了谁、有没有恢复。",
    sep: "，",
  },
  newUsual: newUsualZh,
  side: {
    peak: "最高 {v}",
    impact: "影响",
    affected: "被连带",
    affectedAll: "看全部",
    source: "来源",
    error: "错误",
    previous: "上一起",
    next: "后一起",
    group: "同一组",
    release: "发布",
    view: "去看",
  },
  timeline: { title: "时间线", hint: "事件与有关的变更排在一起", noChange: "没有和这起事件有关的变更。", changesLoading: "有关的变更还在取…", changesFailed: "有关的变更没取到，上面只有事件自己的变化。", window: "看这段时间全集群的变更" },
  folds: {
    processAside: "{n} 步 · 用时 {d} · {model}",
    processHistory: "以前还查过 {n} 次",
  },
};

export type IncidentPageTranslations = typeof incidentPageZh;
