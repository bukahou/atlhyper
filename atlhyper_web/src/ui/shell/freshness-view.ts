/**
 * 顶栏「数据有多新」按后端给的状态码取哪句说法（判定都在后端，这里只按码选句子）。
 * 请求失败（哪怕还留着上一次的结果）或还没取到时是「更新状态未知」，⛔ 不拿缓存说实时。
 */
import type { components } from "@/types/api.gen";

type FreshnessResponse = components["schemas"]["FreshnessResponse"];

/** unknown 更新状态未知 / never 还没有数据 / clock_ahead 时钟超前 / stale 数据旧了 / live 实时；warn 时那个点变黄 */
export type HeadlineView = { kind: "unknown" | "never" | "clock_ahead"; warn: boolean } | { kind: "live" | "stale"; at: string; warn: boolean };

export function headlineView(isError: boolean, data: FreshnessResponse | null | undefined): HeadlineView {
  if (isError) return { kind: "unknown", warn: true };
  const head = data?.headline;
  if (!head) return { kind: "unknown", warn: false };
  switch (head.status) {
    case "absent":
      return { kind: "never", warn: true };
    case "clock_skew":
      return { kind: "clock_ahead", warn: true };
    case "live":
    case "stale":
      return head.at ? { kind: head.status, at: head.at, warn: head.status === "stale" } : { kind: "unknown", warn: true };
    default:
      return { kind: "unknown", warn: false };
  }
}
