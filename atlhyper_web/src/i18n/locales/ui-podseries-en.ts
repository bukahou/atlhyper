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
  throttleHigh: "Container {name} is often throttled: in {pct}% of the time slices it used up its CPU limit and had to wait.",
  throttleSome: "Container {name} is sometimes throttled: in {pct}% of the time slices it used up its CPU limit and had to wait.",
  throttleWorst: " Most affected Pod: {pod}, {pct}%.",
  throttleNone: "Not throttled.",
  throttleNoLimit: "No CPU limit is set, so it cannot be throttled.",
  throttleNoData: "No data on whether it was throttled.",
  throttleMissing: "No data on whether container {names} was throttled.",
  throttleFailed: "Whether it was throttled could not be loaded this time.",
};
