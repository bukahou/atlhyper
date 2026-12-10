/**
 * 日志级别的配色：按后端给的级别类别（level，severity 归到哪一类由后端的类别表定）取，页面只认这一份。
 */
import type { components } from "@/types/api.gen";
import type { Tone } from "@/ui/primitives/basic";

export type LogLevel = components["schemas"]["LogLevel"];

const TONE: Record<LogLevel, Tone> = { error: "crit", warn: "warn", info: "", other: "" };

export function logLevelTone(level: string): Tone {
  return TONE[level as LogLevel] ?? "";
}
