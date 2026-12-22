/**
 * 事件页归并关系卡的「被连带」一栏：被这一起连带、自己没开事件的对象。
 * 对象、经哪条路、失败次数、峰值、证据来源、首次与最近都由后端给（码与数）；这里只按码取说法、填数。
 */
import type { IncidentAffected } from "@/types/incident-grouping";
import type { IncidentGroupingTranslations } from "@/types/i18n-incident";
import { fillTemplate } from "./view-format";

/** 一个被连带对象的一行 */
export interface AffectedRowText {
  key: string;
  kind: string;
  name: string;
  /** 「经 checkout · 调用」 */
  via: string;
  failed: string;
  /** 峰值错误率；域名没有为空串 */
  peak: string;
  source: string;
}

/** 显示用的名字：后端给的名字，带环境时按说法加上环境（页面不拆实体键；依赖路径同一种写法） */
export function labelText(name: string, env: string, g: IncidentGroupingTranslations): string {
  return env ? fillTemplate(g.nameWithEnv, { name, env }) : name;
}

/** 一行的说法：码 → 文案，没见过的码原样显示 */
export function affectedRowText(a: IncidentAffected, g: IncidentGroupingTranslations): AffectedRowText {
  const edge = g.edge[a.edge as keyof typeof g.edge] ?? a.edge;
  const failed = g.affectedFailed[a.source as keyof typeof g.affectedFailed];
  return {
    key: a.entityKey,
    kind: g.affectedKind[a.kind as keyof typeof g.affectedKind] ?? a.kind,
    name: labelText(a.name, a.environment, g),
    via: `${g.via} ${labelText(a.viaName, a.viaEnvironment, g)} · ${edge}`,
    failed: failed ? fillTemplate(failed, { count: a.failedCalls }) : String(a.failedCalls),
    peak: a.peakErrorPct == null ? "" : fillTemplate(g.affectedPeak, { pct: a.peakErrorPct }),
    source: g.affectedSource[a.source as keyof typeof g.affectedSource] ?? a.source,
  };
}

/** 有几类证据进行期间一次都没取到过时的一句；都取到过为空串 */
export function affectedUncheckedText(unchecked: string[], g: IncidentGroupingTranslations): string {
  if (unchecked.length === 0) return "";
  const names = unchecked.map((s) => g.affectedSource[s as keyof typeof g.affectedSource] ?? s);
  return fillTemplate(g.affectedUnchecked, { sources: names.join(" / ") });
}

/** 被连带对象到了上限（后端给上限 N）时的一句；没到上限为空串 */
export function affectedLimitText(limit: number | null | undefined, g: IncidentGroupingTranslations): string {
  return limit == null ? "" : fillTemplate(g.affectedLimit, { n: limit });
}

/** 这一栏要不要出：有记录，或一类证据都没取到过（写「没取到调用数据」）；取到过而没有被连带的、记在源头那一起的不出 */
export function showAffected(detail: { impacts: IncidentAffected[]; impactsStatus: string }): boolean {
  return detail.impacts.length > 0 || detail.impactsStatus === "no_data";
}
