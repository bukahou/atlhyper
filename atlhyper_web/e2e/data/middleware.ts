/** 中间件：有事的、都好的、占满了却不算事的、要账号的、要密码的，与两处只从链路里看得到的 */
import type { Handlers, Schemas } from "../support/routes";
import { ago, DAY, HOUR, MINUTE, NOW, timeline, wave } from "./time";

type System = Schemas["MiddlewareSystem"];
type Instance = Schemas["MiddlewareInstance"];

const [MIB, GIB, TIB] = [1024 ** 2, 1024 ** 3, 1024 ** 4];
export const CACHE = "redis/shop/cache";
export const TIDB = "tidb/data/main";
export const ORDERS = "postgresql/data/orders-db";
export const LOCKED = "redis/batch/queue";
export const OUTSIDE = "traces/mysql/3f2a90c1";
const AMBIGUOUS = "traces/redis/9c1b77e0";
export const ADDRESS = "db.example.com:4000";

export const ordersRef: Schemas["MiddlewareRef"] = { id: ORDERS, kind: "postgresql", kindLabel: "PostgreSQL", namespace: "data", name: "orders-db" };

const usage = (used: number, limit: number | null): Schemas["MiddlewareUsage"] => ({ used, limit, pct: limit === null ? null : Math.round((used / limit) * 1000) / 10 });
const instance = (pod: string, role: string, over: Partial<Instance> = {}): Instance => ({
  pod, role, version: "", status: { tone: "ok", code: "ok" }, lastSeenAt: ago(30), startedAt: ago(9 * DAY), memory: null, connections: null, disk: null, redis: null, queries: null, database: null, replication: null, ...over,
});
const redis = (primary: boolean | null, over: Partial<NonNullable<Instance["redis"]>> = {}): NonNullable<Instance["redis"]> => ({ primary, evictionPolicy: "noeviction", evicts: false, commandsPerSecond: 840, hitPct: 91.2, evictedPerMinute: 0, rejectedConnections: 0, ...over });
const user = (service: string, perSecond: number, over: Partial<Schemas["MiddlewareUser"]> = {}): Schemas["MiddlewareUser"] => ({ namespace: "shop", service, environment: "prod", perSecond, errorPct: 0, avgMs: 1.4, p95Ms: 4, databases: [], addresses: [], ...over });
const gauge = (key: Schemas["MiddlewareGauge"]["key"], pod: string, u: Schemas["MiddlewareUsage"], over: Partial<Schemas["MiddlewareGauge"]> = {}): Schemas["MiddlewareGauge"] => ({ key, pod, value: u.used, limit: u.limit, fill: u.pct, tone: "ok", note: "", ...over });
const hit = (pod: string, pct: number) => gauge("hitPct", pod, { used: pct, limit: null, pct });
const finding = (code: Schemas["MiddlewareFinding"]["code"], tone: "warn" | "crit", pod: string, over: Partial<Schemas["MiddlewareFinding"]> = {}): Schemas["MiddlewareFinding"] => ({ code, tone, pod, value: null, limit: null, pct: null, seconds: null, ...over });

const system = (id: string, kindLabel: string, over: Partial<System> = {}): System => {
  const [kind, namespace, name] = id.split("/");
  const gauges = over.gauges ?? [];
  return {
    id, kind, kindLabel, mark: kind === "redis" ? "Rd" : "DB", namespace, name, version: "", status: { tone: "ok", code: "ok" }, findings: [], users: [], usersKnown: true, load: null, tracesOnly: null,
    roles: [], primaries: [], lastSeenAt: ago(30), instances: [], storage: null, gauges, main: gauges[0] ?? null, incidents: [], access: null, ...over,
  };
};
const traced = (id: string, kind: string, kindLabel: string, why: Schemas["MiddlewareTracesOnly"]["why"], over: Partial<System> & { address?: string; candidates?: Schemas["MiddlewareRef"][] } = {}): System => {
  const { address = "", candidates = [], ...rest } = over;
  return system(id, kindLabel, { kind, namespace: "", name: "", mark: kind === "redis" ? "Rd" : "DB", status: { tone: "unknown", code: "only_in_traces" }, lastSeenAt: null, tracesOnly: { why, address, candidates }, ...rest });
};

const cacheMemory = usage(1.7 * GIB, 2 * GIB);
export const cache = system(CACHE, "Redis", {
  version: "7.2.4", status: { tone: "crit", code: "link_down" },
  findings: [finding("link_down", "crit", "cache-2"), finding("memory_full", "warn", "cache-0", { value: cacheMemory.used, limit: cacheMemory.limit, pct: cacheMemory.pct })],
  users: [user("checkout", 612, { errorPct: 1.8, databases: ["0"], addresses: ["cache-0.cache.shop:6379"], p95Ms: 12 }), user("cart", 180, { databases: ["1"], addresses: ["cache.shop:6379"] }), user("recommendation-engine-worker", 48.2), user("web", 0.02)],
  load: { perSecond: 840.2, errorPct: 1.3, slowestP95Ms: 12 },
  roles: [{ role: "redis", total: 3, ok: 1 }, { role: "sentinel", total: 3, ok: 3 }], primaries: ["cache-0"],
  instances: [
    instance("cache-0", "redis", { status: { tone: "warn", code: "memory_full" }, memory: cacheMemory, connections: usage(214, 10000), redis: redis(true) }),
    instance("cache-1", "redis", { memory: usage(1.69 * GIB, 2 * GIB), connections: usage(6, 10000), redis: redis(false, { commandsPerSecond: 620, hitPct: null }), replication: { linkUp: true, lagBytes: 60, silentSeconds: 1 } }),
    instance("cache-2", "redis", { status: { tone: "crit", code: "link_down" }, memory: usage(1.2 * GIB, 2 * GIB), connections: usage(3, 10000), redis: redis(false, { commandsPerSecond: 1.5, hitPct: null }), replication: { linkUp: false, lagBytes: null, silentSeconds: null } }),
    ...[0, 1, 2].map((i) => instance(`cache-sentinel-${i}`, "sentinel")),
  ],
  gauges: [gauge("memory", "cache-0", cacheMemory, { tone: "warn", note: "refuses" }), gauge("connections", "cache-0", usage(214, 10000)), hit("cache-0", 91.2)],
  incidents: [{ id: "inc-2001", problem: "link_down", startedAt: ago(18 * MINUTE), resolvedAt: null }, { id: "inc-1980", problem: "memory_full", startedAt: ago(3 * DAY), resolvedAt: ago(3 * DAY - 2 * HOUR) }],
});

const space = usage(1.1 * TIB, 3 * TIB);
export const tidb = system(TIDB, "TiDB", {
  version: "v8.5.3", users: [user("catalog", 42, { avgMs: 6, p95Ms: 38, databases: ["shop"], addresses: ["main-tidb.data:4000"] })], load: { perSecond: 42, errorPct: 0, slowestP95Ms: 38 },
  roles: [{ role: "tidb", total: 2, ok: 2 }, { role: "pd", total: 3, ok: 3 }, { role: "tikv", total: 3, ok: 3 }],
  instances: [
    instance("main-tidb-0", "tidb", { memory: usage(820 * MIB, null), connections: usage(38, null), queries: { perSecond: 31, failedPct: 0.4, avgMs: 4.2, errors: [{ class: "planner", count: 3 }, { class: "schema", count: 1 }] } }),
    instance("main-tidb-1", "tidb", { memory: usage(790 * MIB, null), connections: usage(22, null), queries: { perSecond: 11, failedPct: 0, avgMs: 3.9, errors: [] } }),
    ...[0, 1, 2].map((i) => instance(`main-pd-${i}`, "pd", { memory: usage((120 + i) * MIB, null) })),
    ...[0, 1, 2].map((i) => instance(`main-tikv-${i}`, "tikv", { memory: usage((2.1 + i / 10) * GIB, null), disk: { capacityBytes: TIB, availableBytes: 0.6 * TIB, ownBytes: 0.35 * TIB, pct: 40 + i } })),
  ],
  storage: { space, storesUp: 3, storesDown: 0, storesDisconnected: 0, storesUnhealthy: 0, storesLowSpace: 0, regionsMissingPeer: 0, regionsDownPeer: 0 },
  gauges: [gauge("storage", "", space), gauge("connections", "main-tidb-0", usage(38, null))],
});

const full = usage(510 * MIB, 512 * MIB);
export const evicting = system("redis/shop/session-store-with-a-rather-long-name", "Redis", {
  version: "8.0.1", roles: [{ role: "redis", total: 1, ok: 1 }], primaries: ["session-store-with-a-rather-long-name-0"],
  instances: [instance("session-store-with-a-rather-long-name-0", "redis", { memory: full, connections: usage(80, 10000), redis: redis(true, { evictionPolicy: "allkeys-lru", evicts: true, evictedPerMinute: 14 }) })],
  gauges: [gauge("memory", "session-store-with-a-rather-long-name-0", full, { note: "evicts_full" }), gauge("connections", "session-store-with-a-rather-long-name-0", usage(80, 10000)), hit("session-store-with-a-rather-long-name-0", 72.4)],
});

const database = (primary: boolean, over: Partial<NonNullable<Instance["database"]>> = {}): NonNullable<Instance["database"]> => ({ primary, sizeBytes: null, commitsPerSecond: null, rollbacksPerSecond: null, hitPct: null, deadlocks: null, queriesPerSecond: null, slowPerMinute: null, buffer: null, ...over });
const pool = usage(127 * MIB, 128 * MIB);
/** 给了账号、有数的 MySQL：从的落后很久 */
export const stock = system("mysql/data/stock-db", "MySQL", {
  version: "8.4.1", status: { tone: "warn", code: "behind" }, findings: [finding("behind", "warn", "stock-db-1", { seconds: 412 })], roles: [{ role: "mysql", total: 2, ok: 1 }], primaries: ["stock-db-0"],
  instances: [
    instance("stock-db-0", "mysql", { connections: usage(41, 151), database: database(true, { queriesPerSecond: 230, slowPerMinute: 1.5, buffer: pool }) }),
    instance("stock-db-1", "mysql", { status: { tone: "warn", code: "behind" }, connections: usage(4, 151), database: database(false, { queriesPerSecond: 12, slowPerMinute: 0, buffer: pool }), replication: { linkUp: true, lagBytes: null, silentSeconds: null, lagSeconds: 412 } }),
  ],
  gauges: [gauge("connections", "stock-db-0", usage(41, 151)), gauge("buffer", "stock-db-0", pool, { note: "cache" })],
});
/** 给了账号、有数的 PostgreSQL */
export const ledger = system("postgresql/data/ledger-db", "PostgreSQL", {
  version: "17.2", roles: [{ role: "postgresql", total: 1, ok: 1 }], primaries: ["ledger-db-0"],
  instances: [instance("ledger-db-0", "postgresql", { connections: usage(23, 100), database: database(true, { sizeBytes: 3.4 * GIB, commitsPerSecond: 96, rollbacksPerSecond: 0.3, hitPct: 99.2, deadlocks: 1 }) })],
  gauges: [gauge("connections", "ledger-db-0", usage(23, 100)), gauge("size", "ledger-db-0", usage(3.4 * GIB, null)), hit("ledger-db-0", 99.2)],
});

const steps = (key: string, create: string): NonNullable<System["access"]>["steps"] => [
  { code: "create", text: create },
  { code: "put", text: `kubectl create secret generic atlhyper-middleware -n atlhyper \\\n  --from-literal='${key}.username=atlhyper' \\\n  --from-literal='${key}.password=CHANGE_ME' \\\n  --dry-run=client -o yaml | kubectl apply --server-side --field-manager=${key} -f -` },
  { code: "restart", text: "kubectl rollout restart statefulset/atlhyper-station -n atlhyper" },
];
const access = (key: string, create: string): NonNullable<System["access"]> => ({ mounted: true, keys: [{ key, problem: "" }], placeholder: "CHANGE_ME", encrypted: `--from-literal='${key}.tls=true'`, steps: steps(key, create) });
export const ORDERS_KEY = "postgresql.data.orders-db";

const without = (code: Schemas["MiddlewareStatus"]["code"], pod: string, role: string): Partial<System> => ({ status: { tone: "unknown", code }, lastSeenAt: null, roles: [{ role, total: 1, ok: 0 }], instances: [instance(pod, role, { status: { tone: "unknown", code }, lastSeenAt: null, startedAt: null })] });
export const orders = system(ORDERS, "PostgreSQL", { ...without("needs_account", "orders-db-0", "postgresql"), version: "17.2", access: access(ORDERS_KEY, "CREATE USER atlhyper WITH PASSWORD 'CHANGE_ME';\nGRANT pg_monitor TO atlhyper;"), users: [user("checkout", 96, { avgMs: 14, p95Ms: 980, databases: ["orders"], addresses: ["orders-db.data:5432"] })], load: { perSecond: 96, errorPct: 0, slowestP95Ms: 980 } });
export const locked = system(LOCKED, "Redis", { ...without("needs_password", "queue-0", "redis"), access: access("redis.batch.queue", "ACL SETUSER atlhyper on '>CHANGE_ME' resetkeys resetchannels -@all +info") });
export const outside = traced(OUTSIDE, "mysql", "MySQL", "outside", { address: ADDRESS, users: [user("catalog", 3.1, { avgMs: 21, p95Ms: 64, databases: ["legacy"], addresses: [ADDRESS] })], load: { perSecond: 3.1, errorPct: 0, slowestP95Ms: 64 } });
const ambiguous = traced(AMBIGUOUS, "redis", "Redis", "ambiguous", { address: "203.0.113.7:6379", candidates: [{ id: CACHE, kind: "redis", kindLabel: "Redis", namespace: "shop", name: "cache" }, { id: LOCKED, kind: "redis", kindLabel: "Redis", namespace: "batch", name: "queue" }], users: [user("web", 0.4)], load: { perSecond: 0.4, errorPct: 0, slowestP95Ms: 4 } });

type Phrase = Schemas["InsightPhrase"];
const phrase = (code: Phrase["code"], params: Phrase["params"] = {}): Phrase => ({ code, params });
export const middlewareList = (systems: System[], over: Partial<Schemas["MiddlewareList"]> & { say?: [Schemas["Insight"]["tone"], Phrase, ...Phrase[]] } = {}): Schemas["MiddlewareList"] => {
  const { say, ...rest } = over;
  const [tone, headline, ...detail] = say ?? (["ok", phrase("middleware.fine", { count: systems.length })] as const);
  return { state: systems.length > 0 ? "ok" : "none", insight: { scope: "middleware", tone, headline, detail, actions: [] }, checkedAt: ago(20), systems, troubled: systems.filter((s) => s.findings.length > 0).length, addressHidden: false, unmatchedKeys: [], unrecognizedKeys: 0, ...rest };
};
export const saying = phrase;

const everything = middlewareList([cache, evicting, tidb, orders, locked, outside, ambiguous]);
export const troubledList: Schemas["MiddlewareList"] = {
  ...everything,
  insight: {
    scope: "middleware", tone: "crit", headline: phrase("middleware.trouble", { system: "Redis shop/cache", middlewareStatus: "link_down" }), detail: [phrase("middleware.unread", { count: 2 }), phrase("middleware.more_traces", { count: 2 })],
    actions: [{ code: "view_middleware", target: { kind: "middleware", ref: CACHE } }],
  },
};
/** 没有 traces.read 的人拿到的：地址去掉了 */
export const withoutAddresses = (list: Schemas["MiddlewareList"]): Schemas["MiddlewareList"] => ({
  ...list, addressHidden: true,
  systems: list.systems.map((s) => ({ ...s, users: s.users.map((u) => ({ ...u, addresses: [] })), tracesOnly: s.tracesOnly && { ...s.tracesOnly, address: "" } })),
});

type Curve = Schemas["MiddlewareHistory"]["curves"][number];
const curve = (pod: string, role: string, key: string, base: number, swing: number, quiet = false): Curve => {
  const values = wave(60, base, swing);
  return { pod, role, key, quiet, points: timeline(60, MINUTE, (i) => Math.max(values[i], 0)).map((p) => ({ timestamp: p.at, value: p.value })) };
};
const curvesOf: Record<string, Curve[]> = {
  [CACHE]: [
    ...["cache-0", "cache-1", "cache-2"].flatMap((pod, i) => [curve(pod, "redis", "memory", (1.66 - i * 0.2) * GIB, 0.05 * GIB), curve(pod, "redis", "connections", 214 / (1 + i * 20), 4), curve(pod, "redis", "commands", 840 / (1 + i), 60), curve(pod, "redis", "evicted", 0, 0, true)]),
    curve("cache-0", "redis", "hitPct", 91, 2),
  ],
  [stock.id]: ["stock-db-0", "stock-db-1"].flatMap((pod, i) => [curve(pod, "mysql", "connections", 41 - i * 37, 2), curve(pod, "mysql", "queries", 230 - i * 218, 9), curve(pod, "mysql", "buffer", 127 * MIB, 0)]),
  [ledger.id]: [curve("ledger-db-0", "postgresql", "connections", 23, 3), curve("ledger-db-0", "postgresql", "commits", 96, 8), curve("ledger-db-0", "postgresql", "hitPct", 99, 0.5), curve("ledger-db-0", "postgresql", "size", 3.4 * GIB, 0.01 * GIB)],
  [TIDB]: [
    curve("", "", "storage", 1.1 * TIB, 0.001 * TIB),
    ...["main-tidb-0", "main-tidb-1"].flatMap((pod, i) => [curve(pod, "tidb", "memory", (820 - i * 30) * MIB, 20 * MIB), curve(pod, "tidb", "connections", 38 - i * 16, 3), curve(pod, "tidb", "queries", 31 - i * 20, 4), curve(pod, "tidb", "avgMs", 4.2, 0.6), curve(pod, "tidb", "failedPct", 0.4 - i * 0.4, 0)]),
    ...[0, 1, 2].map((i) => curve(`main-tikv-${i}`, "tikv", "memory", (2.1 + i / 10) * GIB, 0.05 * GIB)),
  ],
};

export const middlewareData: Handlers = {
  "GET /api/v2/observe/middleware": troubledList,
  "GET /api/v2/observe/middleware/history": ({ query: q }) => ({ id: q.get("id") ?? "", start: ago(HOUR), end: NOW, curves: curvesOf[q.get("id") ?? ""] ?? [] }),
};
