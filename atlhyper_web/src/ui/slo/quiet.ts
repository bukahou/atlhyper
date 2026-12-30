/**
 * 表里什么都没有的那几行：目标窗口里没有请求、也没有从外面探测（带通配符的网址），收成最后一行。
 * 有探测的、这一次没读到的不算，照常列。
 */
import type { DomainSLOV2 } from "@/types/slo";

export function splitQuiet(domains: DomainSLOV2[]): { busy: DomainSLOV2[]; quiet: DomainSLOV2[] } {
  const isQuiet = (d: DomainSLOV2) => d.outlook.code === "no_requests" && d.probe === null;
  return { busy: domains.filter((d) => !isQuiet(d)), quiet: domains.filter(isQuiet) };
}
