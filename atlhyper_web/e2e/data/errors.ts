/** 错误：一种新引入的、一种旧问题、一种定位不到行的、一种调用方的 */
import type { Handlers, Schemas } from "../support/routes";
import { Failure } from "../support/routes";
import { ago, DAY, HOUR, MINUTE, NOW, rise } from "./time";

type Group = Schemas["ErrorGroupItem"];

export const NEW_ERROR = "e1a2b3c4d5e6f701";
export const OLD_ERROR = "e1a2b3c4d5e6f702";
export const UNLOCATED_ERROR = "e1a2b3c4d5e6f703";
export const CLIENT_ERROR = "e1a2b3c4d5e6f704";

const counts = (count: number) => rise(30, count / 90, count / 24, 10).map(Math.round);

const group = (fingerprint: string, type: string, operation: string, count: number, over: Partial<Group> = {}): Group => ({
  environment: "prod", related: [], fingerprint, service: "checkout", namespace: "shop", type, operation, operationHidden: false, method: "POST", call: false, class: "server", peer: "", peerHidden: false, statusCode: 500,
  sampleMessage: "context deadline exceeded while reading order history", count, series: counts(count), affectedRequests: { count, pct: 2.31 }, firstSeen: ago(41 * MINUTE), lastSeen: ago(MINUTE), state: "new", known: false, incidentId: "", ...over,
});

export const groups: Record<string, Group> = {
  [NEW_ERROR]: group(NEW_ERROR, "context.DeadlineExceeded", "POST /api/v1/orders/{orderId}/payments", 1043, { incidentId: "inc-1001" }),
  [OLD_ERROR]: group(OLD_ERROR, "io.grpc.StatusRuntimeException", "GET /api/v1/catalog/items/{itemId}", 168, { service: "catalog", firstSeen: ago(9 * DAY), state: "back", method: "GET", sampleMessage: "UNAVAILABLE: io exception" }),
  [UNLOCATED_ERROR]: group(UNLOCATED_ERROR, "", "GET inventory.example.com/v2/stock", 52, { call: true, peer: "inventory.example.com", state: "ongoing", firstSeen: ago(4 * DAY), method: "GET", statusCode: 503, sampleMessage: "" }),
  [CLIENT_ERROR]: group(CLIENT_ERROR, "ValidationError", "POST /api/v1/carts", 21, { service: "cart", class: "client", state: "ongoing", statusCode: 422, firstSeen: ago(8 * DAY), sampleMessage: "quantity must be positive" }),
};

const rules: Schemas["ErrorGroupRules"] = { freshHours: 24, quietHours: 24, risingFactor: 3, baselineDays: 7, risingApplies: true };
const states = (n: number, back: number, ongoing: number): Schemas["ErrorStateCounts"] => ({ new: n, back, rising: 0, ongoing, known: 0 });

const episode = (startedAgo: number, endedAgo: number | null, count: number): Schemas["ErrorEpisodeView"] => ({ startedAt: ago(startedAgo), endedAt: endedAgo === null ? "" : ago(endedAgo), count, incidentId: "" });

const pod = "checkout-7d9f8b6c5-x2k4j";
const message = "context deadline exceeded while reading order history";
const sample = (i: number, over: Partial<Schemas["ErrorSampleView"]> = {}): Schemas["ErrorSampleView"] => ({
  traceId: `0af7651916cd43dd8448eb211c80319${i}`, spanId: "b7ad6b7169203331", at: ago((i + 1) * 3 * MINUTE), durationMs: 1012.4, pod, message, statusCode: 500, rootService: "web", rootOperation: "POST /checkout", peer: "", errorSource: "span_event", ...over,
});

export const detailOf = (fingerprint: string): Schemas["ErrorGroupDetail"] => {
  const g = groups[fingerprint];
  const located = fingerprint !== UNLOCATED_ERROR;
  return {
    group: g, outside: null, splitInto: [], splitBy: "", quiet: false, regrouped: false, from: ago(HOUR), to: NOW, stepSeconds: 120, rules, kills: [],
    dimensions: [{ field: "pod", value: pod, count: Math.round(g.count * 0.92), pct: 92 }, { field: "pod", value: "checkout-7d9f8b6c5-m8t2c", count: Math.round(g.count * 0.08), pct: 8 }],
    dimensionsOnly: [{ field: "version", value: "3.5.6-abc1234" }, { field: "node", value: "node-2" }],
    stack: located
      ? {
          callPath: { inner: 1, listed: [{ frame: 1, libBefore: 0 }, { frame: 2, libBefore: 0 }, { frame: 4, libBefore: 1 }], restOwn: 1, restLib: 2 },
          frames: [
            { function: "database/sql.(*DB).QueryContext", file: "database/sql/sql.go", line: 1728, class: "lib" },
            { function: "github.com/example-org/checkout/internal/orders.(*Repository).ListOrderHistory", file: "internal/orders/history.go", line: 44, class: "own" },
            { function: "github.com/example-org/checkout/internal/payment.(*Service).Authorize", file: "internal/payment/service.go", line: 118, class: "own" },
            { function: "net/http.HandlerFunc.ServeHTTP", file: "net/http/server.go", line: 2220, class: "lib" },
            { function: "github.com/example-org/checkout/internal/api.(*Handler).PostPayment", file: "internal/api/payment.go", line: 61, class: "own" },
          ],
          libFrames: 2, truncated: false, source: "span_event",
        }
      : null,
    codeLocation: null, samples: [sample(1), sample(2), sample(3)],
    logs: [{ at: ago(3 * MINUTE), service: g.service, severity: "ERROR", level: "error", body: `payment failed: ${message}`, traceId: sample(1).traceId }],
    episodes: [episode(41 * MINUTE, null, g.count)], locks: { content: false, logs: false }, codeWindow: { from: ago(HOUR), to: NOW },
    concentration: { kind: "one_pod", pod, node: "node-2", pods: 1, pct: 92 },
    recurrence: { current: episode(41 * MINUTE, null, g.count), previous: null, earlier: 0, earlierAtLeast: false, seenBefore: Date.parse(g.firstSeen) < Date.parse(ago(HOUR)) },
    sampleCommon: { sameMessage: true, message: g.sampleMessage && message, sameRequest: true, rootService: "web", rootOperation: "POST /checkout" },
    incident: g.incidentId ? { id: g.incidentId, subjectType: "service", subjectName: "checkout", state: "incident", investigation: "done", confidencePct: 86, hasFix: true, causeKind: "root", causePct: 86 } : null,
  };
};

const revision = "0000000000000000000000000000000000000001";
const fileUrl = `https://github.com/example-org/checkout/blob/${revision}/internal/orders/history.go`;
const lastChange: Schemas["CodeCommitRef"] = { sha: revision, short: "0000000", title: "Read the order history when authorizing a payment", author: "alice", at: ago(5 * HOUR), url: `https://github.com/example-org/checkout/commit/${revision}`, frameIndex: 1 };

const located: Schemas["ErrorCodeView"] = {
  callPath: { inner: 1, listed: [{ frame: 1, libBefore: 0 }, { frame: 2, libBefore: 0 }, { frame: 4, libBefore: 1 }], restOwn: 1, restLib: 2 },
  headline: { kind: "introduced", unchangedSeconds: null, fix: "" },
  timeline: [
    { kind: "changed", at: ago(5 * HOUR), before: false, gapSeconds: 4 * HOUR },
    { kind: "live", at: ago(52 * MINUTE), before: false, gapSeconds: 11 * MINUTE },
    { kind: "first_seen", at: ago(41 * MINUTE), before: false, gapSeconds: null },
  ],
  releasesBeforeEpisode: [], source: { repo: "example-org/checkout", revision, short: "0000000", repoBasis: "image", revisionBasis: "image", sampleRevision: "pod", private: false },
  method: "stack", precision: "line", reasons: [],
  frames: detailFrames(),
  primary: { frameIndex: 1, repoPath: "internal/orders/history.go", line: 44, function: "github.com/example-org/checkout/internal/orders.(*Repository).ListOrderHistory", url: `${fileUrl}#L44` },
  candidates: [], treeTruncated: false, samplePod: pod, sampleAt: ago(3 * MINUTE),
  origin: { verdict: "introduced", reasons: [], lines: [{ frameIndex: 1, path: "internal/orders/history.go", from: 42, to: 46 }], lastChange, liveSince: { at: ago(52 * MINUTE), revision, basis: "history", historyFrom: ago(20 * DAY) }, firstSeen: { at: ago(41 * MINUTE), basis: "error_group" }, releasesBefore: [], gapSeconds: 11 * MINUTE },
};

function detailFrames(): Schemas["ErrorCodeFrame"][] {
  const own = (index: number, fn: string, file: string, line: number): Schemas["ErrorCodeFrame"] => ({ index, function: `github.com/example-org/checkout/${fn}`, file, line, class: "own", repoPath: file, match: "exact", candidates: [], url: `https://github.com/example-org/checkout/blob/${revision}/${file}#L${line}` });
  return [own(1, "internal/orders.(*Repository).ListOrderHistory", "internal/orders/history.go", 44), own(2, "internal/payment.(*Service).Authorize", "internal/payment/service.go", 118), own(4, "internal/api.(*Handler).PostPayment", "internal/api/payment.go", 61)];
}

export const codeViews: Record<string, Schemas["ErrorCodeView"]> = {
  [NEW_ERROR]: located,
  [OLD_ERROR]: {
    ...located,
    headline: { kind: "code_unchanged", unchangedSeconds: 90 * DAY, fix: "" },
    timeline: [{ kind: "changed", at: ago(90 * DAY), before: false, gapSeconds: null }],
    origin: { ...located.origin, verdict: "preexisting", reasons: ["code_unchanged_since_before_history"], lastChange: { ...lastChange, title: "Add the catalog client", at: ago(90 * DAY) }, liveSince: { at: ago(20 * DAY), revision, basis: "before_history", historyFrom: ago(20 * DAY) }, firstSeen: { at: ago(9 * DAY), basis: "error_group" }, gapSeconds: null },
  },
  [UNLOCATED_ERROR]: {
    ...located, callPath: { inner: 0, listed: [], restOwn: 0, restLib: 0 }, headline: { kind: "not_located", unchangedSeconds: null, fix: "record_exception" }, timeline: [], method: "none", precision: "none", reasons: ["no_stack"], frames: [], primary: null,
    origin: { ...located.origin, verdict: "unknown", reasons: ["no_stack"], lines: [], lastChange: null, liveSince: null, gapSeconds: null },
  },
};
codeViews[CLIENT_ERROR] = codeViews[OLD_ERROR];

const code = ["func (r *Repository) ListOrderHistory(ctx context.Context, id string) ([]Order, error) {", "\tctx, cancel := context.WithTimeout(ctx, time.Second)", "\tdefer cancel()", "\trows, err := r.db.QueryContext(ctx, `SELECT id, total, currency, created_at, updated_at FROM orders WHERE customer_id = $1 ORDER BY created_at DESC`, id)", "\tif err != nil {", '\t\treturn nil, fmt.Errorf("read order history: %w", err)', "\t}"];

const missing = () => new Failure(404, { error: "not found", code: "not_found" });

export const errorsData = {
  "GET /api/v2/errors": {
    window: { minutes: 60, from: ago(HOUR), to: NOW }, environments: [{ name: "prod", count: 4 }], clientRising: null,
    services: [{ namespace: "shop", name: "checkout", count: 1095, distinguishBy: "", selected: false, anyNamespace: false }, { namespace: "shop", name: "catalog", count: 168, distinguishBy: "", selected: false, anyNamespace: false }, { namespace: "shop", name: "cart", count: 21, distinguishBy: "", selected: false, anyNamespace: false }],
    from: ago(HOUR), to: NOW, stepSeconds: 120, rules,
    summary: { kinds: 4, occurrences: 1284, errorRequestPct: 1.92, topService: "checkout", topServiceCount: 1043, topServicePct: 81.2, byState: states(1, 1, 2), byClass: { server: { kinds: 3, occurrences: 1263, byState: states(1, 1, 1) }, client: { kinds: 1, occurrences: 21, byState: states(0, 0, 1) } } },
    perStep: { fresh: counts(1043), old: counts(241) }, items: Object.values(groups), truncated: false, contentHidden: false,
  },
  "GET /api/v2/errors/{fingerprint}": ({ params }) => (groups[params.fingerprint] ? detailOf(params.fingerprint) : missing()),
  "GET /api/v2/errors/{fingerprint}/code": ({ params }) => codeViews[params.fingerprint] ?? missing(),
  "GET /api/v2/code/snippet": { repo: "example-org/checkout", revision, path: "internal/orders/history.go", startLine: 41, highlight: 44, lines: code, totalLines: 96, url: `${fileUrl}#L44`, redacted: false, withheld: "" },
} satisfies Handlers;
