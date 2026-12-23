/**
 * Pod 的 CPU / 内存曲线的英文文案。形状与 ui-podseries-zh.ts 相同。
 */
import type { podSeriesZh } from "./ui-podseries-zh";

export const podSeriesEn: typeof podSeriesZh = {
  cpu: "Pod CPU",
  memory: "Pod memory",
  sub: "Highest Pod · average {avg}",
  subStale: "Highest Pod · data stops at {time}",
  limit: "Limit {value}",
  noLimit: "No limit set",
  empty: "No Pod resource data in this period (the collector’s kubelet statistics).",
  noWorkload: "Can’t tell which workload runs this service, so Pod resources can’t be loaded.",
  cores: "{n} {n|core|cores}",
  drawerTitle: "Resource usage",
  podStale: "Data stops at {time}",
  limitShare: "{pct}% of limit",
  podEmpty: "No resource data for this Pod in this period (the collector’s kubelet statistics).",
};
