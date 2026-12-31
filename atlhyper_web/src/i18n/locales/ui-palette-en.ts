/**
 * 快速跳转与搜索的英文文案。形状与 ui-palette-zh.ts 相同。
 */
import type { paletteZh } from "./ui-palette-zh";

export const paletteEn: typeof paletteZh = {
  placeholder: "Search objects and pages, or ask a question",
  groupAsk: "Ask AtlHyper",
  groupPages: "Go to",
  groupEntities: "Objects",
  askNew: "New investigation",
  askHint: "Ask AtlHyper a question",
  page: "Page",
  searching: "Searching…",
  searchFailed: "Search failed. Try again later.",
  searchNone: "No matching objects",
  searchTooLong: "The search text is too long. Shorten it and try again.",
  searchPartial: "Couldn’t search {what}. Other results are complete.",
  searchSources: { resources: "cluster resources", incidents: "incidents", errors: "errors" },
  more: "There are more results. Type more to narrow them down.",
  subtitle: {
    service: "Service · {namespace}",
    pod: "Pod · {namespace} · {status}",
    node: "Node",
    nodeNotReady: "Node · not ready",
    workload: "{kind} · {namespace}",
    middleware: "{kind} · {namespace}",
    ingress: "Public domain",
    incident: "Incident · {state}",
    incidentPlanned: "Incident · {state} · planned",
    error: "Error · {service} · {operation}",
    errorCall: "Error · {service} · outgoing call (seeing the path needs a higher access level)",
  },
};
