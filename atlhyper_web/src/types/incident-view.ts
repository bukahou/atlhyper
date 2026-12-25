/**
 * 事件详情页改版新增的响应字段（GET /api/v2/aiops/incidents/{id}）
 *
 * 后端只给结构化的码与数值；一句话结论、信号名称、状态名都由前端按 i18n 渲染。
 * 风险一律 0–100 整数；时间一律 UTC（RFC 3339），前端按浏览器时区显示。
 */
import type { components } from "@/types/api.gen";

/** 信号类型：由基线 / 风险模块的指标名归类（契约「信号类型」表） */
export type IncidentSignal =
  | "container_crash"
  | "workload_unavailable"
  | "k8s_event"
  | "restarts"
  | "not_ready"
  | "resource"
  | "node_pressure"
  | "apm_errors"
  | "apm_latency"
  | "log_errors"
  /** 用户设的告警条件过线；reason 为指标键（如 pod.memory_limit_pct） */
  | "alert_condition"
  /** 服务自己上报的运行时异常（协程、堆、连接池占满） */
  | "runtime"
  | "request_drop" // 请求比平时少很多；reason 见语言文件 usualReasons
  /** Job 判定失败；reason 为 K8s 的失败原因（BackoffLimitExceeded、DeadlineExceeded …） */
  | "job_failed"
  | "rollout_stuck" // 一次发布过了期限还没完成；reason 见语言文件 rolloutReasons
  | "memory_filling" // 内存一直在涨，照这样一天之内会到上限
  /** 节点不就绪或重启过（主体是节点的那一起）；reason 为 not_ready / rebooted */
  | "node_down"
  /** 集群底层：一台节点上的 Pod 从别的节点连不上 / 盘写入太慢 / etcd 不正常 / 集群 DNS 不正常；reason 见语言文件 platformReasons */
  | "pod_network"
  | "disk_slow"
  | "etcd"
  | "cluster_dns"
  | "other";

/** 结论那一句话的素材：主证据（evidence 里分数最高的一条） */
export interface IncidentHeadline {
  signal: IncidentSignal;
  /** 信号的原因码 / 取值：container_crash 为原因码，workload_unavailable 为百分比整数，k8s_event 为事件原因；没有时为空串 */
  reason: string;
  affectedMembers: number;
  totalMembers: number;
  /**
   * 主证据是原因类信号（容器崩溃 / 未就绪 / 重启）且同时有工作负载不可用时的不可用比例（0–100），否则 null。
   * 老版本后端没有这个字段
   */
  unavailablePercent?: number | null;
}

/** 影响数字；不适用的项为 null */
export interface IncidentImpact {
  /** 只对 Deployment / StatefulSet / DaemonSet 主体 */
  desiredReplicas: number | null;
  /** 只对 Deployment / StatefulSet / DaemonSet 主体 */
  availableReplicas: number | null;
  /** 上一次重启在近 restartWindowSeconds 内（或时刻不知道）的成员 Pod 个数；没有时为 null（不写这一句） */
  restartedPods: number | null;
  /** restartedPods 那几个成员 Pod 的累计重启次数之和 */
  restartsTotal: number | null;
  /** 算「近期重启过」的窗口（秒，后端给） */
  restartWindowSeconds: number;
}

/** 关键证据：按信号类型去重，按最高分数从高到低 */
interface IncidentEvidence {
  signal: IncidentSignal;
  reason: string;
  affectedMembers: number;
  /** 最近一次的原文（已去掉 Pod UID 等噪音），作为次要文字展示 */
  detail: string;
  firstSeen: string;
  lastSeen: string;
  hits: number;
  /** 契约示例为 0.9，与「风险一律 0–100」不一致，单位待确认；前端不展示、不参与判断 */
  maxScore: number;
  usual: WorseThanUsual | null; // 「比平时差」的那几个数（持续变差的证据）；别的证据为 null
  memory: components["schemas"]["AIOpsMemoryFilling"] | null; // 「内存快到上限」的那几个数与曲线；别的证据为 null
}

/** 「比平时差」的几个数：现在、前几天这个时候、变差之前、从什么时候起 */
export interface WorseThanUsual {
  /** 人认作新的平时的水平：平时说的就是它；没认过时没有 */
  accepted?: number;
  unit: "ms" | "percent" | "per_minute" | "per_5m";
  now: number | null;
  sameTime: number | null;
  days: number;
  earlier: number | null;
  since: string;
}

/** 成员：与 entities 一一对应，补上当前快照里的状态 */
interface IncidentMember {
  entityKey: string;
  entityType: string;
  namespace: string;
  name: string;
  /** root_cause / affected：沿用实体表的角色，界面上不再叫「根因」 */
  role: string;
  /** @unit 百分制 [0, 100] */
  rFinal: number;
  /** 成员里风险最高的那个（界面标「风险最高」） */
  isLead: boolean;
  /** 当前快照里还在；false 时 status / restarts / ready 为空 */
  present: boolean;
  status: string;
  /** 状态的配色分组（后端判）；不在快照里或这类成员没有状态时为空串 */
  statusTone: "ok" | "pending" | "bad" | "";
  restarts: number | null;
  ready: string;
  /** Pod 的创建时刻（RFC 3339）；不是 Pod、已不在、或不知道时为 null */
  createdAt: string | null;
  /** Pod 在事件开始之后才建（后端判）：restarts 只从重建算起 */
  createdAfterStart: boolean;
  /** 入口：经过它的对外域名（后端对好）；按 K8s Ingress 名记的入口没有 */
  host?: string;
}

/** 时间线展示形态的条目类型 */
export type IncidentTimelineKind =
  | "created"
  | "escalated"
  | "severity_raised"
  /** 风险已到更高一档，严重度封顶（原因、本来该到的档、副本数在 cap；封在哪一档也在 severity） */
  | "severity_capped"
  /** 风险降到门槛以下、这一段异常到此结束（之后保持一段时间没回升才进入恢复观察） */
  | "risk_cleared"
  | "recovery_started"
  | "recurred"
  | "closed"
  | "closed_stale"
  | "anomaly"
  /** 其余（旧版本写下的类型），原文在 detail */
  | "note"
  | "claimed"
  /** 转交给自己的那一起点了「我来处理」（接手） */
  | "accepted"
  | "handed_off"
  | "released"
  /** 告警条件命中了这起事件的对象，并进来（条件名在 condition，严重度在 severity） */
  | "condition_matched"
  /** 方案的几步（内容在 plan，批准人在 actor）：批准 / 执行完成 / 达标 / 没成功 / 已改回 / 改回也失败 */
  | "plan_approved"
  | "plan_executed"
  | "plan_succeeded"
  | "plan_failed"
  | "plan_rolled_back"
  | "plan_rollback_failed"
  | "plan_rollback_recovered"
  | "plan_rollback_not_recovered"
  | "plan_rollback_unjudged"
  /** 批准之后、指令被 Agent 取走之前撤回了（谁撤的在 actor；AtlHyper 自己撤的 plan.auto 为真，为什么在 plan.code） */
  | "plan_withdrawn"
  /** 批准之后事件已经恢复，指令当时已被取走，照常执行 */
  | "plan_recovered_after_taken"
  /** 方案下结论之后才到的执行回执（成没成在 plan.code） */
  | "plan_receipt"
  /** 有人核实了待核实的方案（谁在 actor，生效了没有在 plan.code，写的那句话在 note） */
  | "plan_verified"
  /** 白名单里的方案没有自动执行：原因在 plan.code；自动执行要的几项没齐时没有代码，缺的几项在 plan.gaps */
  | "plan_auto_held"
  /** 复发了、但没有重新自动调查（原因与上次的时刻在 skip） */
  | "investigation_skipped"
  /** 恢复后稳定够久又出问题，另开了一起，这一起到此结束（后一起与稳定了多久在 followedBy） */
  | "followed_by"
  /** 调查没产出结论就结束了（原因在 failure；人点的谁点的在 actor、补充说明在 note） */
  | "investigation_failed"
  /** 计划内的中断转成正常故障（原来算哪一种、为什么转在 expected） */
  | "expected_overdue"
  | "new_usual"
  | "new_usual_undone";

/** 时间线展示形态：状态与严重度的变化 + 合并后的检测记录 */
export interface IncidentTimelineItem {
  at: string;
  kind: IncidentTimelineKind;
  /** @unit 百分制 [0, 100]；anomaly 条目没有 */
  risk?: number | null;
  /** created / severity_raised 带：low / medium / high / critical */
  severity?: string | null;
  /** anomaly：合并了几条检测 */
  count?: number | null;
  /** anomaly：合并范围的首条时刻 */
  firstAt?: string | null;
  /** anomaly：合并范围的末条时刻 */
  lastAt?: string | null;
  /** recovery_started：subject_deleted = 对象已删除（不是风险回落）；note：unreadable = 这一条结构化记录读不出来（不给原文） */
  reason?: string | null;
  /** claimed / handed_off / released：谁做的 */
  actor?: string | null;
  /** handed_off：转给谁 */
  target?: string | null;
  /** handed_off：留言 */
  note?: string | null;
  /** condition_matched：哪条告警条件 */
  condition?: string | null;
  /** condition_matched：看的人没有通知设置权限，条件名不给（condition 为空） */
  conditionHidden?: boolean;
  /** condition_matched：自带检测并进来时是哪一项、哪个域名 */
  detector?: { key: "probe_unreachable" | "cert_expiring"; target: string } | null;
  /** plan_*：哪个方案、改什么、改哪个对象、结果的说明代码 */
  plan?: IncidentTimelinePlan | null;
  /** investigation_skipped：为什么没有（重新）自动调查（距上次太近 / 24 小时内次数够了 / 归成一组 / 额度用完）、上次在几点、当时的间隔与上限（结构见规格） */
  skip?: components["schemas"]["InvestigationSkip"] | null;
  /** followed_by：另开的后一起、恢复后稳定了多久（秒）、当时「多久之内算同一起」的门槛（秒） */
  followedBy?: { nextIncidentId: string; stableSeconds: number; recurWithinSeconds: number } | null;
  /** investigation_failed：哪一步、人点的还是自动、原因（错误码）、开始时刻与退回的情况（结构见规格） */
  failure?: components["schemas"]["IncidentInvestigationFailure"] | null;
  /** new_usual / new_usual_undone：是哪几项、各是多少（谁做的在 actor） */
  newUsual?: NewUsualItem[];
  /** expected_overdue：原来算哪一种计划内、叫什么、为什么转 */
  expected?: components["schemas"]["ExpectedOverdueDetail"] | null;
  /** severity_capped：原因码、按风险本来该到的档、封在哪一档、当时的可用与期望副本数 */
  cap?: components["schemas"]["SeverityCap"] | null;
}

/** 时间线里方案那几条的内容 */
export interface IncidentTimelinePlan {
  id: string;
  change: string;
  namespace: string;
  name: string;
  /** 结果的说明代码；没有为空串 */
  code: string;
  /** plan_approved：AtlHyper 按白名单自己执行的（不是人批准的） */
  auto: boolean;
  /** plan_approved：批准那一刻缺的几项（人批准照常执行）；plan_auto_held：缺了哪几项所以没自动执行（后端给码） */
  gaps: PlanNeedGap[];
  /** plan_failed：对象被谁接管了、所以停下；没有为 null */
  takenOver: components["schemas"]["PlanTakenOver"] | null;
  /** 这一步说的那条指令执行没有、凭什么知道的（后端给码）；没有为空串 */
  execution: components["schemas"]["PlanFacts"]["execution"];
}

/** 方案执行前缺的一项（码由后端给） */
export type PlanNeedGap = import("@/types/api.gen").components["schemas"]["PlanNeedGap"];

/**
 * 证据的情况：recorded = 有证据；propagation_only = 只有依赖传播、本主体没有本地异常；
 * not_recorded = 改版前的事件，当时没有记录证据
 */
type IncidentEvidenceStatus = "recorded" | "propagation_only" | "not_recorded";

/** 处理人那一栏的一个动作：claim / handoff / release；locked = 没有权限，出带锁的按钮 */
/** 「就当新的平时」一栏与其中一项 */
export type IncidentNewUsual = components["schemas"]["IncidentNewUsual"];
export type NewUsualItem = components["schemas"]["NewUsualItem"];
export type IncidentOwnerAction = components["schemas"]["AIOpsIncidentOwnerAction"];

/** 详情响应在原有字段之外新增的几项 */
export interface IncidentDetailView {
  /** 看的人在处理人那一栏能做的动作（后端按权限、处理人、是否在等接手给；页面照着出按钮） */
  ownerActions: IncidentOwnerAction[];
  /** 「就当新的平时」一栏；别的事件为 null，换版那一会儿旧版主控不给 */
  newUsual?: IncidentNewUsual | null;
  /** 服务实际恢复（后端按快照给）：风险已回落时给；at 为 null 时按 unknownReason 说明，改说风险回落的时刻；还在异常中为 null */
  actualRecovery: components["schemas"]["AIOpsIncidentActualRecovery"] | null;
  /** null = 没有证据（原因见 evidenceStatus） */
  headline: IncidentHeadline | null;
  evidenceStatus: IncidentEvidenceStatus;
  /** 主体的对象在当前快照里是否还在；false = 已删除；null / 缺省 = 不知道 */
  subjectPresent?: boolean | null;
  /** 始终是对象；各项为 null = 不知道或不适用（如集群快照不可用） */
  impact: IncidentImpact;
  evidence: IncidentEvidence[];
  members: IncidentMember[];
  timelineView: IncidentTimelineItem[];
  /** 顶上那句结论用哪个模板、填什么（后端选好） */
  verdict: import("@/lib/incident/view-format").IncidentVerdict;
  /** 同一主体在这起之前出过的事件；null = 读不到（不是没出过） */
  similar: IncidentSimilar | null;
  /** 这一起接在哪一起后面（那一起恢复后稳定够久又出问题，另开了这一起）；没有为 null */
  previous: IncidentNeighbor | null;
  /** 这一起后面另开了哪一起；没有为 null */
  next: IncidentNeighbor | null;
  /** 恢复后再出问题算不算同一起（后端按推进事件时同一条规则判）：reopen = 稳定满 recurWithinSeconds 另开一起；same = 一直记在这一起（只到过警告） */
  recurRule: IncidentRecurRule;
  /** 另开一起的门槛（秒） */
  recurWithinSeconds: number;
  /** 恢复观察中：观察期（秒）、从哪一刻起、预计何时关闭（后端按推进事件时同一条规则给）；不在恢复观察中为 null */
  observation: { periodSeconds: number; since: string | null; closeAt: string | null } | null;
}

export type IncidentRecurRule = components["schemas"]["AIOpsIncidentDetail"]["recurRule"];

/** 同一对象前后相接的另一起：编号、开始、异常结束（还在异常中为 null）、两起之间稳定了多久（秒，后端算好；不知道为 null） */
export interface IncidentNeighbor {
  id: string;
  startedAt: string;
  endedAt: string | null;
  gapSeconds: number | null;
}

/** 同一主体在这起开始前 windowDays 天里出过的事件（不含这一起），后端算好 */
interface IncidentSimilar {
  windowDays: number;
  count: number;
  /** 一般持续多久（中位数，后端算；失联关闭的不算在内）；能算时长的不到 2 起为 null */
  medianDurationS: number | null;
  /** 最长的一起（后端算；失联关闭的不算在内） */
  maxDurationS: number;
  /** 中位数与最长按几起算的（后端给） */
  measuredCount: number;
  /** 失联关闭、没算进时长的几起（后端给） */
  lostCount: number;
  /** 最近的几起，新的在前 */
  recent: { id: string; startedAt: string; durationS: number; severity: string; state: string; /** 那一起因失联关闭：不知道何时结束，不写时长 */ endUnknown: boolean }[];
}
