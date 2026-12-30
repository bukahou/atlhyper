/** AI 应用、提问 */
import type { Handlers, Schemas } from "../support/routes";
import { conversations } from "./session";
import { ago, DAY, HOUR, MINUTE, NOW } from "./time";

export const AI_CALL = { traceId: "0af7651916cd43dd8448eb211c80aa01", spanId: "00f067aa0ba902b7", service: "assistant" };

const purpose = (agent: string): Schemas["GenAIUse"] => ({ service: "assistant", namespace: "shop", environment: "prod", agent, entry: "", key: agent });
const tokens = (input: number, output: number): Schemas["GenAITokenSum"] => ({ total: input + output, input, cacheRead: Math.round(input * 0.6), cacheCreation: 0, output, reasoning: 0 });
const chat = purpose("order-assistant");
const digest = purpose("weekly-digest");

const step = (spanId: string, depth: number, kind: Schemas["GenAIStepKind"], name: string, round: number, startPct: number, widthPct: number, durationMs: number, over: Partial<Schemas["GenAIStep"]> = {}): Schemas["GenAIStep"] => ({
  firstTokenMs: kind === "chat" ? 620 : null, spanId, depth, kind, name, round, startPct, widthPct, durationMs, model: kind === "chat" ? "example-model" : "", tokens: kind === "chat" ? tokens(18200, 410) : null, finishReason: kind === "chat" ? "tool_calls" : "", failed: false, reason: "", errorType: "", returned: true, ...over,
});

const tool = (name: string, over: Partial<Schemas["GenAIToolItem"]> = {}): Schemas["GenAIToolItem"] => ({
  name, service: "assistant", namespace: "shop", environment: "prod", kind: "other", mcp: false, calls: 0, errors: [], errorCount: 0, p50Ms: null, p95Ms: null, avgResultChars: null, uses: [], perInvestigation: null, investigations: 210, usedIn: 0, ...over,
});

const steps = [step("c1", 1, "chat", "chat example-model", 1, 0, 28, 5200), step("t1", 1, "tool", "find_orders", 1, 28, 20, 3700), step("c2", 1, "chat", "chat example-model", 2, 48, 52, 9600, { finishReason: "stop" })];

const message = (id: number, role: "user" | "assistant", content: string, over: Partial<Schemas["AIChatMessage"]> = {}): Schemas["AIChatMessage"] => ({ id, conversationId: conversations[0].id, role, content, createdAt: ago((10 - id) * MINUTE), ...over });

export const aiData = {
  "GET /api/v2/genai/uses": {
    services: [{ name: "assistant", namespace: "shop", environment: "prod", calls: 214, distinguishBy: "", selected: false }], models: [{ name: "example-model", namespace: "", environment: "", calls: 210, distinguishBy: "", selected: false }, { name: "example-model-mini", namespace: "", environment: "", calls: 4, distinguishBy: "", selected: false }],
    insight: { scope: "ai_apps", tone: "warn", headline: { code: "aiapps.errors", params: { calls: 214, count: 3, reasonCode: "rate_limited" } }, detail: [], actions: [] },
    from: ago(HOUR), to: NOW, bucketSeconds: 300, summary: { calls: 214, services: 1, uses: 2, tokens: tokens(4000000, 120000), errors: 3, p50Ms: 6800, p95Ms: 21400, heaviest: { use: chat, tokens: 98000, traceId: AI_CALL.traceId, spanId: AI_CALL.spanId } },
    buckets: Array.from({ length: 12 }, (_, i) => ({ at: ago((12 - i) * 5 * MINUTE), cacheRead: 80000 + (i % 5) * 9000, inputNew: 42000 + (i % 7) * 3000, output: 4100, calls: 16 + (i % 4), failed: i === 8 ? 3 : 0, p95Ms: 9000 + (i % 5) * 3100 })),
    daily: { tz: "Asia/Tokyo", days: Array.from({ length: 7 }, (_, i) => ago((6 - i) * DAY).slice(0, 10)), series: [{ use: chat, tokens: [31, 28, 40, 38, 29, 35, 41].map((n) => n * 100000) }, { use: digest, tokens: [0, 0, 0, 900000, 0, 0, 0] }] },
    items: [
      { use: chat, models: ["example-model"], calls: 210, callsSeries: Array.from({ length: 30 }, (_, i) => 5 + (i % 4)), roundsAvg: 2.4, tokensPerCall: 19200, p95Ms: 21400, errorPct: 1.4, toolReturned: 402, toolErrors: 6, reasons: [{ code: "rate_limited", count: 3 }], last: AI_CALL },
      { use: digest, models: ["example-model"], calls: 4, callsSeries: Array.from({ length: 30 }, (_, i) => (i % 9 === 0 ? 1 : 0)), roundsAvg: 1, tokensPerCall: 41000, p95Ms: 38000, errorPct: 0, toolReturned: 0, toolErrors: 0, reasons: [], last: AI_CALL },
    ],
    tools: {
      traces: "ok", mcpCounted: true, mcpUnavailable: false, reusedConclusions: { count: 2, tokens: 268000 },
      items: [
        tool("find_orders", { calls: 402, errors: [{ code: "timeout", count: 4, returned: false }, { code: "invalid_params", count: 2, returned: true }], errorCount: 6, p50Ms: 820, p95Ms: 3700, avgResultChars: 12840, uses: [{ use: chat, calls: 402 }], perInvestigation: 1.9, usedIn: 188 }),
      ],
      unused: [tool("query_recommendation_engine_history", { kind: "current", mcp: true }), tool("draw_figure", { kind: "current" })],
    },
    errorReasons: [{ code: "rate_limited", count: 3 }], truncated: false, instrumented: true, reason: "",
  },
  "GET /api/v2/genai/calls": {
    truncated: false,
    items: Array.from({ length: 8 }, (_, i) => ({ ...AI_CALL, spanId: i === 0 ? AI_CALL.spanId : `00f067aa0ba9020${i}`, service: undefined, use: chat, startedAt: ago((i + 1) * 3 * MINUTE), durationMs: 18500 + i * 900, rounds: 2, tools: 1, tokens: tokens(18200, 820), models: ["example-model"], failed: i === 3, reason: i === 3 ? "rate_limited" : "" })).map(({ service: _service, ...item }) => item),
  },
  "GET /api/v2/genai/calls/{traceId}/{spanId}": {
    incidentId: "", traceId: AI_CALL.traceId, spanId: AI_CALL.spanId, use: chat, startedAt: ago(3 * MINUTE), durationMs: 18500, waitingModelMs: 14800, rounds: 2, tools: 1, tokens: tokens(36400, 820), models: ["example-model"], failed: false, reason: "", toolReturned: 1, toolErrors: 0, steps,
    perRound: [{ round: 1, tokens: 18200, cacheRead: 9000 }, { round: 2, tokens: 18200, cacheRead: 15200 }], longestRound: steps[2], usual: { roundsVs: "same", roundsDiff: 0, rounds: 2.4, tokens: 19200, durationMs: 21400, basis: 210 }, contentCaptured: false, stepsTruncated: false,
  },
  "GET /api/v2/ai/conversations/{id}/messages": [
    message(1, "user", "Why did checkout get slow in the last 24 hours?"),
    message(2, "assistant", "Checkout slowed down after release **3.5.6**.\n\n1. P95 rose from 230 ms to 1.2 s.\n2. 71% of the time is spent in `SELECT orders`.\n\n| Window | P95 |\n| --- | --- |\n| Before | 230 ms |\n| After | 1.2 s |", { toolCalls: [{ id: "tool-1", name: "query_service", params: '{"service":"checkout"}', target: "shop/checkout" }], end: "answered" }),
  ],
} satisfies Handlers;
