/**
 * 顶栏的时间范围 → AI 应用接口的时间范围：预设在取数那一刻换成 [现在 - 长度, 现在]，自定义原样给。
 */
import type { GenAIRange } from "@/queries/genai";
import type { UiRange, UiRangePreset } from "@/ui/hooks/useUiRange";

const PRESET_MS: Record<UiRangePreset, number> = { "15m": 15 * 60_000, "1h": 3_600_000, "24h": 86_400_000, "7d": 7 * 86_400_000 };

export function genaiRange(range: UiRange, now: () => number = Date.now): GenAIRange {
  if (range.kind === "custom") return { key: `${range.from}~${range.to}`, resolve: () => ({ from: range.from, to: range.to }) };
  const span = PRESET_MS[range.preset];
  return {
    key: range.preset,
    resolve: () => {
      const end = now();
      return { from: new Date(end - span).toISOString(), to: new Date(end).toISOString() };
    },
  };
}
