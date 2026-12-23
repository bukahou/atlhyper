/**
 * 事件详情弹窗（结论、关键证据、下一步、成员、时间线、历史与 AI 分析）的翻译类型
 *
 * 从 i18n.ts 拆出来单放：i18n.ts 已经很长。挂在 t.aiops.detail 下。
 * 带 {xxx} 的文案是模板，由 components/incident-*.ts 里的纯函数填入。
 */
import type { components } from "@/types/api.gen";
import type { IncidentRecurRule, IncidentSignal, IncidentTimelineKind } from "./incident-view";

type Schemas = components["schemas"];

export interface IncidentDetailTranslations {
  clusterLabel: string;

  // 结论
  ongoingFor: string;
  /** 风险已回落、正在确认：{duration} 持续了多久（到回落为止），{remaining} 还要稳多久（后端给） */
  clearingFor: string;
  /** 服务实际恢复：{time} */
  actualRecovery: string;
  /** 拿不到服务恢复的时刻时：改说风险回落的时刻 {time}，并说明为什么（{kind} = 主体的类型） */
  riskFell: { no_ready_state: string; not_observed: string };
  /** 失联关闭：两个时刻都没有 */
  actualRecoveryLost: string;
  /** 这一项证据不足（后端给哪一路 source、沿用还是没采到 state、最后可信时间）：line 带 {source} {state} {time}，不知道时间用 lineNoTime */
  evidenceGaps: {
    line: string;
    lineNoTime: string;
    /** 跟在后面的一句：采集恢复前事件停在当前状态 */
    note: string;
    /** 规格生成的枚举（少键编译不过） */
    sources: Record<Schemas["AIOpsEvidenceGap"]["source"], string>;
    states: Record<Schemas["AIOpsEvidenceGap"]["state"], string>;
  };
  lastedFor: string;
  startedAtShort: string;
  escalatedAtShort: string;
  notEscalated: string;
  noRecurrence: string;
  recurredTimes: string;
  /** 复发过的时长后面：几段相加 */
  episodesSum: string;
  /** 失联关闭：不知道何时结束（不写时长） */
  endUnknown: string;
  /** 复发过的：最后一段（第 {n} 段）从 {time} 开始 */
  segmentStartedAt: string;
  /** 这一轮不止一段、又不是从事件开始起：这一轮（第 {from}–{to} 段）从 {time} 开始 */
  roundStartedAt: string;
  /** 恢复后再出问题算不算同一起，按这起事件适用的那一种写：{within} 另开的门槛 */
  /** 恢复观察中：观察期 {hours} 小时、到 {closeAt} 没再出问题就关闭（后端给观察期与预计关闭时刻） */
  observation: string;
  observationNoTime: string;
  /** 观察期为 0（计划内的中断）：已确认恢复、等下一次检查时关闭 */
  observationNone: string;
  /** 维护时段里已确认恢复、时段还没结束：{closeAt} 时段结束的时刻 */
  observationWindow: string;
  recurRule: Record<IncidentRecurRule, string>;
  /** recurRule = expected、原因是维护时段的 */
  recurRuleWindow: string;
  /** 这一起接在前一起后面：{gap} 前一起恢复到这一起开始稳定了多久、{start} {end} 前一起的起止；gapUnknown 是不知道稳定了多久时 */
  previousIncident: { text: string; gapUnknown: string; view: string };
  /** 这一起后面另开了一起：{gap} 这一起恢复到后一起开始稳定了多久、{start} 后一起的开始 */
  nextIncident: { text: string; gapUnknown: string; view: string };
  headline: {
    /** 成员全部中招：{total} {noun} {what} */
    allMembers: string;
    /** 部分成员中招：{total} {noun} {affected} {what} */
    someMembers: string;
    /** 单个成员的主体（Pod / Node / Service 等）：{type} {what} */
    single: string;
    /** 工作负载不可用这类主体级信号：{type} {percent} */
    workloadUnavailable: string;
    workloadUnavailableNoPercent: string;
    /** 主证据带原因码时的写法：{what} {reason} */
    withReason: string;
    /** 期望副本 > 0 而可用为 0 时补一句：{type} */
    noAvailableReplicas: string;
    /** 原因之后补半句：工作负载部分不可用 */
    unavailablePercent: string;
    /** 一句话的结尾标点 */
    end: string;
    /** headline 为 null */
    none: string;
    /** headline 为 null、但时间线里有检测记录：改版前的事件 */
    legacy: string;
    podNoun: string;
    memberNoun: string;
  };
  impact: {
    replicas: string;
    restarts: string;
    peakRisk: string;
    /** 条件开的事件：按严重度定级、不打风险分，写条件的严重度：{severity} */
    conditionSeverity: string;
    /** 自带检测开的事件：同上，写检测的严重度：{severity} */
    detectorSeverity: string;
    /** 顶上那句结论前的「出事时：」（结论说的是出事时的样子） */
    then: string;
    /** 现在的状态那一段：{items} */
    now: string;
    /** 「现在」后面几项之间的分隔 */
    sep: string;
  };

  // 关键证据
  evidenceTitle: string;
  /** 证据卡标题用的信号名称 */
  signalName: Record<IncidentSignal, string>;
  /** 结论句里用的信号说法（放进 {what}） */
  signalPhrase: Record<IncidentSignal, string>;
  /** Job 失败的原因（K8s 的 reason 原值 → 话）；没列到的显示原值 */
  jobFailureReasons: Record<string, string>;
  /** 节点不就绪或重启的原因码（not_ready / rebooted） */
  nodeDownReasons: Record<string, string>;
  /** 集群底层各项（Pod 网络、磁盘、etcd、DNS）的原因码 */
  platformReasons: Record<string, string>;
  /** 发布卡住的原因码（新版本停在哪一步） */
  rolloutReasons: Record<string, string>;
  /** 「持续变差」的原因码（aiops.Reason*） */
  usualReasons: Record<string, string>;
  /** 「持续变差」那几个数写成一句 */
  worse: WorseCopy;
  /** 有码表的信号里没登记的原因码的通用说法 */
  otherReason: string;
  evidenceAffected: string;
  evidenceFirstSeen: string;
  evidenceLastSeen: string;
  evidenceLegacy: string;
  evidenceNone: string;

  // 下一步
  nextStepsTitle: string;
  viewSubject: string;
  /** 主体的对象已删除时，「查看 …」按钮旁的说明 */
  subjectGone: string;
  viewPods: string;
  viewNodePods: string;
  relatedEvents: string;
  containerLogs: string;
  aiAnalysis: string;

  // 成员
  membersTitle: string;
  colName: string;
  colStatus: string;
  colRestarts: string;
  colRisk: string;
  leadBadge: string;
  leadBadgeHint: string;
  memberGone: string;
  /** 成员 Pod 在事件开始之后才建：{time} 创建时刻 */
  memberCreatedAfterStart: string;
  /** 成员状态（后端给的代码）→ 话；没列到的显示原值（K8s 的叫法） */
  memberStatus: Record<string, string>;
  noMembers: string;

  // 时间线
  timelineTitle: string;
  timelineSummary: string;
  timelineExpand: string;
  timelineCollapse: string;
  timelineKind: Record<IncidentTimelineKind, string>;
  timelineUnknownKind: string;
  /** note 且 reason = unreadable：这一条结构化记录读不出来（后端不给原文） */
  timelineUnreadable: string;
  /** condition_matched：{condition} = 条件名 */
  timelineConditionMatched: string;
  /** condition_matched：看的人没有通知设置权限，条件名不给 */
  timelineConditionMatchedHidden: string;
  timelineDetectorMatched: string;
  /** investigation_skipped：按原因（interval / daily_cap；按对象算的每天上限是 daily_cap_subject；grouped 同一组只查代表，{others} 另外几起，组里几起不知道时用 grouped_unknown；budget 额度用完，见 budgetSkipPeriods；test_tool 主体在测试工具名单里；same_trigger 同一种触发刚自动调查过）；{time} 上次自动调查、{after} 间隔、{n} 24 小时内次数、{perDay} 上限、{trigger} 被挡下的触发 */
  timelineInvestigationSkipped: Record<string, string>;
  /** investigation_skipped 且 reason = same_trigger 那一句里被挡下的触发（incident_created / state_escalated / severity_raised）；模板里是 {trigger} */
  timelineSkipTriggers: Record<string, string>;
  /** investigation_skipped 且 reason = budget 那一句里的周期（daily / monthly）与哪一项（calls / input_tokens / output_tokens）；
   * 模板是 timelineInvestigationSkipped.budget：{role} 用途、{period}、{limit}、{time} 恢复时刻 */
  budgetSkipPeriods: Record<string, string>;
  budgetSkipLimits: Record<string, string>;
  /** investigation_failed：auto = 自动调查没有完成，manual = 人点的（{actor} 谁点的）；{reason} 按错误码翻的原因 */
  timelineInvestigationFailed: { auto: string; manual: string };
  /** followed_by：{stable} 恢复后稳定了多久、{within} 多久之内算同一起；{view} 是看后一起的链接文字 */
  timelineFollowedBy: string;
  /** recovery_started 且原因是对象已删除时的文案 */
  timelineRecoverySubjectDeleted: string;
  timelineSeverityRaisedTo: string;
  /** severity_capped：按原因码（old_version_serving / replicas_available）；{risk} 按风险本来该到的档、{ceiling} 封在哪一档、{available} / {desired} 副本数 */
  timelineSeverityCapped: Record<Schemas["SeverityCap"]["reason"], string>;
  timelineSeverity: string;
  timelineRisk: string;
  timelineAnomalyMerged: string;
  timelineEmpty: string;

  // 底部
  historyTitle: string;
}

/**
 * 拓扑归并（事件列表的按组折叠、详情的源头与影响范围）的翻译类型，挂在 t.aiops.grouping 下。
 */
export interface IncidentGroupingTranslations {
  // 列表
  groupedView: string;
  flatView: string;
  viewToggleHint: string;
  /** 源头行的「关联 N 个」：{count} */
  linkedCount: string;
  linkedCountHint: string;
  /** 平铺时源头行的「关联 N 个」不能展开（受影响事件各自单独列出） */
  linkedCountFlatHint: string;
  /** 展开后受影响事件行前的小标签 */
  impactedBadge: string;
  /** 平铺时受影响事件的小标签：{subject} */
  rootTag: string;
  rootTagHint: string;

  // 详情：受影响事件
  rootLabel: string;
  via: string;
  rootLinkHint: string;
  /** 组员页顶上那一行（说法码由后端定）：{root} */
  rootNote: Record<"under" | "root_recovered" | "was_under", string>;
  /** 那一行右边的按钮 */
  rootNoteView: string;
  /** 归入时刻：{time} */
  linkedAt: string;

  // 详情：源头事件
  /** {count} */
  impactTitle: string;
  impactHint: string;
  impactOpenHint: string;

  // 详情：被连带、自己没开事件的对象（码由后端给）
  /** {count} */
  affectedTitle: string;
  affectedHint: string;
  /** impactsStatus = no_data */
  affectedNoData: string;
  /** 有几类证据没取到过：{sources} */
  affectedUnchecked: string;
  affectedKind: Record<"service" | "ingress" | "external", string>;
  affectedSource: Record<"caller_edge" | "ingress_slo" | "probe", string>;
  /** 失败次数：{count} */
  affectedFailed: Record<"caller_edge" | "ingress_slo" | "probe", string>;
  /** {pct} */
  affectedPeak: string;
  /** 被连带对象到了上限：{n} */
  affectedLimit: string;
  /** {first} {last} */
  affectedSeen: string;
  /** 带环境的服务的名字：{name}、{env}（名字与环境由后端分开给） */
  nameWithEnv: string;

  // 依赖路径
  /** 边类型的文案；起点（空串）没有边 */
  edge: Record<"calls" | "selects" | "runs_on" | "routes_to" | "logs_from" | "serves", string>;
  /** 折叠起来的中间实体：{count} */
  pathGap: string;
  pathExpand: string;
  pathCollapse: string;
  pathEmpty: string;

  // 归到源头下的事件：时间线「调查与复盘见源头」后面、复盘卡片里指向源头的链接
  viewRoot: string;
  /** 复盘卡片：这一起只在源头那一起自动起草复盘 */
  postmortemAtRoot: string;
}

/** 「比平时差」的几个数怎么写成一句（lib/incident/worse-than-usual.ts 填） */
export interface WorseCopy {
  /** 现在多少，按单位 */
  now: { ms: string; percent: string; per_minute: string; per_5m: string };
  sentence: string;
  /** 主控刚重启、还没重新读到数 */
  notYet: string;
  /** 前几天这个时候：高了的几种取最高的，请求少了的取低的 */
  high: string;
  low: string;
  earlier: string;
  sep: string;
}
