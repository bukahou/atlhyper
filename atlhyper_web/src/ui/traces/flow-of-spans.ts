/**
 * 以前存下的回答里的链路只有各段、没有排好的每一步：一段写一行，不合并、不算时间花在哪。
 */
import type { Span, TraceFlow } from "@/types/model/apm";

export function flowOfSpans(spans: Span[]): TraceFlow {
  const names = [...new Set(spans.map((s) => s.serviceName))];
  return {
    services: names.map((name) => ({ name, namespace: "", environment: "", ms: 0, pct: 0, mostly: "" })),
    steps: spans.map((s) => ({
      id: s.spanId, callerId: "", depth: s.depth ?? 0, kind: s.db ? "database" : "service", service: names.indexOf(s.serviceName), target: s.db?.system ?? "", mark: s.db ? "DB" : "",
      text: s.operation || s.spanName, fullText: s.db?.statement || s.operation || s.spanName, offsetMs: s.offsetMs ?? 0, durationMs: s.durationMs, calleeMs: null, failed: s.statusCode === "Error", slowest: false, onSlowPath: true,
    })),
    runs: [], others: { steps: 0, ms: 0 }, path: { columns: 0, nodes: [], links: [] },
  };
}
