/**
 * 总览（首页）的英文文案。形状与 ui-home-zh.ts 相同。
 */
import type { homeZh } from "./ui-home-zh";

export const homeEn: typeof homeZh = {
  crumb: "Overview",
  cut: { title: "Couldn’t load the latest data, so it’s unclear whether anything is wrong", then: "Below is what was loaded at {at}." },
  partial: "Couldn’t load some parts of this brief: {parts}.",
  parts: { signals: "requests and latency", incidents: "incident summary", risk: "risk score", incident_detail: "incident details", investigation: "investigation result", slo: "SLO status", freshness: "data freshness", services: "service status" },
  askPlaceholder: "Ask AtlHyper, such as “Why did checkout get slower?”",
  askPlaceholderNow: "Ask AtlHyper about this",
  askAbout: "About incident {id} ({subject}): {q}",
  askLocked: "Asking needs {need}",
  watch: { title: "Worth a look", count: "{n} {n|item|items}", more: "{n} more", missing: "Couldn’t load {parts}", parts: { services: "whether releases made things worse", risk: "unusual signals", slo: "domain SLO status" } as Record<string, string>, outdated: "The latest data hasn’t arrived, so it’s unclear whether there is anything else to look at." },
  now: {
    pill: { live: "Happening now · {d} so far · not fixed", liveNoSince: "Happening now", clearing: "Getting better · lasted {d}" },
    now: "now",
    why: "Why",
    todo: "What to do",
    causeNone: "Not investigated yet",
    earlier: "From the investigation at {at}; no conclusion for this round yet",
    gap: "Still missing: {s}",
    adviceNone: "No suggestion was given",
    advicePending: "Suggestions come when the investigation finishes",
    see: "See how to fix it",
    figure: "{name} · {metric}",
    others: "{n} more happening at the same time",
    othersMore: "{n} more on the incidents page →",
    steps: { together: "{name} and more, {n} in all, broke within the same minute", release: "{name} was released", source: "{at} · source", began: "{name} started failing", dragged: "{name} went bad too", draggedMore: "{name} and others ({n}) went bad too", fine: "Not affected", rest: "The other {n|service|services}", checked: "{names} checked, not affected" },
  },
  win: { last: "last {span}", now: "current reading", m: "{n} min", h: "{n} {n|hour|hours}", d: "{n} {n|day|days}", hm: "{h}h {m}m" },
  loadFailed: "Couldn’t load the brief",
  unavailable: "No brief yet: this cluster has no data.",
  kpi: { rps: "Incoming requests", failed: "Failed", p95: "P95" },
  apps: { title: "Apps", all: "Service map →", app: "App", services: "Services", rps: "Requests", status: "Status", unnamed: "Other", fine: "Healthy", one: "{name} is unhealthy", troubled: "{n} unhealthy", unknown: "Too early to tell", unsure: "{n} more: too early to tell", counted: "Requests from outside ({names}), {window}", empty: "No service traces {window}." },
  machines: { title: "Machines", all: "Nodes and machines →", some: "{shown} of {n} →", machine: "Machine", memory: "Memory", disk: "Disk", outside: "Outside", silent: "Silent since {at}", off: "Off since {at}", nodesMissing: "Couldn’t get the K8s node readings", empty: "No machine readings yet." },
  recent: { title: "What went wrong recently", all: "View all →", week: "{n} in the last 7 days · View all →", empty: "Nothing went wrong recently.", over: "Recovered after {d}", live: "Not over, {d} so far" },
  changes: { title: "Recent changes", aside: "View all →", asideCount: "{n} {n|change|changes}, {window} · View all →", empty: "No changes, {window}.", routineOnly: "Only {n} routine {n|change|changes} such as finished jobs and autoscaling, {window} →", emptySince: "No changes recorded. AtlHyper started watching this cluster at {at}; changes before that are unknown." },
};
