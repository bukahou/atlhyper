import type { components } from "@/types/api.gen";
import { fill } from "@/ui/format/template";

export type BackendCoverage = components["schemas"]["SLOV2SLOBackendCoverage"];

export interface CoverageTexts {
  observed: string;
  partial: string;
  missing: string;
  /** 几个后端之间的标点 */
  sep: string;
  reasons: Record<BackendCoverage["missing"][number]["reason"], string>;
  unattributed: string;
}

/**
 * 一组读数纳入了几个后端的那一句（数、原因码、口径都由后端给，这里只按码取文案、填参数）。
 * 没有缺的后端、或后端不知道（null）时为空串：不写「缺几个」
 */
export function coverageNote(c: BackendCoverage | null | undefined, scope: string, t: CoverageTexts): string {
  if (!c || c.missing.length === 0) return "";
  const missing = c.missing.map((m) => fill(t.missing, { service: m.serviceKey, reason: t.reasons[m.reason] ?? m.reason })).join(t.sep);
  const head = fill(c.basis === "observed_backends" ? t.observed : t.partial, { scope, included: c.included, expected: c.expected, missing });
  return c.basis === "observed_backends" && c.unattributed > 0 ? `${head}${fill(t.unattributed, { n: c.unattributed })}` : head;
}
