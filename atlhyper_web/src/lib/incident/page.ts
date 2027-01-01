/**
 * 事件详情页：「为什么」是哪一种、来龙去脉的时刻怎么写。原因查到哪一步、时刻都由后端给，这里只选说法
 */
import type { IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import type { components } from "@/types/api.gen";
import type { IncidentPageTranslations } from "@/i18n/locales/ui-incident-page-zh";
import { shortDateTime } from "@/lib/format/time";
import { isPlanned } from "@/ui/incidents/format";
import { fillTemplate } from "./view-format";

export type InvestigationState = components["schemas"]["AIOpsIncidentDetail"]["investigationState"];
export type IncidentMoment = components["schemas"]["IncidentMoment"];
type Tone = "" | "crit" | "warn" | "ok" | "acc";

/** 查到哪一步以调查结果为准（查的时候 3 秒一刷，详情里的那一份是打开页面时的）；没有权限、还没取到时用详情的 */
export function investigationStateOf(inv: Pick<IncidentInvestigation, "status" | "conclusion"> | undefined, fromDetail: InvestigationState | undefined): InvestigationState {
  if (!inv) return fromDetail ?? "none";
  return inv.status === "done" ? inv.conclusion || "found" : inv.status;
}

/** 主卡的几种：查清了 / 只查清了直接原因 / 没查清 / 正在查 / 没查完 / 没查过 / 计划内 / 没有权限看原因 */
export type MainKind = "found" | "partial" | "unclear" | "running" | "failed" | "none" | "planned" | "locked";

/** 计划内又没查过的先说为什么断；没有读结论的权限只说查没查清 */
export function mainKind(x: Pick<IncidentDetail, "expected">, state: InvestigationState, canRead: boolean): MainKind {
  if (isPlanned(x) && state === "none") return "planned";
  return canRead ? state : "locked";
}

export interface MomentRow {
  kind: IncidentMoment["kind"];
  time: string;
  label: string;
  tone: Tone;
  /** 提交的短号与页面；不是提交为空 */
  ref: string;
  url: string;
}

const MOMENT_TONES: Partial<Record<IncidentMoment["kind"], Tone>> = { live: "warn", release: "warn", started: "crit", reopened: "crit", overdue: "crit", first_seen: "crit" };

/** 来龙去脉的时刻线；不到两个时刻排不成先后，不画 */
export function momentRows(moments: readonly IncidentMoment[] | undefined, planned: boolean, t: IncidentPageTranslations["moments"], now: Date): MomentRow[] {
  if (!moments || moments.length < 2) return [];
  return moments.map((m) => {
    const time = shortDateTime(m.at, now);
    const label = planned && m.kind === "started" ? t.startedPlanned : planned && m.kind === "recovered" ? t.recoveredPlanned : t[m.kind];
    return { kind: m.kind, time: m.notAfter ? fillTemplate(t.notAfter, { at: time }) : time, label, tone: MOMENT_TONES[m.kind] ?? "", ref: m.ref, url: m.url };
  });
}
