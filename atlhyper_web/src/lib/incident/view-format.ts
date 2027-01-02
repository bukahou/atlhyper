/**
 * 事件详情：结论、影响数字、证据、成员状态的展示映射（纯函数）
 *
 * 后端只给结构化的码与数值（契约「功能四」；结论选哪句、成员状态的配色也由后端判），
 * 这里只做「码 → 文案 / 配色」的映射与模板填充，不做业务判断。文案模板都来自 t.aiops.detail，测试直接传入模板对象。
 */
import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import type { components } from "@/types/api.gen";
import type { IncidentImpact, IncidentSignal } from "@/types/incident-view";
import { pickPlural } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { activeDurationText, durationLabel, type DurationUnits } from "@/lib/incident/format";

/** 把模板里的 {key} 换成对应的值（单复数「{n|one|other}」与 fill 同一套）；没提供的占位原样保留，方便发现漏填 */
export function fillTemplate(template: string, values: Record<string, string | number>): string {
  return pickPlural(template, values).replace(/\{(\w+)\}/g, (placeholder, key: string) =>
    key in values ? String(values[key]) : placeholder,
  );
}

/** 原因码 → 话的几张表（都来自语言文件；没给的表按原样显示） */
export interface ReasonTexts {
  /** 告警条件的指标键 → 指标名 */
  conditionMetrics?: Record<string, string>;
  /** 容器 / Pod 状态原因（pod-reasons，与资源页同一份） */
  podReasons?: Record<string, string>;
  /** K8s 事件原因（与资源页的事件同一份） */
  eventReasons?: Record<string, string>;
  /** Job 失败的原因 */
  jobReasons?: Record<string, string>;
  /** 节点不就绪或重启的原因 */
  nodeDownReasons?: Record<string, string>;
  /** 集群底层各项的原因 */
  platformReasons?: Record<string, string>;
  /** 发布卡住的原因 */
  rolloutReasons?: Record<string, string>;
  /** 「持续变差」的原因：比平时高很多、一个请求都没有 */
  usualReasons?: Record<string, string>;
  /** 有码表的信号（容器、Job、节点）里没登记的原因码的通用说法（⛔ 不露原码）；不给时原样 */
  otherReason?: string;
}

/**
 * 信号的原因码 / 取值怎么显示：工作负载不可用的取值是百分比整数；告警条件的是指标键，换成指标名；
 * 容器异常、容器没就绪（如 Pod 正在被删除）与 K8s 事件的原因写成话。容器、Job、节点的原因是固定的码表，表里没有的写通用说法
 * （与后端 aiops.ReasonWords 同一份，中文逐条相同由后端测试核对）；K8s 事件的原因是 K8s 自己的叫法，表里没有的原样
 */
export function signalReasonText(signal: IncidentSignal, reason: string, texts: ReasonTexts = {}): string {
  if (reason === "") return "";
  switch (signal) {
    case "workload_unavailable":
      return `${reason}%`;
    case "alert_condition":
      return texts.conditionMetrics?.[reason] ?? reason;
    case "container_crash":
    case "not_ready":
      return texts.podReasons?.[reason] ?? texts.otherReason ?? reason;
    case "k8s_event":
      return texts.eventReasons?.[reason] ?? reason;
    case "apm_errors":
    case "apm_latency":
    case "log_errors":
    case "request_drop":
      return texts.usualReasons?.[reason] ?? texts.otherReason ?? reason;
    case "job_failed":
      return texts.jobReasons?.[reason] ?? texts.otherReason ?? reason;
    case "rollout_stuck":
      return texts.rolloutReasons?.[reason] ?? texts.otherReason ?? reason;
    case "node_down":
      return texts.nodeDownReasons?.[reason] ?? texts.otherReason ?? reason;
    case "pod_network":
    case "disk_slow":
    case "etcd":
    case "datastore":
    case "cluster_dns":
      return texts.platformReasons?.[reason] ?? texts.otherReason ?? reason;
  }
  return reason;
}

/** 容器在运行、只是没就绪：说「容器未就绪」就够，不说成容器异常（与后端 aiops.ProblemLabel 同一个判断） */
export function saysNotReady(signal: IncidentSignal, reason: string | undefined): boolean {
  return signal === "container_crash" && reason === "NotReady";
}

/** 证据是哪一类 */
export function signalLabel(signal: IncidentSignal, reason: string | undefined, names: Record<string, string>): string {
  return names[saysNotReady(signal, reason) ? "not_ready" : signal] ?? signal;
}

/** 成员状态怎么显示：后端给的状态代码有话的写成话（如 Terminating → 正在被删除），其余照 K8s 的叫法原样 */
export function memberStatusText(status: string, texts: IncidentDetailTranslations): string {
  return texts.memberStatus[status] ?? status;
}

/** 成员 Pod 在事件开始之后才建（后端判 createdAfterStart）：重启列只从重建算起，写明之前的看不到；其余为 null */
export function memberRebuiltNote(
  m: { createdAfterStart: boolean; createdAt: string | null },
  texts: IncidentDetailTranslations,
  formatTime: (iso: string) => string,
): string | null {
  if (!m.createdAfterStart || !m.createdAt) return null;
  return fillTemplate(texts.memberCreatedAfterStart, { time: formatTime(m.createdAt) });
}

/** 结论用哪个模板、填什么：后端按证据与影响数字选好（IncidentDetail.verdict），这里只取模板填空 */
export type IncidentVerdict = components["schemas"]["AIOpsIncidentVerdict"];

/** 结论的一句话：按后端给的模板代码取文案填空（选哪句、要不要补半句都由后端判） */
export function headlineSentence(
  input: { verdict: IncidentVerdict; subjectTypeLabel: string; reasonTexts?: ReasonTexts },
  texts: IncidentDetailTranslations,
): string {
  const { verdict: v, subjectTypeLabel } = input;
  const tpl = texts.headline;
  switch (v.template) {
    case "legacy":
      return tpl.legacy;
    case "none":
      return tpl.none;
    case "workload_unavailable":
      return fillTemplate(tpl.workloadUnavailable, { type: subjectTypeLabel, percent: v.percent ?? "" }) + tpl.end;
    case "workload_unavailable_no_percent":
      return fillTemplate(tpl.workloadUnavailableNoPercent, { type: subjectTypeLabel }) + tpl.end;
  }
  const signal = (v.signal ?? "other") as IncidentSignal;
  const phrase = texts.signalPhrase[signal] ?? texts.signalPhrase.other;
  const reason = v.reason ? signalReasonText(signal, v.reason, input.reasonTexts) : "";
  const what = reason ? fillTemplate(tpl.withReason, { what: phrase, reason }) : phrase;
  const noun = v.memberNoun === "pod" ? tpl.podNoun : tpl.memberNoun;
  let sentence =
    v.template === "single"
      ? fillTemplate(tpl.single, { type: subjectTypeLabel, what })
      : v.template === "all_members"
        ? fillTemplate(tpl.allMembers, { total: v.total, noun, what })
        : fillTemplate(tpl.someMembers, { total: v.total, affected: v.affected, noun, what });
  if (v.suffix === "no_available_replicas") sentence += fillTemplate(tpl.noAvailableReplicas, { type: subjectTypeLabel });
  if (v.suffix === "unavailable_percent") sentence += fillTemplate(tpl.unavailablePercent, { type: subjectTypeLabel, percent: v.percent ?? "" });
  return sentence + tpl.end;
}

/** 整起事件的「风险」那一项（后端给 riskBasis）：引擎打分的写峰值风险；条件 / 自带检测开的事件按严重度定级，写严重度 */
export function peakText(
  x: { riskBasis: "engine" | "severity"; peakRisk: number; source?: string },
  severityLabel: string,
  texts: IncidentDetailTranslations,
): string {
  if (x.riskBasis === "severity") {
    return fillTemplate(x.source === "detector" ? texts.impact.detectorSeverity : texts.impact.conditionSeverity, { severity: severityLabel });
  }
  return fillTemplate(texts.impact.peakRisk, { risk: Math.round(x.peakRisk) });
}

/** 影响数字：为 null 的项不显示；整起事件的那一项（peakText）始终在最后 */
export function impactItems(impact: IncidentImpact, peak: string, texts: IncidentDetailTranslations): string[] {
  const items: string[] = [];
  if (impact.desiredReplicas !== null && impact.availableReplicas !== null) {
    items.push(
      fillTemplate(texts.impact.replicas, { available: impact.availableReplicas, desired: impact.desiredReplicas }),
    );
  }
  if (impact.restartedPods !== null && impact.restartsTotal !== null) {
    items.push(
      fillTemplate(texts.impact.restarts, {
        hours: Math.round(impact.restartWindowSeconds / 3600),
        pods: impact.restartedPods,
        count: impact.restartsTotal,
      }),
    );
  }
  items.push(peak);
  return items;
}

/**
 * 顶上那句后面的一段：整起事件的峰值风险在前，现在的状态（副本、重启，标明「现在」）在后，分开写，
 * 不与「出事时」的结论接成一句（结论说的是出事时，副本数是现在的）
 */
export function impactLine(impact: IncidentImpact, peak: string, texts: IncidentDetailTranslations): string {
  const items = impactItems(impact, peak, texts);
  const whole = items.pop() ?? "";
  const now = items.length > 0 ? fillTemplate(texts.impact.now, { items: items.join(texts.impact.sep) }) : "";
  // 整起事件的那一项放在「现在」前面，免得读成现在的风险
  return [whole, now].filter(Boolean).join(" · ");
}

/** 结论第一行用到的事件字段 */
interface VerdictMetaSource {
  state: string;
  durationS: number;
  /** 各段出问题的时长相加与段数（后端给） */
  activeSeconds: number;
  episodes: number;
  /** 失联关闭：不知道何时结束（后端给），不写时长 */
  endUnknown?: boolean;
  startedAt: string;
  /** 最后一段的开始：复发过时是最后一次复发那一段开始出问题的时刻（后端给） */
  lastActiveAt: string;
  /** 这一轮的起点与从第几段起（后端给） */
  roundStartedAt: string;
  roundFirstEpisode: number;
  escalatedAt: string | null;
  recurrence: number;
  /** 风险已回落、正在确认（后端给，还要等几秒也由后端给） */
  clearing?: { remainingSeconds: number } | null;
}

/**
 * 结论第一行状态徽标之后的说明：已持续 · 开始 ·（这一轮不止一段、又不是从事件开始起的）这一轮的开始 ·（复发过的）最后一段的开始 · 升级 · 复发。
 * 时长直接用后端的 activeSeconds（各段出问题的时长相加，恢复观察与关闭后不再增长），所以只有警告 / 事件中说「已持续」；
 * 复发过的写明是几段相加。
 */
export function verdictMetaParts(
  incident: VerdictMetaSource,
  texts: IncidentDetailTranslations,
  durationText: DurationUnits,
  now: Date,
): string[] {
  const ongoing = incident.state === "warning" || incident.state === "incident";
  // 时长与日期与列表、时间线同一种写法
  const duration = activeDurationText(incident, durationText, texts.episodesSum, texts.endUnknown);
  const first = incident.endUnknown
    ? texts.endUnknown
    : incident.clearing
    ? fillTemplate(texts.clearingFor, { duration, remaining: durationLabel(incident.clearing.remainingSeconds, durationText) })
    : fillTemplate(ongoing ? texts.ongoingFor : texts.lastedFor, { duration });
  return [
    first,
    fillTemplate(texts.startedAtShort, { time: shortDateTime(incident.startedAt, now) }),
    // 这一轮只有最后一段、或从事件开始起时，与「开始」「最后一段」重复，不写
    ...(incident.roundFirstEpisode > 1 && incident.roundFirstEpisode < incident.episodes
      ? [fillTemplate(texts.roundStartedAt, { from: incident.roundFirstEpisode, to: incident.episodes, time: shortDateTime(incident.roundStartedAt, now) })]
      : []),
    ...(incident.episodes > 1 ? [fillTemplate(texts.segmentStartedAt, { n: incident.episodes, time: shortDateTime(incident.lastActiveAt, now) })] : []),
    incident.escalatedAt === null
      ? texts.notEscalated
      : fillTemplate(texts.escalatedAtShort, { time: shortDateTime(incident.escalatedAt, now) }),
    incident.recurrence > 0 ? fillTemplate(texts.recurredTimes, { count: incident.recurrence }) : texts.noRecurrence,
  ];
}

/** 证据卡左侧色条：直接表明「坏了」的信号红色，指标类橙色，旁证灰色 */
type EvidenceTone = "red" | "amber" | "gray";

const EVIDENCE_TONES: Record<IncidentSignal, EvidenceTone> = {
  container_crash: "red",
  workload_unavailable: "red",
  request_drop: "red",
  request_volume: "amber",
  job_failed: "red",
  rollout_stuck: "red",
  memory_filling: "amber",
  not_ready: "red",
  node_pressure: "red",
  node_down: "red",
  pod_network: "red",
  disk_slow: "red",
  etcd: "red",
  datastore: "red",
  cluster_dns: "red",
  restarts: "amber",
  resource: "amber",
  apm_errors: "amber",
  apm_latency: "amber",
  log_errors: "amber",
  alert_condition: "amber",
  runtime: "amber",
  k8s_event: "gray",
  log_warnings: "gray",
  other: "gray",
};

export function evidenceTone(signal: IncidentSignal): EvidenceTone {
  return EVIDENCE_TONES[signal] ?? "gray";
}

