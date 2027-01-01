/** 假链路的各段 → 后端排好的每一步（真的排法在主控的 tracesteps，这里只照着数据写：一段一步，不合并） */
import type { Schemas } from "../support/routes";

type Flow = Schemas["APMTraceFlow"];

interface FlowNotes {
  slowest?: string;
  /** 最费时的那条路上的几段；不给 = 都在 */
  onPath?: string[];
  runs?: Flow["runs"];
  othersMs?: number;
}

export function flowOf(spans: Schemas["APMSpan"][], { slowest = "", onPath, runs = [], othersMs = 0 }: FlowNotes = {}): Flow {
  const names = [...new Set(spans.map((s) => s.serviceName))];
  const has = (id: string) => !onPath || onPath.includes(id);
  const own = names.map((name) => spans.filter((s) => s.serviceName === name).reduce((sum, s) => sum + s.durationMs / (s.depth + 1), 0));
  const sum = own.reduce((a, b) => a + b, 0) || 1;
  const databases = [...new Set(spans.flatMap((s) => (s.db ? [s.db.system] : [])))];
  const links = new Map<string, Flow["path"]["links"][number]>();
  const link = (source: string, target: string, ms: number) => {
    const l = links.get(`${source}>${target}`) ?? { source, target, count: 0, ms: 0 };
    links.set(`${source}>${target}`, { ...l, count: l.count + 1, ms: l.ms + ms });
  };
  const keyOf = (s: Schemas["APMSpan"]) => `service:${names.indexOf(s.serviceName)}`;
  for (const s of spans) {
    const parent = spans.find((p) => p.spanId === s.parentSpanId);
    if (parent && parent.serviceName !== s.serviceName) link(keyOf(parent), keyOf(s), s.durationMs);
    if (s.db) link(keyOf(s), `database:${s.db.system}`, s.durationMs);
  }
  const into = (key: string) => {
    const calls = [...links.values()].filter((l) => l.target === key);
    return { calls: calls.reduce((n, l) => n + l.count, 0), waitMs: calls.reduce((n, l) => n + l.ms, 0) };
  };
  const failedIn = (name: string) => spans.some((s) => s.serviceName === name && !s.db && s.statusCode === "STATUS_CODE_ERROR");
  const slow = spans.find((s) => s.spanId === slowest);
  return {
    services: names.map((name, i) => ({ name, namespace: "shop", environment: "prod", ms: Math.round(own[i]), pct: Math.round((own[i] / sum) * 100), mostly: "" })),
    steps: spans.map((s) => ({
      id: s.spanId, callerId: "", depth: s.depth, kind: s.db ? "database" : s.spanKind === "SPAN_KIND_INTERNAL" ? "internal" : "service", service: names.indexOf(s.serviceName), target: s.db?.system ?? "", mark: s.db ? "DB" : "",
      text: s.operation, fullText: s.db?.statement ?? s.operation, offsetMs: s.offsetMs, durationMs: s.durationMs, calleeMs: null, failed: s.statusCode === "STATUS_CODE_ERROR", slowest: s.spanId === slowest, onSlowPath: has(s.spanId),
    })),
    runs, others: { steps: spans.filter((s) => !has(s.spanId)).length, ms: othersMs },
    path: {
      columns: names.length + (databases.length > 0 ? 1 : 0), links: [...links.values()],
      nodes: [
        ...names.map((name, i) => ({ key: `service:${i}`, kind: "service" as const, service: i, target: "", mark: "", column: i, failed: failedIn(name), slowest: !!slow && !slow.db && slow.serviceName === name, ...into(`service:${i}`) })),
        ...databases.map((system) => ({ key: `database:${system}`, kind: "database" as const, service: -1, target: system, mark: "DB", column: names.length, failed: spans.some((s) => s.db?.system === system && s.statusCode === "STATUS_CODE_ERROR"), slowest: slow?.db?.system === system, ...into(`database:${system}`) })),
      ],
    },
  };
}
