/** 不在 K8s 里的机器：正常的、有要看的、没有声音的、平时会关机的、登记了还没装的 */
import { isStoredStart, storedHardware } from "./long-history";
import type { Handlers, Schemas } from "../support/routes";
import { Failure } from "../support/routes";
import programs from "./generated/machine-programs.json";
import { machineCurves, machineGauges, nodes } from "./infra";
import { ago, DAY, HOUR, MINUTE, NOW } from "./time";

const GIB = 1024 ** 3;
export const MACHINE_TOKEN = "atlm_placeholder-not-a-real-token-000000000000";

export const machine = (name: string, over: Partial<Schemas["MachineView"]> = {}): Schemas["MachineView"] => ({
  id: `m-${name}`, name, os: "Ubuntu 24.04.1 LTS", cpuCores: 4, memoryBytes: 8 * GIB, cpuPct: 3.2, memoryPct: 28.4, diskPct: 61.3, scripts: { own: 4, failed: 0, late: 0 }, containers: null, docker: "missing", state: "ok", status: { tone: "ok", code: "ok" },
  lastSeenAt: ago(12), silentSince: null, model: "", lacks: { why: "", collect: [], measures: [] }, sometimesOff: false, collect: { logs: "warning", docker: true, files: [], apps: false, programs: true }, outdated: false, switching: false, oldInstall: false, officialPrograms: false, followsChanges: true, rerunCommand: "", program: { version: "dev-2b7c1d0", state: "current", why: "", canUpdate: false, update: null }, reads: [], createdAt: ago(9 * DAY), createdBy: "Admin", tokenIssuedAt: ago(9 * DAY), ...over,
});

const quiet = { cpuPct: null, memoryPct: null, scripts: null, docker: "waiting" } as const;
export const SILENT = "edge-02";
export const WITH_DOCKER = "shop-docker";
export const machines = [
  machine("backup-01"),
  machine("report-vm", { os: "Debian GNU/Linux 12 (bookworm)", cpuCores: 2, memoryBytes: 4 * GIB, cpuPct: 11.6, memoryPct: 91.2, diskPct: 38, scripts: { own: 5, failed: 1, late: 1 }, status: { tone: "warn", code: "memory_tight" }, tokenIssuedAt: ago(2 * DAY),
    collect: { logs: "all", docker: true, files: ["/var/log/backup/*.log", "/srv/report/run.log"], apps: false, programs: true },
    reads: [
      { what: "logs", path: "", state: "ok" }, { what: "docker", path: "", state: "missing" }, { what: "file", path: "/var/log/backup/*.log", state: "ok" },
      { what: "file", path: "/srv/report/run.log", state: "denied" },
    ] }),
  machine(WITH_DOCKER, { os: "Ubuntu 26.04 LTS", cpuPct: 22, memoryPct: 64, diskPct: 44, scripts: { own: 0, failed: 0, late: 0 }, containers: { running: 2, stopped: 2, alerting: 1 }, docker: "ok", collect: { logs: "warning", docker: true, files: [], apps: true, programs: true } }),
  machine(SILENT, { os: "Rocky Linux 9.4", ...quiet, diskPct: 72, outdated: true, state: "silent", lastSeenAt: ago(18 * MINUTE), silentSince: ago(18 * MINUTE) }),
  machine("dev-desktop", { os: "Ubuntu 26.04 LTS", ...quiet, diskPct: 31, state: "off", lastSeenAt: ago(9 * HOUR), silentSince: ago(9 * HOUR), sometimesOff: true }),
  machine("old-vm", { os: "", cpuCores: 0, memoryBytes: 0, ...quiet, diskPct: null, state: "waiting", lastSeenAt: null, createdAt: ago(27 * DAY), tokenIssuedAt: ago(27 * DAY) }),
];

export const machineList = (rows: Schemas["MachineView"][], over: Partial<Schemas["MachineList"]> = {}): Schemas["MachineList"] => ({
  machines: rows, silent: rows.filter((m) => m.state === "silent").length, intake: "ready", publicUrl: "", silentAfterSeconds: 300,
  updates: { carried: "dev-2b7c1d0", signed: true, builtAt: ago(2 * HOUR), auto: false, updatable: rows.filter((m) => m.program.canUpdate).length, running: 0, stoppedBy: [] }, ...over,
});


const script = (name: string, over: Partial<Schemas["MachineScript"]> = {}): Schemas["MachineScript"] => ({
  kind: "cron", name, user: "root", builtin: false, quiet: false, state: "ok", lastStartAt: ago(5 * HOUR), seconds: 728, exitCode: 0, usualSeconds: 720, everySeconds: DAY, judging: "on",
  expectedAt: ago(-19 * HOUR), failures: 0, runs: 30, ...over,
});
const timer = { kind: "timer", user: "", seconds: null, exitCode: null, usualSeconds: null } as const;
export const scripts = [
  script("db-backup"),
  script("nightly-report-with-a-rather-long-name", { state: "failed", seconds: 4, exitCode: 1, usualSeconds: 360, failures: 1 }),
  script("sync-orders", { user: "app", state: "late", lastStartAt: ago(160 * MINUTE), seconds: 31, usualSeconds: 30, everySeconds: HOUR, expectedAt: ago(100 * MINUTE) }),
  script("cleanup-tmp", { quiet: true, seconds: 2, usualSeconds: null, everySeconds: null, judging: "few_runs", expectedAt: null, runs: 2 }),
  script("tidy", { ...timer, state: "running", everySeconds: 6 * HOUR, judging: "first_weekend", expectedAt: null }),
  script("fwupd-refresh", { ...timer, builtin: true, state: "failed", judging: "builtin", expectedAt: null, failures: 3 }),
  script("logrotate", { ...timer, builtin: true, judging: "builtin", expectedAt: null }),
  script("man-db", { ...timer, builtin: true, judging: "builtin", expectedAt: null }),
];

const container = (name: string, over: Partial<Schemas["MachineContainer"]> = {}): Schemas["MachineContainer"] => ({
  name, image: "shop/web:2.4.1", project: "shop", state: "running", quiet: false, uptimeSeconds: 9 * DAY, stoppedAt: null, cpuPct: 3.1, memoryBytes: 182 * 1024 ** 2, restarts: 0, alerting: false, whyQuiet: "", ...over,
});
const halted = { state: "stopped", uptimeSeconds: null, cpuPct: null, memoryBytes: null } as const;
export const containers = [
  container("shop-worker-with-a-rather-long-name-1", { ...halted, image: "registry.example.com/shop/worker-with-a-long-name:2.4.1", stoppedAt: ago(11 * MINUTE), alerting: true }),
  container("shop-web-1"),
  container("redis", { image: "redis:7.4", project: "", cpuPct: 0.04, memoryBytes: 46 * 1024 ** 2, uptimeSeconds: 41 * DAY, quiet: true, restarts: 3 }),
  container("shop-migrate-1", { ...halted, stoppedAt: ago(9 * DAY), whyQuiet: "short" }),
];

const logEntry = (secondsAgo: number, over: Partial<Schemas["MachineLogEntry"]>): Schemas["MachineLogEntry"] => ({
  timestamp: ago(secondsAgo), severity: "ERROR", level: "error", source: "journal", origin: "nightly-report.service", identifier: "nightly-report", body: "cannot connect to db-replica:3306", ...over,
});
export const logEntries = [
  logEntry(40, {}),
  logEntry(41, { identifier: "systemd", body: "nightly-report.service: Failed with result 'exit-code'." }),
  logEntry(90, { source: "container", origin: "shop-worker-with-a-rather-long-name-1", identifier: undefined, stream: "stderr", body: 'level=error msg="payment provider timed out" order=10023 attempt=3' }),
  logEntry(200, { source: "file", origin: "/var/log/backup/2026-12-29.log", identifier: undefined, severity: "WARN", level: "warn", body: "3 files skipped, still open" }),
];

export const machineLogs = (over: Partial<Schemas["MachineLogPage"]> = {}): Schemas["MachineLogPage"] => ({
  logs: logEntries, total: 127, intervalMs: 120_000, window: { from: ago(HOUR), to: NOW }, nextOffset: 50, maxRows: 2000,
  points: Array.from({ length: 30 }, (_, i) => ({ timestamp: ago((29 - i) * 2 * MINUTE), error: i % 5, warn: i % 3, info: 0, other: 1 })),
  levels: { error: 60, warn: 30, info: 0, other: 37 },
  origins: [
    { source: "journal", origin: "nightly-report.service", count: 60, errors: 58 }, { source: "container", origin: "shop-worker-with-a-rather-long-name-1", count: 40, errors: 2 },
    { source: "file", origin: "/var/log/backup/2026-12-29.log", count: 27, errors: 0 },
  ],
  ...over,
});

/** 上面的应用：在来的、闲着的、名字很长的；丢了一些链路 */
export const machineApps: Schemas["MachineApps"] = {
  receiver: { httpPort: 4318, grpcPort: 4317, dockerAddress: "172.17.0.1" },
  services: [
    { name: "ledger", namespace: "_outside.shop", environment: "prod", traced: true, rps: 3.4, errorPct: 2.1, p95Ms: 84, lastSeenAt: ago(9), alsoOn: ["backup-01"] },
    { name: "stock-sync-with-a-rather-long-name-for-one-service", namespace: "_outside", environment: "", traced: false, rps: 0, errorPct: 0, p95Ms: 0, lastSeenAt: ago(3 * HOUR), alsoOn: [] },
  ],
  drops: [{ kind: "traces", items: 5120, bytes: 2_600_000, lastAt: ago(4 * MINUTE), bytesPerMinute: 5 * 1024 ** 2 }],
  spansPerMinute: 10_000,
};

export const machineDetail = (m: Schemas["MachineView"]): Schemas["MachineDetail"] => ({
  machine: m, clusterId: "demo", notes: [], apps: m.name === WITH_DOCKER ? machineApps : { receiver: null, services: [], drops: [], spansPerMinute: 10_000 },
  node: m.state === "ok" ? { ...nodes[0], nodeName: `machine/${m.name}`, nodeIP: "", role: "", pods: 0, finishedPods: 0, agentMemoryBytes: 62 * 1024 ** 2 } : null,
  gauges: m.state === "ok" ? machineGauges("vm") : null,
  hardware: m.name === "report-vm" ? { checks: 5, issues: [{ nodeName: m.name, part: "disk_await", status: "warn", value: 124, unit: "ms", device: "vda", probe: "", cpuTempC: null, aboveOthers: null }] } : { checks: m.state === "ok" ? 4 : 0, issues: [] },
  silences: m.state === "silent"
    ? [{ startedAt: m.silentSince!, endedAt: null, seconds: 18 * MINUTE }, { startedAt: ago(3 * DAY), endedAt: ago(3 * DAY - 23 * MINUTE), seconds: 23 * MINUTE }]
    : [],
  scripts: m.name === "report-vm" ? scripts : m.scripts?.own ? [scripts[0]] : [],
  containers: m.name === WITH_DOCKER ? containers : [],
  logDrop: m.name === "report-vm" ? { lines: 48210, bytes: 9_800_000, lastAt: ago(4 * MINUTE), bytesPerMinute: 1024 ** 2 } : null,
});

/** 谁在用：后端的代码算出来的 */
export const machinePrograms = programs as unknown as Record<"machine" | "node", Schemas["MachinePrograms"]>;

export const machinesData = {
  "GET /api/v2/node-metrics/{name}/programs": machinePrograms.node,
  "GET /api/v2/machines": machineList(machines),
  "GET /api/v2/machines/{id}": ({ params }) => {
    const found = machines.find((m) => m.id === params.id);
    return found ? machineDetail(found) : new Failure(404, { error: "not found", code: "not_found" });
  },
  "POST /api/v2/machines/{id}/logs/query": ({ body }) => machineLogs((body as Schemas["MachineLogQuery"]).offset ? { logs: logEntries.slice(0, 1), nextOffset: null, points: [], origins: [] } : {}),
  "GET /api/v2/machines/{id}/programs": machinePrograms.machine,
  "GET /api/v2/machines/{id}/history": ({ params, query }) => {
    const [nodeName, start] = [params.id.replace("m-", "machine/"), query.get("start")];
    if (isStoredStart(start)) return storedHardware(nodeName, start, "gap"); // 关过几天机
    return { nodeName, start: ago(HOUR), end: NOW, source: "live", nicDrops: [], data: machineCurves({ cpu: [12, 4], memory: [38, 1], disk: 61, diskIO: 90000, network: 150000 }) };
  },
} satisfies Handlers;
