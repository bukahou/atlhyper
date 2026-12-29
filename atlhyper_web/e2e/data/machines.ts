/** 不在 K8s 里的机器：正常的、有要看的、没有声音的、平时会关机的、登记了还没装的 */
import type { Handlers, Schemas } from "../support/routes";
import { Failure } from "../support/routes";
import { nodes } from "./infra";
import { ago, DAY, HOUR, MINUTE, NOW, wave } from "./time";

const GIB = 1024 ** 3;
export const MACHINE_TOKEN = "atlm_placeholder-not-a-real-token-000000000000";

export const machine = (name: string, over: Partial<Schemas["MachineView"]> = {}): Schemas["MachineView"] => ({
  id: `m-${name}`, name, os: "Ubuntu 24.04.1 LTS", cpuCores: 4, memoryBytes: 8 * GIB, cpuPct: 3.2, memoryPct: 28.4, diskPct: 61.3, scripts: { own: 4, failed: 0, late: 0 }, state: "ok", status: { tone: "ok", code: "ok" },
  lastSeenAt: ago(12), silentSince: null, sometimesOff: false, collect: { logs: "warning", docker: true, files: [] }, outdated: false, reads: [], createdAt: ago(9 * DAY), createdBy: "Admin", tokenIssuedAt: ago(9 * DAY), ...over,
});

const quiet = { cpuPct: null, memoryPct: null, scripts: null } as const;
export const SILENT = "edge-02";
export const machines = [
  machine("backup-01"),
  machine("report-vm", { os: "Debian GNU/Linux 12 (bookworm)", cpuCores: 2, memoryBytes: 4 * GIB, cpuPct: 11.6, memoryPct: 91.2, diskPct: 38, scripts: { own: 5, failed: 1, late: 1 }, status: { tone: "warn", code: "memory_tight" }, tokenIssuedAt: ago(2 * DAY),
    collect: { logs: "all", docker: true, files: ["/var/log/backup/*.log", "/srv/report/run.log"] },
    reads: [
      { what: "logs", path: "", state: "ok" }, { what: "docker", path: "", state: "missing" }, { what: "file", path: "/var/log/backup/*.log", state: "ok" },
      { what: "file", path: "/srv/report/run.log", state: "denied" },
    ] }),
  machine(SILENT, { os: "Rocky Linux 9.4", ...quiet, diskPct: 72, outdated: true, state: "silent", lastSeenAt: ago(18 * MINUTE), silentSince: ago(18 * MINUTE) }),
  machine("dev-desktop", { os: "Ubuntu 26.04 LTS", ...quiet, diskPct: 31, state: "off", lastSeenAt: ago(9 * HOUR), silentSince: ago(9 * HOUR), sometimesOff: true }),
  machine("old-vm", { os: "", cpuCores: 0, memoryBytes: 0, ...quiet, diskPct: null, state: "waiting", lastSeenAt: null, createdAt: ago(27 * DAY), tokenIssuedAt: ago(27 * DAY) }),
];

export const machineList = (rows: Schemas["MachineView"][], over: Partial<Schemas["MachineList"]> = {}): Schemas["MachineList"] => ({
  machines: rows, silent: rows.filter((m) => m.state === "silent").length, intake: "ready", publicUrl: "", silentAfterSeconds: 300, ...over,
});

const curve = (base: number, swing: number) => wave(60, base, swing).map((value, i) => ({ timestamp: ago((59 - i) * MINUTE), value }));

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

export const machineDetail = (m: Schemas["MachineView"]): Schemas["MachineDetail"] => ({
  machine: m, clusterId: "demo",
  node: m.state === "ok" ? { ...nodes[0], nodeName: `machine/${m.name}`, nodeIP: "", role: "", pods: 0, finishedPods: 0 } : null,
  hardware: m.name === "report-vm" ? { checks: 5, issues: [{ nodeName: m.name, part: "disk_await", status: "warn", value: 124, unit: "ms", device: "vda", aboveOthers: null }] } : { checks: m.state === "ok" ? 4 : 0, issues: [] },
  silences: m.state === "silent"
    ? [{ startedAt: m.silentSince!, endedAt: null, seconds: 18 * MINUTE }, { startedAt: ago(3 * DAY), endedAt: ago(3 * DAY - 23 * MINUTE), seconds: 23 * MINUTE }]
    : [],
  scripts: m.name === "report-vm" ? scripts : m.scripts ? [scripts[0]] : [],
});

export const machinesData = {
  "GET /api/v2/machines": machineList(machines),
  "GET /api/v2/machines/{id}": ({ params }) => {
    const found = machines.find((m) => m.id === params.id);
    return found ? machineDetail(found) : new Failure(404, { error: "not found", code: "not_found" });
  },
  "GET /api/v2/machines/{id}/history": ({ params }) => ({
    nodeName: params.id.replace("m-", "machine/"), start: ago(HOUR), end: NOW, nicDrops: [],
    data: { cpu: curve(12, 4), memory: curve(38, 1), memPressure: curve(0.2, 0.1), diskIO: curve(90000, 40000), network: curve(150000, 60000), temp: curve(47, 2), disk: curve(61, 0.2) },
  }),
} satisfies Handlers;
