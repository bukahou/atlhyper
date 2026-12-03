/**
 * 事件详情：结论、影响数字、证据、成员状态的展示映射（纯函数）
 *
 * 后端只给结构化的码与数值（契约「功能四」；结论选哪句、成员状态的配色也由后端判），
 * 这里只做「码 → 文案 / 配色」的映射与模板填充，不做业务判断。文案模板都来自 t.aiops.detail，测试直接传入模板对象。
 */
import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import type { components } from "@/types/api.gen";
import type { IncidentImpact, IncidentSignal } from "@/types/incident-view";
import { formatDuration, formatShortTime } from "./format";

/** 把模板里的 {key} 换成对应的值；没提供的占位原样保留，方便发现漏填 */
export function fillTemplate(template: string, values: Record<string, string | number>): string {
  return template.replace(/\{(\w+)\}/g, (placeholder, key: string) =>
    key in values ? String(values[key]) : placeholder,
  );
}

/**
 * 信号的原因码 / 取值怎么显示：工作负载不可用的取值是百分比整数；告警条件的是指标键，换成指标名（conditionMetrics）；其余原样
 */
export function signalReasonText(signal: IncidentSignal, reason: string, conditionMetrics: Record<string, string> = {}): string {
  if (reason === "") return "";
  if (signal === "workload_unavailable") return `${reason}%`;
  if (signal === "alert_condition") return conditionMetrics[reason] ?? reason;
  return reason;
}

/** 结论用哪个模板、填什么：后端按证据与影响数字选好（IncidentDetail.verdict），这里只取模板填空 */
export type IncidentVerdict = components["schemas"]["AIOpsIncidentVerdict"];

/** 结论的一句话：按后端给的模板代码取文案填空（选哪句、要不要补半句都由后端判） */
export function headlineSentence(
  input: { verdict: IncidentVerdict; subjectTypeLabel: string; conditionMetrics?: Record<string, string> },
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
  const reason = v.reason ? signalReasonText(signal, v.reason, input.conditionMetrics) : "";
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

/** 影响数字：为 null 的项不显示；峰值风险来自事件本身，始终显示 */
export function impactItems(impact: IncidentImpact, peakRisk: number, texts: IncidentDetailTranslations): string[] {
  const items: string[] = [];
  if (impact.desiredReplicas !== null && impact.availableReplicas !== null) {
    items.push(
      fillTemplate(texts.impact.replicas, { available: impact.availableReplicas, desired: impact.desiredReplicas }),
    );
  }
  if (impact.restartsTotal !== null) {
    items.push(fillTemplate(texts.impact.restarts, { count: impact.restartsTotal }));
  }
  items.push(fillTemplate(texts.impact.peakRisk, { risk: Math.round(peakRisk) }));
  return items;
}

/** 结论第一行用到的事件字段 */
interface VerdictMetaSource {
  state: string;
  durationS: number;
  startedAt: string;
  escalatedAt: string | null;
  recurrence: number;
}

/**
 * 结论第一行状态徽标之后的说明：已持续 · 开始 · 升级 · 复发。
 * 时长直接用后端的 durationS（恢复观察与关闭后不再增长），所以只有警告 / 事件中说「已持续」。
 */
export function verdictMetaParts(
  incident: VerdictMetaSource,
  texts: IncidentDetailTranslations,
  minuteLabel: string,
): string[] {
  const ongoing = incident.state === "warning" || incident.state === "incident";
  const duration = formatDuration(incident.durationS, minuteLabel);
  return [
    fillTemplate(ongoing ? texts.ongoingFor : texts.lastedFor, { duration }),
    fillTemplate(texts.startedAtShort, { time: formatShortTime(incident.startedAt) }),
    incident.escalatedAt === null
      ? texts.notEscalated
      : fillTemplate(texts.escalatedAtShort, { time: formatShortTime(incident.escalatedAt) }),
    incident.recurrence > 0 ? fillTemplate(texts.recurredTimes, { count: incident.recurrence }) : texts.noRecurrence,
  ];
}

/** 证据卡左侧色条：直接表明「坏了」的信号红色，指标类橙色，旁证灰色 */
type EvidenceTone = "red" | "amber" | "gray";

const EVIDENCE_TONES: Record<IncidentSignal, EvidenceTone> = {
  container_crash: "red",
  workload_unavailable: "red",
  not_ready: "red",
  node_pressure: "red",
  restarts: "amber",
  resource: "amber",
  apm_errors: "amber",
  apm_latency: "amber",
  log_errors: "amber",
  alert_condition: "amber",
  runtime: "amber",
  k8s_event: "gray",
  other: "gray",
};

export function evidenceTone(signal: IncidentSignal): EvidenceTone {
  return EVIDENCE_TONES[signal] ?? "gray";
}

