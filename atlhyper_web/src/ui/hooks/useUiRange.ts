"use client";

/**
 * 顶栏的时间范围（所有带时间的块共用）。固定的几档存描述，自定义存起止；取数那一刻再换算（查询键里放描述）。
 */
import { useSyncExternalStore } from "react";
import { createLocalPreferenceStore } from "@/lib/local-preference-store";
import type { TimeRangeParams } from "@/lib/time-range";

export type UiRangePreset = "15m" | "1h" | "24h" | "7d";
export const UI_RANGE_PRESETS: UiRangePreset[] = ["15m", "1h", "24h", "7d"];

/** 存成字符串：预设为 "1h"；自定义为 "custom:<from>~<to>"（RFC 3339） */
export const uiRangeStore = createLocalPreferenceStore<string>({
  storageKey: "atlhyper-ui-range",
  parse: (raw) => (raw && (UI_RANGE_PRESETS.includes(raw as UiRangePreset) || raw.startsWith("custom:")) ? raw : "1h"),
  serverValue: "1h",
});

export type UiRange = { kind: "preset"; preset: UiRangePreset } | { kind: "custom"; from: string; to: string };

export function parseUiRange(raw: string): UiRange {
  if (raw.startsWith("custom:")) {
    const [from, to] = raw.slice("custom:".length).split("~");
    if (from && to && !Number.isNaN(Date.parse(from)) && !Number.isNaN(Date.parse(to))) return { kind: "custom", from, to };
    return { kind: "preset", preset: "1h" };
  }
  return { kind: "preset", preset: (UI_RANGE_PRESETS as string[]).includes(raw) ? (raw as UiRangePreset) : "1h" };
}

export function useUiRange(): [UiRange, (raw: string) => void] {
  const raw = useSyncExternalStore(uiRangeStore.subscribe, uiRangeStore.getSnapshot, uiRangeStore.getServerSnapshot);
  return [parseUiRange(raw), uiRangeStore.set];
}

/** 顶栏的时间范围 → 查询参数（预设传描述，查询键稳定；自定义传起止） */
export function uiRangeParams(range: UiRange): TimeRangeParams {
  return range.kind === "preset" ? { since: range.preset } : { startTime: range.from, endTime: range.to };
}
