/**
 * 顶栏「数据有多新」按后端给的状态码取哪句说法（判定都在后端，这里只按码选句子）。
 * 请求失败（哪怕还留着上一次的结果）或还没取到时是「更新状态未知」，⛔ 不拿缓存说实时。
 */
import type { components } from "@/types/api.gen";

type FreshnessResponse = components["schemas"]["FreshnessResponse"];
type SignalFreshness = FreshnessResponse["signals"][number];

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
      return head.at ? { kind: head.status, at: head.at, warn: head.status === "stale" || data.clockBehindSeconds !== null || losingData(data) } : { kind: "unknown", warn: true };
    default:
      return { kind: "unknown", warn: false };
  }
}

/** 刚丢过数据、或写库跟不上（后端判） */
const losingData = (data: FreshnessResponse) => !!data.intake && (data.intake.recent || data.intake.queueFilling);

/**
 * 弹层里一个信号那一行怎么说：没有装遥测的写没有装、不标黄；请求失败时（哪怕还留着上一次的结果）一律「未知」、黄点、不带安静 / 断流的附注，
 * ⛔ 不拿上一次的结果给绿点与「多久前」；否则按后端给的状态码
 */
export type SignalRowView =
  | { kind: "unknown"; warn: true }
  | { kind: "not_installed"; warn: false; note: null }
  | { kind: "clock_ahead" | "never" | "unreadable"; warn: boolean; note: SignalNote }
  | { kind: "ago"; at: string; warn: boolean; note: SignalNote };
type SignalNote = "quiet" | "silent" | null;

export function signalRowView(isError: boolean, sig: SignalFreshness): SignalRowView {
  if (isError) return { kind: "unknown", warn: true };
  if (sig.status === "not_installed") return { kind: "not_installed", warn: false, note: null };
  const warn = sig.status === "stale" || sig.status === "absent" || sig.status === "clock_skew" || sig.status === "silent";
  const note: SignalNote = sig.status === "idle" ? "quiet" : sig.status === "silent" ? "silent" : null;
  if (sig.status === "clock_skew") return { kind: "clock_ahead", warn, note };
  // 断了又不知道最后是什么时候：存监控数据的库现在查不了，不是从来没有过
  if (sig.status === "stale" && !sig.lastDataAt) return { kind: "unreadable", warn, note };
  return sig.lastDataAt ? { kind: "ago", at: sig.lastDataAt, warn, note } : { kind: "never", warn, note };
}

/** 集群的时钟与主控差多少（后端判过，差不到一分钟时没有）：慢还是快、差几秒 */
export function clusterClockView(isError: boolean, data: FreshnessResponse | null | undefined): { behind: boolean; seconds: number } | null {
  const seconds = data?.clockBehindSeconds ?? null;
  return isError || seconds === null ? null : { behind: seconds > 0, seconds: Math.abs(seconds) };
}
