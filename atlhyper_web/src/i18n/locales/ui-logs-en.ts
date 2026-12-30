/**
 * 日志页的英文文案。形状与 ui-logs-zh.ts 相同。
 */
import type { logsZh } from "./ui-logs-zh";

export const logsEn: typeof logsZh = {
  crumb: "Logs",
  title: "Logs",
  desc: "Logs from all services. Search by keyword, or filter by level and service.",
  search: "Search logs, press Enter",
  searchLocked: "Searching needs {need}",
  ask: "Let AtlHyper search",
  topErrors: { title: "Most frequent errors", all: "All {n} kinds", open: "Errors page", empty: "No server-side errors in this period." },
  filters: { level: "Level", service: "Service", namespace: "Namespace", chip: "{label}: {value}", searchChip: "“{q}”" },
  chart: { title: "Logs over time", sub: "Stacked by level", subUntil: "Stacked by level · up to {to}", empty: "No logs in this time range.", unit: "", oldAgent: "This cluster’s Station or v3 Agent is an older version and doesn’t count logs by level." },
  levels: { error: "Error", warn: "Warning", info: "Info", other: "Other" },
  compare: {
    title: "Compare · P95 latency of {service}, same period as the logs above",
    pick: "Pick a service to compare its P95 latency",
    empty: "No requests to {service} in this period",
    noTraces: "{service} sends no traces, so there is no latency to compare",
    custom: "No comparison for custom time ranges (recent periods only)",
  },
  facets: { levels: "Level", services: "Service", namespaces: "Namespace", unnamed: "No service name (container logs)", none: "None." },
  list: {
    title: "Logs",
    hint: "Newest first · click a row to expand",
    more: "Load older",
    empty: "No matching logs in this time range.",
    containerHidden: "Not listed: {n} container {n|log|logs}. Reading them needs {need}.",
    containerNotSearched: "Container logs were not searched ({n} in this time range). Reading them needs {need}.",
    latest: "Latest {count} · click a row to expand",
    shownUntil: "{count} of {total} up to {to}",
    paused: "Auto-refresh is paused: while you read, the list stays at {to} so that new logs don’t push it away.",
    resume: "Back to latest",
    capped: "You can go back {max} logs at most. For older ones, narrow the time range or add filters.",
  },
  fields: { machine: "Outside machine", service: "Service", namespace: "Namespace", pod: "Pod", container: "Container", time: "Time", timeUtc: "Time (original, UTC)", scope: "Source", trace: "Request", attributes: "Attributes" },
};
