"use client";

/**
 * 顶栏的时间范围（所有带时间的块共用）。固定的几档存描述，自定义存起止；取数那一刻再换算（查询键里放描述）。
 */
import { useSyncExternalStore } from "react";
import { crossesDays } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { useLongRangeInUse, useRangeInUse } from "@/ui/shell/range-use";
import { createLocalPreferenceStore } from "@/lib/local-preference-store";
import type { TimeRangeParams } from "@/lib/time-range";

export type UiRangePreset = "15m" | "1h" | "24h" | "7d";
export const UI_RANGE_PRESETS: UiRangePreset[] = ["15m", "1h", "24h", "7d"];

/** 更长的两档：日志、链路只留 7 天，只有主控另外存着更早的数的页面看得了（useLongUiRange），别的页面落回 7 天 */
export type LongRangePreset = "90d" | "1y";
const LONG_RANGE_PRESETS: LongRangePreset[] = ["90d", "1y"];
const ALL_PRESETS: (UiRangePreset | LongRangePreset)[] = [...UI_RANGE_PRESETS, ...LONG_RANGE_PRESETS];

/** 自定义的起止只在选定后这么久内有效：隔天打开不再停在很久以前的时段，回到 1 小时 */
export const CUSTOM_RANGE_TTL_MS = 12 * 3600_000;

/** 存成字符串：预设为 "1h"；自定义为 "custom:<from>~<to>@<选定时刻的毫秒数>"（起止为 RFC 3339） */
export const uiRangeStore = createLocalPreferenceStore<string>({
  storageKey: "atlhyper-ui-range",
  parse: (raw) => (raw && ((ALL_PRESETS as string[]).includes(raw) || raw.startsWith("custom:")) ? raw : "1h"),
  serverValue: "1h",
});

export type UiRange = { kind: "preset"; preset: UiRangePreset } | { kind: "custom"; from: string; to: string };
/** 顶栏里选得到的全部：多 90 天、1 年 */
export type LongUiRange = UiRange | { kind: "preset"; preset: LongRangePreset };

/** 自定义起止 → 存储值（记下选定的时刻） */
export function customRangeValue(from: string, to: string, savedAt: number = Date.now()): string {
  return `custom:${from}~${to}@${savedAt}`;
}

export function parseUiRange(raw: string, now: number = Date.now()): LongUiRange {
  if (raw.startsWith("custom:")) {
    const [span, savedRaw] = raw.slice("custom:".length).split("@");
    const [from, to] = span.split("~");
    const savedAt = Number(savedRaw);
    const fresh = Number.isFinite(savedAt) && now - savedAt >= 0 && now - savedAt <= CUSTOM_RANGE_TTL_MS;
    if (fresh && from && to && !Number.isNaN(Date.parse(from)) && !Number.isNaN(Date.parse(to))) return { kind: "custom", from, to };
    return { kind: "preset", preset: "1h" };
  }
  return { kind: "preset", preset: ALL_PRESETS.find((p) => p === raw) ?? "1h" } as LongUiRange;
}

const longPresetOf = (range: LongUiRange): LongRangePreset | null => (range.kind === "preset" && LONG_RANGE_PRESETS.find((p) => p === range.preset)) || null;

export const isLongPreset = (range: LongUiRange): range is { kind: "preset"; preset: LongRangePreset } => longPresetOf(range) !== null;

/** 只留 7 天的页面看哪一段：选了 90 天、1 年时是 7 天 */
export const withinWeek = (range: LongUiRange): UiRange => (isLongPreset(range) ? { kind: "preset", preset: "7d" } : range);

/** 顶栏在这一页上写什么：longest 是这一页看得了的最长一档，为空时只看得了 7 天。选的比它还长时按着它，fellBack 是原来选的那一档 */
export function shownRange(chosen: LongUiRange, longest: LongRangePreset | null): { range: LongUiRange; presets: (UiRangePreset | LongRangePreset)[]; fellBack: LongRangePreset | null } {
  if (longest === null) return { range: withinWeek(chosen), presets: UI_RANGE_PRESETS, fellBack: longPresetOf(chosen) };
  const presets = ALL_PRESETS.slice(0, ALL_PRESETS.indexOf(longest) + 1);
  const picked = longPresetOf(chosen);
  return picked === null || presets.includes(picked) ? { range: chosen, presets, fellBack: null } : { range: { kind: "preset", preset: longest }, presets, fellBack: picked };
}

/** 地址里带的一段时间（起止都是合法时刻、起早于止）→ 自定义范围；不成立时为 null */
export function fixedRangeOf(from: string, to: string): Extract<UiRange, { kind: "custom" }> | null {
  const a = Date.parse(from);
  const b = Date.parse(to);
  if (!from || !to || Number.isNaN(a) || Number.isNaN(b) || a >= b) return null;
  return { kind: "custom", from, to };
}

/** 顶栏现在选的范围，只读值（外壳经 useShownRange 用）；页面里跟着它走的块用 useUiRange */
export function useUiRangeValue(): [LongUiRange, (raw: string) => void] {
  const raw = useSyncExternalStore(uiRangeStore.subscribe, uiRangeStore.getSnapshot, uiRangeStore.getServerSnapshot);
  return [parseUiRange(raw), uiRangeStore.set];
}

/** 跟着顶栏的时间范围走的块用它：同时登记「这一页用得上」，顶栏才显示这一项。active 为假时不登记（这一页带着自己的一段时间） */
export function useUiRange(active = true): [UiRange, (raw: string) => void] {
  useRangeInUse(active);
  const [range, set] = useUiRangeValue();
  return [withinWeek(range), set];
}

/** 选的是 90 天、1 年，而这一块（用 useUiRange 的）只留 7 天：旁边要写明看的是最近 7 天 */
export function useCutToWeek(): boolean {
  return isLongPreset(useUiRangeValue()[0]);
}

/** 看得了更早的页用它：顶栏多出 90 天、1 年，longest 是这一页最长的一档。同一页上只留 7 天的块照旧用 useUiRange */
export function useLongUiRange(active = true, longest: LongRangePreset = "1y"): LongUiRange {
  useRangeInUse(active);
  useLongRangeInUse(longest, active);
  return shownRange(useUiRangeValue()[0], longest).range;
}

/** 顶栏的时间范围 → 查询参数（预设传描述，查询键稳定；自定义传起止） */
export function uiRangeParams(range: UiRange): TimeRangeParams {
  return range.kind === "preset" ? { since: range.preset } : { startTime: range.from, endTime: range.to };
}

/** 同 uiRangeParams，连同 90 天、1 年（写成天数） */
export const longRangeParams = (range: LongUiRange): TimeRangeParams => (isLongPreset(range) ? { since: `${PRESET_MS[range.preset] / 86400_000}d` } : uiRangeParams(range));

const PRESET_MS: Record<UiRangePreset | LongRangePreset, number> = { "15m": 900_000, "1h": 3600_000, "24h": 86400_000, "7d": 7 * 86400_000, "90d": 90 * 86400_000, "1y": 365 * 86400_000 };

/** 顶栏现在的时间窗（起止，毫秒） */
export function uiRangeWindow(range: LongUiRange, now: number): [number, number] {
  if (range.kind === "custom") return [Date.parse(range.from), Date.parse(range.to)];
  return [now - (PRESET_MS[range.preset] ?? 3600_000), now];
}

/** 「最早的数据」是取数那一刻往前推的，页面过一会儿才再取：正好选到保留期那么长时，差这么一点不算超出 */
const RETENTION_SLACK_MS = 10 * 60_000;

/** 时间窗的开始早于最早的数据（后端给）：前面一截会是空的 */
export function startsBeforeEarliest(range: LongUiRange, earliestAt: string | null | undefined, now: number): boolean {
  if (!earliestAt) return false;
  const earliest = Date.parse(earliestAt);
  return !Number.isNaN(earliest) && uiRangeWindow(range, now)[0] < earliest - RETENTION_SLACK_MS;
}

/** 顶栏的时间窗跨不跨天（列表的每行时间据此带不带日期） */
export function useRangeCrossesDays(): boolean {
  const [range] = useUiRange();
  const now = useNow(60_000).getTime();
  const [from, to] = uiRangeWindow(range, now);
  return crossesDays(from, to);
}

/** 顶栏现在选的那一段时间，给画图的横轴用（TimeChart 的 span） */
export function useUiRangeSpan(): { from: number; to: number } {
  return useRangeSpan(withinWeek(useUiRangeValue()[0]));
}

/** 一个时间范围现在是从几时到几时 */
export function useRangeSpan(range: LongUiRange): { from: number; to: number } {
  const now = useNow(60_000).getTime();
  const [from, to] = uiRangeWindow(range, now);
  return { from, to };
}
