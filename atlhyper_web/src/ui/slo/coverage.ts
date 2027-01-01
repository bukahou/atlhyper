import type { components } from "@/types/api.gen";
import { fill } from "@/lib/format/template";

export type BackendCoverage = components["schemas"]["SLOV2SLOBackendCoverage"];

export interface CoverageTexts {
  observed: string;
  partial: string;
  none: string;
  missing: string;
  /** 几个后端之间的标点 */
  sep: string;
  /** 服务名之间的标点 */
  nameSep: string;
  reasons: Record<BackendCoverage["missing"][number]["reason"], string>;
  unattributed: string;
}

type Missing = BackendCoverage["missing"][number];
type NameOf = (ref: { name: string; namespace?: string }) => string;

const nameOfMissing = (m: Missing, nameOf: NameOf) => (m.serviceName === "" ? m.serviceKey : nameOf({ name: m.serviceName, namespace: m.namespace || undefined }));

/** 一个服务的请求都没有读到、而且是没有数据（不是看到了零流量）：说不出这个网址好不好，也就谈不上「没算上谁」 */
export const nothingRead = (c: BackendCoverage | null | undefined): boolean => !!c && c.included === 0 && c.basis === "observed_backends";

/** 表里名字下面那一小句：读数没算上哪几个服务；读数就是整个网址的、或一个都没读到（读数那几格已经是空的）时为空串 */
export function coverageMark(c: BackendCoverage | null | undefined, t: Pick<CoverageTexts, "nameSep"> & { tableMark: string }, nameOf: NameOf): string {
  if (!c || c.included === 0 || c.basis !== "observed_backends") return "";
  return fill(t.tableMark, { services: c.missing.filter((m) => m.reason === "no_samples").map((m) => nameOfMissing(m, nameOf)).join(t.nameSep) });
}

/**
 * 一组读数纳入了几个后端的那一句（数、原因码、口径都由后端给，这里只按码取文案、填参数）。
 * 没有缺的后端、或后端不知道（null）时为空串：不写「缺几个」
 */
export function coverageNote(c: BackendCoverage | null | undefined, scope: string, t: CoverageTexts, nameOf: NameOf): string {
  if (!c || c.missing.length === 0) return "";
  if (nothingRead(c)) return fill(t.none, { scope, services: c.missing.map((m) => nameOfMissing(m, nameOf)).join(t.nameSep) });
  if (c.included === 0) return ""; // 都看到了、只是没有请求：读数那里已经写着「没有请求」
  const missing = c.missing.map((m) => fill(t.missing, { service: nameOfMissing(m, nameOf), reason: t.reasons[m.reason] ?? m.reason })).join(t.sep);
  const head = fill(c.basis === "observed_backends" ? t.observed : t.partial, { scope, included: c.included, expected: c.expected, missing });
  return c.basis === "observed_backends" && c.unattributed > 0 ? `${head}${fill(t.unattributed, { n: c.unattributed })}` : head;
}
