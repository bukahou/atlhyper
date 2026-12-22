/**
 * 入口表里目标窗口没有请求的那几个：排在最后（后端排好），收成一行。没采到（这一轮快照里没有目标窗口的数据）的不算，照常列。
 */
import type { DomainSLOV2 } from "@/types/slo";

export function splitQuiet(domains: DomainSLOV2[]): { busy: DomainSLOV2[]; quiet: DomainSLOV2[] } {
  const isQuiet = (d: DomainSLOV2) => d.targetSummary === null && d.targetWindowCollected;
  return { busy: domains.filter((d) => !isQuiet(d)), quiet: domains.filter(isQuiet) };
}
