"use client";

/**
 * 顶栏的时间范围（所有带时间的块共用）。固定的几档存描述，自定义存起止；取数那一刻再换算（查询键里放描述）。
 */
import { useSyncExternalStore } from "react";
import { createLocalPreferenceStore } from "@/lib/local-preference-store";
import type { TimeRangeParams } from "@/lib/time-range";

export type UiRangePreset = "15m" | "1h" | "24h" | "7d";
export const UI_RANGE_PRESETS: UiRangePreset[] = ["15m", "1h", "24h", "7d"];

/** 自定义的起止只在选定后这么久内有效：隔天打开不再停在很久以前的时段，回到 1 小时 */
export const CUSTOM_RANGE_TTL_MS = 12 * 3600_000;

/** 存成字符串：预设为 "1h"；自定义为 "custom:<from>~<to>@<选定时刻的毫秒数>"（起止为 RFC 3339） */
export const uiRangeStore = createLocalPreferenceStore<string>({
  storageKey: "atlhyper-ui-range",
  parse: (raw) => (raw && (UI_RANGE_PRESETS.includes(raw as UiRangePreset) || raw.startsWith("custom:")) ? raw : "1h"),
  serverValue: "1h",
});

export type UiRange = { kind: "preset"; preset: UiRangePreset } | { kind: "custom"; from: string; to: string };

/** 自定义起止 → 存储值（记下选定的时刻） */
export function customRangeValue(from: string, to: string, savedAt: number = Date.now()): string {
  return `custom:${from}~${to}@${savedAt}`;
}

export function parseUiRange(raw: string, now: number = Date.now()): UiRange {
  if (raw.startsWith("custom:")) {
    const [span, savedRaw] = raw.slice("custom:".length).split("@");
    const [from, to] = span.split("~");
    const savedAt = Number(savedRaw);
    const fresh = Number.isFinite(savedAt) && now - savedAt >= 0 && now - savedAt <= CUSTOM_RANGE_TTL_MS;
    if (fresh && from && to && !Number.isNaN(Date.parse(from)) && !Number.isNaN(Date.parse(to))) return { kind: "custom", from, to };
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
