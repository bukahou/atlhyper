/**
 * 后端给的级别 → 颜色。等级由后端判，这里只定上什么色；认不得的不上色。
 */
import type { Tone } from "@/types/tone";

/** K8s 事件的级别（EventLog.severity 等） */
export const EVENT_SEVERITY_TONE: Record<string, Tone> = { critical: "crit", error: "crit", warning: "warn", info: "" };

/** 资源状态的等级（statusLevel） */
export const STATUS_LEVEL_TONE: Record<string, Tone> = { error: "crit", warning: "warn", success: "ok" };
