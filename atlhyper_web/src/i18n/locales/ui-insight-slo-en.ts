/**
 * SLO 页与入口的结论的英文说法（并进 insight.codes）。形状与 ui-insight-slo-zh.ts 相同。
 */
import type { sloCodesZh } from "./ui-insight-slo-zh";

export const sloCodesEn: typeof sloCodesZh = {
  "slo.none": "No SLO data for public domains yet.",
  "slo.ok": "All {total} public {total|domain meets its|domains meet their} SLO (window: {span}).",
  "slo.too_early": "{count} {count|domain has|domains have} too little data to judge (only {dataSeconds}).",
  "slo.partial_data": "There is only {dataSeconds} of data, less than the SLO window ({span}), so this is based on what is there.",
  "slo.domain_too_early": "Too little data to judge: only {dataSeconds}, {failed} of {requests} {requests|request|requests} failed.",
  "slo.no_traffic": "None of the {total} public {total|domain|domains} had requests in the SLO window ({span}), so there is nothing to judge.",
  "slo.quiet_domains": "{count} more had no requests in the SLO window ({span}).",
  "slo.not_collected": "Couldn’t read SLO window data for {count} {count|domain|domains} this round, so {count|it|they} can’t be judged.",
  "slo.breaching": "{count} of {total} public {total|domain|domains} {count|misses its|miss their} SLO (window: {span}). The worst is {host}.",
  "slo.at_risk": "{count} of {total} public {total|domain|domains} {count|is|are} close to missing the SLO (window: {span}). Watch {host} first.",
  "slo.tightest": "{host} has the least error budget left: {pct}%.",
  "slo.slowest": "{host} has the slowest P95: {p95Ms}.",
  "slo.exhaust": "At the current rate, {host} runs out of error budget in {exhaustSeconds}.",
  "slo.cert_expiring": "The certificate of {host} expires in {daysLeft} {daysLeft|day|days} with no sign of renewal ({count} expiring soon in total).",
  "slo.budget_exhausted": "{host} has used up its error budget ({count} {count|domain has|domains have} in total).",
  "slo.domain_none": "No requests in the SLO window ({span}).",
  "slo.domain_not_collected": "Couldn’t read data for the SLO window ({span}) this round, so it can’t be judged.",
  "slo.domain_ok": "On target over the SLO window ({span}): availability {availability}% (target {target}%), P95 {p95Ms} (target {targetMs}).",
  "slo.domain_below": "Availability is {availability}% over the SLO window ({span}), below the {target}% target.",
  "slo.domain_slow": "P95 is {p95Ms} over the SLO window ({span}), above the {targetMs} target.",
  "slo.domain_burning": "Both are on target, but the error budget is going fast.",
  "slo.domain_budget_left": "{pct}% of the error budget is left.",
  "slo.domain_budget_exhausted": "The error budget is used up.",
  "slo.domain_exhaust": "{pct}% of the error budget is left. At the current rate it runs out in {exhaustSeconds}.",
  "slo.domain_low_traffic": "Only {total} {total|request|requests} in the SLO window ({span}), {bad} failed. Percentages can mislead at this volume.",
  "slo.domain_errors_from": "{pct}% of failed requests come from {service}.",
};
