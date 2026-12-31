/**
 * 页面外框（导航、顶栏、账号菜单）的英文文案。形状与 ui-shell-zh.ts 相同。
 */
import type { shellZh } from "./ui-shell-zh";

export const shellEn: typeof shellZh = {
  navLabel: "Pages",
  ask: "Ask AtlHyper",
  navGroups: { apps: "Apps", machines: "Machines" },
  nav: { home: "Overview", incidents: "Incidents", changes: "Changes", map: "Dependency map", services: "Services", middleware: "Databases & caches", errors: "Errors", aiApps: "AI apps", infra: "Nodes and machines", workloads: "Workloads", capacity: "Capacity", logs: "Logs", traces: "Traces", slo: "SLO" },
  threads: "Investigations",
  newThread: "+ New",
  skipToContent: "Skip to content",
  activeUnknown: "Couldn’t load the number of ongoing incidents",
  threadsFailed: "Couldn’t load recent investigations",
  askNeedsLevel: "Asking needs {need}",
  kit: "Design guide",
  devOnly: "Dev only",
  settings: "Settings",
  guestMark: "G",
  notLoggedIn: "Not signed in",
  noCluster: "No clusters yet",
  clusterCounts: "{nodes} {nodes|node|nodes} · {pods} {pods|Pod|Pods}",
  menu: "Menu",
  live: "Live · updated {ago}",
  liveUnknown: "Update status unknown",
  liveNever: "No data yet",
  clockAhead: "Data is ahead of time · clocks differ",
  staleAgo: "Stale data · {ago}",
  range: "Time range",
  ranges: { "15m": "15 min", "1h": "1 hour", "24h": "24 hours", "7d": "7 days", "90d": "90 days", "1y": "1 year" },
  rangeCustom: "Custom",
  rangeCustomValue: "{from} – {to}",
  searchOrAsk: "Search or ask",
  notifications: "Notifications",
};
