/**
 * 事件详情页第一屏：主卡是哪一种、来龙去脉的时刻怎么写、侧卡说恢复没有、故障链先列哪几环。
 * 原因查到哪一步、各环算不算有问题、时刻与数都由后端给，这里只选说法与排版
 */
import type { IncidentChain, IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import type { components } from "@/types/api.gen";
import type { IncidentPageTranslations } from "@/i18n/locales/ui-incident-page-zh";
import { shortDateTime } from "@/ui/format/time";
import { durationLabel, isActive, isPlanned, type DurationUnits } from "@/ui/incidents/format";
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

/** 结论长的几种主卡比侧卡高；其余几种短，下面把时间线接上来，不留一大片空白 */
export const isTall = (kind: MainKind) => kind === "found" || kind === "partial" || kind === "unclear";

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

/** 名字下面那一行里的起止与多久 */
export function spanLine(x: Pick<IncidentDetail, "startedAt" | "endUnknown" | "activeSeconds" | "state" | "clearing">, t: IncidentPageTranslations["span"], units: DurationUnits, now: Date): string {
  const at = shortDateTime(x.startedAt, now);
  if (x.endUnknown) return fillTemplate(t.unknownEnd, { at });
  return fillTemplate(isActive(x.state) && !x.clearing ? t.live : t.ended, { at, d: durationLabel(x.activeSeconds, units) });
}

/** 侧卡顶上：恢复没有 */
export function sideStatus(x: Pick<IncidentDetail, "state" | "clearing" | "endUnknown" | "expected" | "closeReason">, t: IncidentPageTranslations["side"]): { text: string; tone: Tone } {
  if (x.endUnknown) return { text: t.lost, tone: "" };
  if (x.closeReason === "new_usual") return { text: t.newUsual, tone: "" };
  if (isActive(x.state)) {
    if (x.clearing) return { text: t.clearing, tone: "warn" };
    return isPlanned(x) ? { text: t.planned, tone: "acc" } : { text: t.live, tone: "crit" };
  }
  return { text: x.state === "recovery" ? t.watching : t.closed, tone: "ok" };
}

export interface LaneSplit {
  /** 先列的几环在 chain.lanes 里的下标 */
  shown: number[];
  /** 没发现异常的、没取到数据的几环 */
  quiet: number[];
  unknown: number[];
}

/** 故障链先列有问题的；一环都没有问题时（没有异常信号的旧事件）全列。旧版主控不给 health，也全列 */
export function splitLanes(chain: Pick<IncidentChain, "lanes">): LaneSplit {
  const pick = (h: string) => chain.lanes.flatMap((l, i) => (l.health === h ? [i] : []));
  const shown = pick("problem");
  if (shown.length === 0) return { shown: chain.lanes.map((_, i) => i), quiet: [], unknown: [] };
  return { shown, quiet: pick("quiet"), unknown: pick("unknown") };
}

export interface SparkShape {
  line: string;
  area: string;
  /** 告警线的高度；不画为 null */
  threshold: number | null;
  /** 开始出问题的横坐标；不知道为 null */
  onset: number | null;
}

/** 侧卡的小图：曲线、起点、告警线；缺的点断开。没有值时为 null */
export function sparkShape(values: readonly (number | null)[], onsetIndex: number | null, threshold: number | null, width: number, height: number): SparkShape | null {
  const known = values.filter((v): v is number => v !== null);
  if (known.length === 0) return null;
  const max = Math.max(...known, threshold ?? 0) * 1.12 || 1;
  const x = (i: number) => (values.length > 1 ? (i / (values.length - 1)) * width : width / 2);
  const y = (v: number) => height - 2 - (Math.max(0, v) / max) * (height - 6);
  const at = (n: number) => Number(n.toFixed(1));
  let line = "";
  let area = "";
  for (let i = 0; i < values.length; ) {
    if (values[i] === null) {
      i++;
      continue;
    }
    let j = i;
    let run = "";
    for (; j < values.length && values[j] !== null; j++) run += `${j === i ? "M" : "L"}${at(x(j))},${at(y(values[j]!))}`;
    line += run;
    area += `${run}L${at(x(j - 1))},${height}L${at(x(i))},${height}Z`;
    i = j;
  }
  return { line, area, threshold: threshold === null ? null : at(y(threshold)), onset: onsetIndex === null ? null : at(x(onsetIndex)) };
}
