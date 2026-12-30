/**
 * 日志页的英文文案。形状与 ui-logs-zh.ts 相同。
 */
import type { logsZh } from "./ui-logs-zh";

export const logsEn: typeof logsZh = {
  crumb: "Logs",
  title: "Logs",
  search: "Search logs, press Enter",
  searchLocked: "Searching needs {need}",
  ask: "Let AtlHyper search",
  topErrors: { title: "Most frequent errors", all: "All {n} kinds", failed: "Couldn’t load the most common error" },
  filters: { level: "Level", service: "Service", namespace: "Namespace", chip: "{label}: {value}", searchChip: "“{q}”" },
  chart: { drag: "Drag to look at one stretch only", bar: "{at} · {n} {n|entry|entries}", barWithErrors: "{at} · {n} {n|entry|entries}, {errors} {errors|error|errors}", title: "Logs over time", empty: "No logs in this time range.", oldAgent: "This cluster’s Station or v3 Agent is an older version and doesn’t count logs by level." },
  levelAll: "All",
  sources: { app: "Apps", container: "Container output" } as Record<string, string>,
  levels: { error: "Error", warn: "Warning", info: "Info", other: "Other" },
  compare: "For comparison: P95 latency of {service} over the same time",
  facets: { services: "Service", namespaces: "Namespace", sources: "Source", none: "None." },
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
  fields: { level: "Level", machine: "Outside machine", service: "Service", namespace: "Namespace", pod: "Pod", container: "Container", time: "Time", timeUtc: "Time (original, UTC)", scope: "Source", trace: "Request", attributes: "Attributes" },
};
