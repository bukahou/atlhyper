/**
 * 外部探测的英文说法（并进 insight.codes）。形状与 ui-insight-external-zh.ts 相同。
 */
import type { externalCodesZh } from "./ui-insight-external-zh";

export const externalCodesEn: typeof externalCodesZh = {
  "why.external_reachable": "All {count} external {count|probe|probes} in this period got through, so outside access is ruled out: users can reach it.",
  "why.external_unverified": "Every external probe got an answer in this period, but {count} returned 4xx. Nobody has set a check path for this domain, and its home page has never opened successfully, so its health is unknown. This only rules out “unreachable”.",
  "why.external_no_data": "No external probe results for this domain in this period, so outside access can’t be judged.",
  "why.external_first": "External probes saw it first: they failed {leadSeconds} before the first link in the cluster (the source). That is a symptom seen from outside, not a link in the chain. The source is still the first problem inside the cluster.",
  "evidence.probe_attempts": "Latest external probes",
  "evidence.probe_window": "{count} {count|probe|probes} during the incident, {failed} failed",
  "evidence.probe_window_unverified": "{count} {count|probe|probes} during the incident, {failed} failed, {unverified} answered but health unknown",
  "evidence.probe_unverified": "It answered, but {path} returned {status}, so its health is unknown (no check path set)",
  "evidence.probe_ok": "Opened (status {status})",
  "evidence.probe_bad_status": "It answered, but status {status} doesn’t count as open",
  "evidence.probe_error": "Didn’t open: {errorType}",
  "evidence.probe_dns": "DNS",
  "evidence.cert_plain_http": "No certificate (this domain only serves http)",
  "evidence.probe_phases": "Where the latest probe spent its time",
};
