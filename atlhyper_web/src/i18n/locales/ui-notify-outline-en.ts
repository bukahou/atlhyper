/** English copy for "what is notified right now" in notification settings */
import type { notifyOutlineZh } from "./ui-notify-outline-zh";

export const notifyOutlineEn: typeof notifyOutlineZh = {
  say: {
    ok: "When something breaks, {names} will be told",
    partly: "When something breaks, {names} will be told, but some destinations have problems",
    none: "Right now nobody would be told when something breaks",
    off: "Incident notifications are off: nothing is sent when something breaks",
  },
  fix: { none: "See receivers", off: "Turn on" },
  quiet: "In effect now: {list}. Whatever they cover is not notified.",
  quietSilences: "silences: {n}",
  quietWindows: "maintenance windows: {n}",
  title: "What goes to whom",
  what: "What happens",
  to: "Sent to",
  why: "Decided by",
  topics: { incident: "Something breaks (incidents)", heartbeat: "Station stops reporting", telemetry: "Monitoring data stops", k8s_event: "Every single K8s event" },
  everySeverity: "Every severity",
  severities: "Severity {list}",
  otherClusters: "all other clusters",
  off: "Off, not sent",
  outcome: { muted: "A rule says to tell nobody", below_min: "Below the policy's minimum severity, not sent", nobody: "Should be sent, but there is no receiver", cannot: "Nobody can receive it" },
  problem: { disabled: "disabled", no_webhook: "no webhook", no_recipients: "no recipients", no_smtp: "outgoing mail not set up", unsupported: "unknown type", last_failed: "last one failed" },
  byRule: "Rule “{name}”",
  byPolicy: "Policy, when no rule matches",
  last: "Last sent: {when} → {name}, {status}",
  never: "No notification has been sent yet",
  allSent: "Everything sent",
};
