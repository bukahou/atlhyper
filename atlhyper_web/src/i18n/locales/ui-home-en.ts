/**
 * 总览（首页）的英文文案。形状与 ui-home-zh.ts 相同。
 */
import type { homeZh } from "./ui-home-zh";

export const homeEn: typeof homeZh = {
  crumb: "Overview",
  aitag: "AtlHyper brief",
  anomaliesMore: "{n} more",
  generated: "Generated {time}",
  dayZone: "“Last 7 days” splits days in the {tz} time zone",
  basisLead: "Based on",
  basis: { traces: "traces", metrics: "metrics", logs: "logs", k8s_events: "Kubernetes events" },
  pill: { clearing: "Cleared, confirming", incident: "Incident ongoing · {d}", incidentNoSince: "Incident ongoing", calm: "All clear · no incidents for {d}", calmNoSince: "All clear", learning: "Just started watching", watch: "Worth a look · no incidents for {d}", watchNoSince: "Worth a look", unknown: "Couldn’t load incidents", unknownNoSince: "Couldn’t load incidents" },
  partial: "Couldn’t load some parts of this brief: {parts}.",
  parts: { signals: "requests and latency", incidents: "incident summary", risk: "risk score", incident_detail: "incident details", investigation: "investigation result", slo: "SLO status" },
  actions: { viewIncident: "View incident", incidents: "Review incidents", ask: "Keep investigating", askCalm: "Ask a question" },
  askPlaceholder: "Ask AtlHyper, for example “Why is checkout slow?”, then press Enter",
  askLocked: "Asking needs {need}",
  chain: { title: "How the fault spread", sub: "Red dots mark when each link started to fail", fromRoot: "From the source to the last link" },
  p95: { title: "All traffic · P95 latency", sub: "P95 of all ingress traffic combined, {window}", empty: "No ingress latency data, {window}.", filling: "Just started. The chart fills in within a few minutes." },
  win: { last: "last {span}", now: "current reading", m: "{n} min", h: "{n} {n|hour|hours}", d: "{n} {n|day|days}", hm: "{h}h {m}m" },
  kpiWindow: "Value: {value} · chart: {window}",
  loadFailed: "Couldn’t load the brief",
  unavailable: "No brief yet: this cluster has no data.",
  kpi: { rps: "Ingress requests", error_rate: "Ingress error rate", p95: "Ingress P95 latency", risk: "Risk score" },
  units: { percent: "%", score: "/ 100" },
  services: { title: "Services", aside: "View all {n} →", asidePlain: "View all →", asideTop: "Top {shown} of {n} · View all →", empty: "No service traces, {window}." },
  ingress: { title: "Public domains", aside: "{n} total · SLO →", asidePlain: "SLO →", empty: "No ingress SLO data yet.", rest: "{n} more", quiet: "{n} without requests in the SLO window", sep: ", ", window: "SLO window: {target} · bars: {bars}" },
  nodes: { title: "Nodes", aside: "{n} total · Infrastructure →", asideTop: "Top {shown} of {n} · Infrastructure →", asidePlain: "Infrastructure →", cpu: "CPU", mem: "Memory", disk: "Disk", temp: "CPU {n} °C", pods: "{n} {n|Pod|Pods}", empty: "No node metrics yet." },
  logs: { title: "Logs", aside: "Logs →", total: "{n} {n|log|logs}, {window}", errors: "{n} {n|error|errors}", chart: "Bars: {window}", topError: "Most frequent error, {window} · {service} · {n}×", noErrors: "No errors, {window}.", totalFailed: "Couldn’t load the count", topErrorFailed: "Couldn’t load the most frequent error", empty: "No recent logs." },
  incidents: { title: "Incidents", aside: "View all →", empty: "No recent incidents.", ongoing: "Ongoing for {d}", recovered: "Recovered after {d}", window: "Latest {n}, any date" },
  changes: { title: "Recent changes", aside: "View all →", asideCount: "{n} {n|change|changes}, {window} · View all →", empty: "No changes, {window}.", emptySince: "No changes recorded. AtlHyper started watching this cluster at {at}; changes before that are unknown." },
};
