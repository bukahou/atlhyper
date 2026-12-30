/**
 * SLO 页与入口的结论的英文说法（并进 insight.codes）。形状与 ui-insight-slo-zh.ts 相同。
 */
import type { sloCodesZh } from "./ui-insight-slo-zh";

export const sloCodesEn: typeof sloCodesZh = {
  "slo.none": "No SLO data for public domains yet.",
  "slo.ok": "All {total} {total|domain meets its|domains meet their} SLO (over {span}).",
  "slo.too_early": "{count} {count|domain has|domains have} too little data to judge (only {dataSeconds}).",
  "slo.partial_data": "There is only {dataSeconds} of data, less than {span}, so this is based on what is there.",
  "slo.no_traffic": "None of the {total} {total|domain|domains} had requests (over {span}), so there is nothing to judge.",
  "slo.quiet_domains": "{count} more had no requests.",
  "slo.not_collected": "Couldn’t read data for {count} {count|domain|domains} this time, so {count|it|they} can’t be judged.",
  "slo.breaching": "{count} of {total} {total|domain|domains} {count|misses its|miss their} SLO (over {span}). The worst is {host}.",
  "slo.outside_down": "{host} doesn’t open from outside ({count} {count|domain|domains} down in total).",
  "slo.exhaust": "At the current rate, {host} runs out of error budget in {exhaustSeconds}.",
  "slo.cert_expiring": "The certificate of {host} expires in {daysLeft} {daysLeft|day|days} with no sign of renewal ({count} expiring soon in total).",
};
