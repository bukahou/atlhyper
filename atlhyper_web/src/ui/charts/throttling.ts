/**
 * CPU 图下面那几句：这段时间里被限流（用完了 CPU 上限那一份、停下来等）的情况。
 * 有多厉害、占多少、哪个 Pod 最多都是后端给的，这里只挑出来写成话。
 */
import type { PodSeriesView, PodThrottling } from "@/api/pod-series";
import type { podSeriesZh } from "@/i18n/locales/ui-podseries-zh";
import { fill } from "@/lib/format/template";
import type { PodSeriesScope } from "./podseries";

export interface ThrottlingLine {
  warn: boolean;
  text: string;
}

export function throttlingLines(throttling: PodSeriesView["throttling"], scope: PodSeriesScope, texts: typeof podSeriesZh): ThrottlingLine[] {
  if (!throttling) return [];
  const plain = (text: string): ThrottlingLine => ({ warn: false, text });
  if (throttling.status !== "measured") {
    return [plain({ no_limit: texts.throttleNoLimit, no_data: texts.throttleNoData, failed: texts.throttleFailed }[throttling.status])];
  }
  const lines = throttling.containers.filter((c) => c.level === "high" || c.level === "some").map((c) => throttledLine(c, scope, texts));
  if (lines.length === 0) lines.push(plain(texts.throttleNone));
  const missing = throttling.containers.filter((c) => c.status === "no_data").map((c) => c.name);
  if (missing.length > 0) lines.push(plain(fill(texts.throttleMissing, { names: missing.join(", ") })));
  return lines;
}

function throttledLine(c: PodThrottling["containers"][number], scope: PodSeriesScope, texts: typeof podSeriesZh): ThrottlingLine {
  const high = c.level === "high";
  const parts = [fill(high ? texts.throttleHigh : texts.throttleSome, { name: c.name, pct: c.pct ?? 0 })];
  if (scope === "workload" && c.worstPod !== null) parts.push(fill(texts.throttleWorst, { pod: c.worstPod, pct: c.worstPct ?? 0 }));
  return { warn: high, text: parts.join("") };
}
