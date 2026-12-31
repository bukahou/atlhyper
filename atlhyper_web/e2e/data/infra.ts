/** 基础设施：节点、容量、K8s 资源 */
import { isStoredStart, storedHardware } from "./long-history";
import gauges from "./generated/machine-gauges.json";
import rows from "./generated/machine-rows.json";
import volumes from "./generated/machine-volumes.json";
import type { Handlers, Schemas } from "../support/routes";
import { Failure } from "../support/routes";
import { image } from "./changes";
import { event } from "./services";
import { ago, DAY, HOUR, MINUTE, NOW, wave } from "./time";

const GIB = 1024 ** 3;
const collection: Schemas["K8sListCollection"] = { state: "collected", lastSuccessAt: ago(10), reason: null };
const levels: Schemas["NodeLevels"] = {
  conntrack: "good", cpu: "good", cpuLoad: "good", disks: [{ inode: "good", ioUtil: "good", usage: "good" }], entropy: "good", fileFd: "good", iowait: "good", memory: "good", oomKill: "good", procsBlocked: "good",
  psi: { cpuSome: "good", ioFull: "good", ioSome: "good", memFull: "good", memSome: "good" }, swap: "good", timeSync: "good", vmstat: { majorFaults: "good", swapIn: "good", swapOut: "good" },
};

/** 物理网卡最近断过没有：node-2 断过两次，另有一块没在用的 */
const nicOf = (dropped: boolean): Schemas["NodeNICView"] => ({
  state: dropped ? "dropped" : "steady", tone: dropped ? "warn" : "ok", windowHours: 24, drops: dropped ? 2 : 0,
  nics: [
    { name: "eth0", state: dropped ? "dropped" : "steady", drops: dropped ? 2 : 0, lastDropAt: dropped ? ago(20 * MINUTE) : null, lastDropBefore: null, countedFrom: null },
    { name: "wlan0", state: "unlinked", drops: 0, lastDropAt: null, lastDropBefore: null, countedFrom: null },
  ],
});

/** 各块盘，由主控的代码算（同上） */
/** 读盘的小程序没有打开 */
const noHealth: Schemas["HostHealth"] = { reader: { state: "no_data", fix: "enable_chart" }, restUnread: false, tone: "unknown", worst: null, disks: [], arrays: [], pools: [], memory: null };

const diskBase: Schemas["DiskHealth"] = {
  device: "sda", model: "EXAMPLE SSD 1TB", kind: "ssd", sizeBytes: 1e12, mounts: ["/"], tone: "ok", findings: [], unread: "", readAt: ago(1200), reused: false,
  wear: { state: "rough", usedPct: 23, days: 2100, watchedDays: 3 }, writtenBytes: 138e12, writtenDayBytes: 15e9, readBytes: null, celsius: 41, reallocated: 0, pending: 0, uncorrectable: 0, spareLeftPct: null, spareLimitPct: null, powerOnHours: 9000,
};
const growing: Schemas["HealthFinding"] = { code: "sectors_growing", tone: "crit", value: 16, from: 3, known: false };

/** 系统盘好好的，数据盘在坏，软 RAID 少一块，还有两块读不到 */
const sickHealth: Schemas["HostHealth"] = {
  reader: { state: "ok", fix: "" }, restUnread: false, tone: "crit", worst: { part: "disk", name: "sdb", model: "EXAMPLE HDD 8TB", finding: growing, more: 1 },
  disks: [
    { ...diskBase, device: "sdb", model: "EXAMPLE HDD 8TB", kind: "hdd", sizeBytes: 8e12, mounts: ["/data"], tone: "crit", findings: [growing], wear: { state: "none", usedPct: null, days: null, watchedDays: 0 }, writtenDayBytes: 120e9, pending: 16, reallocated: 8, celsius: 38, powerOnHours: 36000 },
    diskBase,
    { ...diskBase, device: "nvme0n1", model: "EXAMPLE NVME", kind: "nvme", mounts: [], tone: "warn", findings: [{ code: "wear_high", tone: "warn", value: 94, from: null, known: true }], wear: { state: "estimated", usedPct: 94, days: 240, watchedDays: 60 }, spareLeftPct: 97, reused: true },
    { ...diskBase, device: "sdc", model: "", mounts: [], tone: "unknown", unread: "usb", readAt: null, wear: { state: "not_given", usedPct: null, days: null, watchedDays: 0 }, writtenBytes: null, writtenDayBytes: null, celsius: null, pending: null, uncorrectable: null, reallocated: null, powerOnHours: null },
  ],
  arrays: [{ name: "md0", state: "active", active: 1, required: 2, syncedPct: 34, tone: "crit", findings: [{ code: "array_missing", tone: "crit", value: 1, from: 2, known: false }] }],
  pools: [], memory: { corrected: 0, uncorrected: 0, tone: "ok", findings: [] },
};

const disksOf = (name: string): Pick<Schemas["NodeMetricsView"], "volumes" | "namedVolume" | "health"> => {
  const list = volumes[(name in volumes ? name : "node-1") as keyof typeof volumes] as Schemas["NodeVolume"][];
  const named = list.findIndex((v) => !v.primary && (v.tone === "warn" || v.tone === "crit"));
  return { volumes: list, namedVolume: named < 0 ? null : named, health: name === "node-2" ? sickHealth : noHealth };
};

const node = (nodeName: string, cpuPct: number, memPct: number, status: Schemas["ViewStatus"], role = ""): Schemas["NodeMetricsView"] => ({
  nic: nicOf(nodeName === "node-2"),
  conntrackUsagePct: 3.1, cpuLoadPerCore: 0.4, fileFdUsagePct: 0.2, kernel: "6.8.0-45-generic", levels: memPct > 85 ? { ...levels, memory: "warn" } : levels, nodeIP: "192.0.2.10", nodeName, primaryDiskIndex: 0, ...disksOf(nodeName), timestamp: ago(10), uptime: 40 * DAY, role, pods: 14, finishedPods: 1, status,
  cpu: { cores: 8, iowaitPct: 0.6, load1: 3.2, load5: 2.9, load15: 2.4, systemPct: 6, usagePct: cpuPct, userPct: cpuPct - 6 },
  disks: [{ availBytes: 210 * GIB, awaitReadMs: 0.4, awaitWriteMs: 1.1, device: "nvme0n1p2", fsType: "ext4", inodeUsagePct: 4, ioUtilPct: 12, mountPoint: "/", queueDepth: 0.2, readBytesPerSec: 120000, readIOPS: 12, readOnly: false, totalBytes: 460 * GIB, usagePct: 54.3, writeBytesPerSec: 3400000, writeIOPS: 88 }],
  hardware: { cooling: [], fans: [{ chip: "nct6775", rpm: 1180, sensor: "fan1" }], undervoltAlarm: null },
  memory: { availableBytes: 4 * GIB, buffersBytes: GIB, cachedBytes: 6 * GIB, freeBytes: 2 * GIB, oomKillTotal: 2, swapFreeBytes: 0, swapTotalBytes: 0, swapUsagePct: 0, totalBytes: 32 * GIB, usagePct: memPct },
  networks: [{ interface: "eth0", mtu: 1500, rxBytesPerSec: 2200000, rxDropPerSec: 0, rxErrPerSec: 0, rxPktPerSec: 2100, speedBps: 1e9, txBytesPerSec: 4100000, txDropPerSec: 0, txErrPerSec: 0, txPktPerSec: 3000, up: true }],
  psi: { cpuSomePct: 1.2, ioFullPct: 0.1, ioSomePct: 0.4, memFullPct: 0, memSomePct: 0.2 }, softnet: { droppedPerSec: 0, squeezedPerSec: 0 },
  system: { arpEntries: 40, conntrackEntries: 8100, conntrackLimit: 262144, entropyBits: 256, filefdAllocated: 9000, filefdMax: 9000000, procsBlocked: 0, procsRunning: 3, timeOffsetMs: 0.3, timeSynced: true },
  tcp: { alloc: 900, currEstab: 410, inUse: 500, socketsUsed: 1200, timeWait: 90 }, temperature: { cpuCritC: 100, cpuMaxC: 90, cpuTempC: 58, sensors: [{ chip: "coretemp", chipName: "coretemp", critC: 100, currentC: 58, maxC: 90, sensor: "Package id 0" }] },
  vmstat: { pgFaultPerSec: 1200, pgMajFaultPerSec: 0.2, pswpInPerSec: 0, pswpOutPerSec: 0 },
});

/** 几台机器的仪表，由主控的代码算（service/query/web_fixture_machines_test.go） */
export const machineGauges = (name: string) => gauges[name as keyof typeof gauges] as Schemas["NodeGauges"];

export const nodes = [
  node("node-1", 34.2, 61.8, { tone: "ok", code: "ok" }, "control-plane"),
  node("node-2", 48.9, 87.4, { tone: "warn", code: "memory_tight" }),
  node("node-3", 21.5, 44.1, { tone: "ok", code: "ok" }),
];

const podRow = (name: string, namespace: string, cpu: string, cpuPct: number | null, memory: string, memoryPct: number | null, restarts = 0): Schemas["NodePodRow"] => ({
  name, namespace, phase: "Running", statusLevel: restarts > 3 ? "warning" : "success", restarts, cpu: { text: cpu, limitPct: cpuPct }, memory: { text: memory, limitPct: memoryPct },
});

const pod = (name: string, namespace: string, deployment: string, over: Partial<Schemas["K8sPodItem"]> = {}): Schemas["K8sPodItem"] => ({
  name, namespace, deployment, ready: "1/1", phase: "Running", statusLevel: "success", restarts: 0, cpuText: "120m", memoryText: "212.35 MiB", startTime: ago(3 * DAY), node: "node-2", age: "3d", usage: { cpuLimitPct: 12.4, memoryLimitPct: 41.3 }, ...over,
});

export const PROBLEM_POD = "checkout-7d9f8b6c5-x2k4j";

const deployment = (name: string, namespace: string, ready: string, status: Schemas["ViewStatus"]): Schemas["K8sDeploymentItem"] => ({ name, namespace, image: image(name, "3.5.6-abc1234"), imageText: `${name}:3.5.6-abc1234`, replicas: ready, labelCount: 4, annoCount: 2, createdAt: ago(60 * DAY), readyText: ready, updatedAt: ago(52 * MINUTE), status });

/** AtlHyper 自己的工作负载：镜像与副本数不给改 */
export const OWN_WORKLOAD = "atlhyper-controller";

const deploymentDetail = (name: string, namespace: string): Schemas["DeploymentDetail"] => ({
  ownWorkload: name === OWN_WORKLOAD, name, namespace, status: { tone: "ok", code: "ready" }, replicas: { desired: 1, ready: 1, available: 1, updated: 1 }, strategy: { type: "rolling_update", maxSurge: "25%", maxUnavailable: "25%", partition: null }, selector: `app=${name}`, paused: false, createdAt: ago(60 * DAY), updatedAt: ago(52 * MINUTE),
  containers: [{ name: "main", sidecar: false, image: image(name, "3.5.6-abc1234"), requests: { cpuCores: 0.25, memoryBytes: 268435456 }, limits: { cpuCores: 1, memoryBytes: 536870912 }, ports: [{ name: "http", port: 8080, protocol: "TCP" }], readiness: null, liveness: null }],
  pods: [], podsCollection: collection, services: [],
});

/** AtlHyper 自己用的 Secret 与别的应用的：前一个的内容谁都不给看 */
export const OWN_SECRET = "platform-credentials";
export const APP_SECRET = "orders-db-auth";
const secrets: Record<string, { namespace: string; keys: string[]; usedBy: string }> = {
  [OWN_SECRET]: { namespace: "platform", keys: ["AGENT_MASTER_TOKEN", "MASTER_ENCRYPTION_KEY", "MASTER_JWT_SECRET"], usedBy: "atlhyper-controller" },
  [APP_SECRET]: { namespace: "data", keys: ["password", "username"], usedBy: "orders-db" },
};

const curve = (base: number, swing: number) => wave(60, base, swing).map((value, i) => ({ timestamp: ago((59 - i) * MINUTE), value }));

/** 拆成几层：各占几成，合起来正好是总的那一条 */
const split = (total: { timestamp: string; value: number }[], parts: Record<string, number>) => Object.fromEntries(Object.entries(parts).map(([key, share]) => [key, total.map((p) => ({ ...p, value: p.value * share }))]));

/** 一台机器一小时的曲线：与后端给的同一组（见 observe 的 nodeHistoryKeys） */
export function machineCurves(v: { cpu: [number, number]; memory: [number, number]; disk: number; diskIO: number; network: number; temp?: number }) {
  const [cpu, diskIO, network] = [curve(...v.cpu), curve(v.diskIO, v.diskIO / 4), curve(v.network, v.network / 5)];
  return {
    cpu, ...split(cpu, { cpuUser: 0.7, cpuSystem: 0.2, cpuIOWait: 0.05, cpuOther: 0.05 }), memory: curve(...v.memory), disk: curve(v.disk, 0.2), memPressure: curve(0.4, 0.3),
    diskIO, ...split(diskIO, { diskRead: 0.3, diskWrite: 0.7 }), network, ...split(network, { netRx: 0.35, netTx: 0.65 }), temp: v.temp === undefined ? [] : curve(v.temp, 4),
  };
}

const forecast = (key: string, kind: Schemas["CapacityForecast"]["kind"], namespace: string, name: string, nowPct: number, days: number | null, tone: "" | "warn"): Schemas["CapacityForecast"] => ({
  key, kind, subject: { namespace, name }, mount: kind === "node_disk" ? "/" : "", capacityBytes: 20 * GIB, usedBytes: Math.round((20 * GIB * nowPct) / 100), nowPct, fullPct: 100, nowSource: "live", weeklyGrowthPct: days === null ? 0 : 9.4, days: 30,
  eta: days === null ? { state: "never", days: null, earliest: "", latest: "" } : { state: "days", days, earliest: ago(-(days - 3) * DAY).slice(0, 10), latest: ago(-(days + 5) * DAY).slice(0, 10) }, tone, jumps: [],
});

const forecasts = [forecast("volume:data/orders-db-data", "volume", "data", "orders-db-data", 81.5, 12, "warn"), forecast("node_disk:node-1", "node_disk", "", "node-1", 54.3, null, ""), forecast("node_memory:node-2", "node_memory", "", "node-2", 87.4, null, "")];

const params: Schemas["CapacityParams"] = { historyDays: 30, minDays: 7, horizonDays: 90, warnDays: 14, critDays: 7, alertPct: 80, diskFullPct: 85, usageWindowDays: 7, minUsageHours: 24, overRatio: 2, tightRatio: 0.9, suggestFactor: 1.2, limitFactor: 1.5, memStepBytes: 67108864, cpuStepCores: 0.05, jumpMinPct: 5, jumpFactor: 3, throttledPct: 25, throttledMinutes: 10, throttledLimitFactor: 1.5 };

const day = (offset: number) => ago(-offset * DAY).slice(0, 10);

const counts: Schemas["ResourceCounts"]["sections"] = [
  { key: "workloads", kinds: [{ kind: "deployment", group: "workloads", count: 9, abnormal: 1, collection }, { kind: "statefulset", group: "workloads", count: 2, abnormal: 0, collection }, { kind: "cronjob", group: "workloads", count: 1, abnormal: 0, collection }] },
  { key: "instances", kinds: [{ kind: "pod", group: "pods", count: 42, abnormal: 1, collection }] },
  { key: "network", kinds: [{ kind: "service", group: "network", count: 12, abnormal: 0, collection }, { kind: "ingress", group: "network", count: 2, abnormal: 0, collection }] },
  { key: "storage", kinds: [{ kind: "persistentvolumeclaim", group: "storage", count: 3, abnormal: 0, collection }] },
  { key: "config", kinds: [{ kind: "configmap", group: "config", count: 18, abnormal: null, collection }, { kind: "namespace", group: "config", count: 5, abnormal: null, collection }] },
  { key: "records", kinds: [{ kind: "event", group: "events", count: 2, abnormal: null, collection }] },
];

const list = <T,>(data: T[]) => ({ message: "ok", data, total: data.length, collection });

const k8sEvents = [event("BackOff", "Pod", "shop", PROBLEM_POD, "warning", "Back-off restarting failed container checkout in pod checkout-7d9f8b6c5-x2k4j", 12), event("Pulled", "Pod", "shop", "catalog-5c8d7f9b4-q7m2n", "info", "Container image already present on machine", 25)];

const services: Schemas["K8sNamespaceItem"][] = ["batch", "data", "edge", "kube-system", "shop"].map((name) => ({ name, status: "Active", statusLevel: "success", podCount: 8, labelCount: 1, annotationCount: 0, createdAt: ago(200 * DAY) }));

export const infraData = {
  "GET /api/v2/observe/machines": rows as Schemas["MachineRows"],
  "GET /api/v2/observe/metrics/nodes/{name}": ({ params: p }) => {
    const found = nodes.find((n) => n.nodeName === p.name);
    if (!found) return new Failure(404, { error: "not found", code: "not_found" });
    return { message: "ok", data: { node: found, gauges: machineGauges(p.name), system: { cpuCores: 8, arch: "amd64", memoryBytes: 32 * GIB, os: "Ubuntu 24.04.1 LTS", kernel: "6.8.0-45-generic", kubelet: "v1.33.2", uptimeSeconds: 40 * DAY, schedulable: true }, baselines: [{ chart: "memPressure", metric: "psi_memory", learning: true, samples: 40, learnAfter: 100 }] } };
  },
  "GET /api/v2/observe/metrics/summary": {
    message: "ok",
    data: { nodeMetricsOverdue: false, cpuPending: false, totalNodes: 3, onlineNodes: 3, avgCpuPct: 34.9, avgMemPct: 64.4, maxCpuPct: 48.9, maxMemPct: 87.4, maxCpuTemp: 58, diskPct: 54.3, capacity: { cpuCores: 24, memoryBytes: 96 * GIB, diskBytes: 1380 * GIB }, requested: { cpuPct: 41.2, memoryPct: 58.7 }, pods: { running: 41, total: 42, finished: 1, notRunning: 1, capacity: 330, perNodeMax: 110 }, namespaces: [{ name: "shop", pods: 18, cpuPct: 21.4, memoryPct: 30.2 }, { name: "data", pods: 4, cpuPct: 9.1, memoryPct: 22.8 }, { name: "kube-system", pods: 12, cpuPct: 3.2, memoryPct: 6.4 }] },
  },
  "GET /api/v2/observe/platform": {
    message: "ok",
    data: {
      checkedAt: ago(20), fromNode: "node-1", tone: "ok",
      rows: [
        { key: "node_network", tone: "ok", text: { code: "platform.network.ok", params: { nodes: 3, from: "node-1" } }, subject: "", incidentId: "" },
        { key: "disk_write", tone: "ok", text: { code: "platform.disk.ok", params: { node: "node-3", device: "nvme0n1", measure: "flush", ms: 3.8 } }, subject: "", incidentId: "" },
        { key: "etcd", tone: "ok", text: { code: "platform.etcd.ok", params: { ms: 12, count: 3 } }, subject: "", incidentId: "" },
        { key: "dns", tone: "ok", text: { code: "platform.dns.ok", params: { ms: 2, count: 2 } }, subject: "", incidentId: "" },
      ],
      drops: { tone: "ok", lines: [{ code: "platform.drops.ok", params: {} }] },
    },
  },
  "GET /api/v2/node-metrics/{name}/history": ({ params: p, query }) => {
    const start = query.get("start");
    // node-1 刚接上七天，node-2 存满了、有两块盘
    if (isStoredStart(start)) return storedHardware(p.name, start, p.name === "node-1" ? "week" : "full", p.name === "node-2" ? 2 : 1);
    return ({ nodeName: p.name, start: ago(HOUR), end: NOW, source: "live", nicDrops: p.name === "node-2" ? [{ at: ago(20 * MINUTE), nic: "eth0", times: 1 }] : [], data: machineCurves({ cpu: [48, 6], memory: [86, 2], disk: 54, diskIO: 3500000, network: 6300000, temp: 58 }) });
  },
  "GET /api/v2/pods/on-node": {
    message: "ok", collection,
    data: { sort: "memory", pods: [podRow("orders-db-0", "data", "412m", 41.2, "1023.99 MiB", 92.4), podRow(PROBLEM_POD, "shop", "95m", 9.5, "366.42 MiB", 71.4, 4), podRow("recommendation-engine-worker-66f7d9c8d4-4zv8k", "shop", "1.2", 100, "3.4 GiB", 100), podRow("kube-proxy-8xk2p", "kube-system", "4m", null, "38.1 MiB", null)], finished: [{ ...podRow("nightly-report-29500000-w4c7z", "batch", "", null, "", null), phase: "Succeeded" }] },
  },
  "GET /api/v2/resources/counts": { sections: counts, groups: (["workloads", "pods", "network", "storage", "config", "events"] as const).map((key) => { const kinds = counts.flatMap((s) => s.kinds).filter((k) => k.group === key); return { key, count: kinds.reduce((n, k) => n + k.count, 0), first: kinds[0].kind, incomplete: [] }; }) },
  "GET /api/v2/namespaces": { ...list(services), countCollection: { pods: collection } },
  "GET /api/v2/pods": list([pod(PROBLEM_POD, "shop", "checkout", { restarts: 4, statusLevel: "error", statusReason: "CrashLoopBackOff", ready: "0/1", usage: { cpuLimitPct: 9.5, memoryLimitPct: 100 } }), pod("catalog-5c8d7f9b4-q7m2n", "shop", "catalog"), pod("recommendation-engine-worker-66f7d9c8d4-4zv8k", "shop", "recommendation-engine-worker", { memoryText: "3.4 GiB", usage: { cpuLimitPct: 100, memoryLimitPct: 100 } }), pod("orders-db-0", "data", "orders-db", { memoryText: "1.8 GiB", usage: { cpuLimitPct: null, memoryLimitPct: 92.4 } })]),
  "GET /api/v2/pods/detail": ({ query }) => ({
    message: "ok", collection,
    data: {
      name: query.get("name") ?? "", namespace: query.get("namespace") ?? "", node: "node-2", podIP: "198.51.100.23", hostIP: "192.0.2.10", qosClass: "Burstable", phase: "Running", statusLevel: "error", statusReason: "CrashLoopBackOff", restarts: 4, createdAt: ago(52 * MINUTE), owner: { kind: "Deployment", namespace: "shop", name: "checkout" }, usage: { cpuLimitPct: 9.5, memoryLimitPct: 100 },
      containers: [{ name: "checkout", sidecar: false, image: image("checkout", "3.5.6-abc1234"), requests: { cpuCores: 0.25, memoryBytes: 268435456 }, limits: { cpuCores: 1, memoryBytes: 536870912 }, ports: [{ name: "http", port: 8080, protocol: "TCP" }], readiness: { type: "http", path: "/healthz", port: 8080, command: "", periodSeconds: 10, failureThreshold: 3 }, liveness: null, state: "waiting", stateReason: "CrashLoopBackOff", ready: false, restarts: 4, lastTermination: { reason: "OOMKilled", at: ago(12 * MINUTE) }, envs: [{ name: "LOG_LEVEL", value: "info" }] }],
    },
  }),
  "GET /api/v2/secrets": { message: "ok", collection, total: 2, data: Object.entries(secrets).map(([name, s]) => ({ uid: name, name, namespace: s.namespace, kind: "Secret", createdAt: ago(60 * DAY), type: "Opaque", dataKeys: s.keys })) },
  "GET /api/v2/secrets/detail": ({ query }) => {
    const name = query.get("name") ?? "";
    const s = secrets[name];
    return { message: "ok", collection, data: { contentWithheld: name === OWN_SECRET, name, namespace: s.namespace, type: "Opaque", keys: s.keys, lastChange: ago(9 * DAY), usedBy: [{ kind: "deployment", namespace: s.namespace, name: s.usedBy }], usedByCollection: collection, createdAt: ago(60 * DAY) } };
  },
  "GET /api/v2/deployments": list([deployment("checkout", "shop", "2/3", { tone: "warn", code: "degraded" }), deployment("web", "shop", "4/4", { tone: "ok", code: "ready" }), deployment("recommendation-engine-worker", "shop", "1/1", { tone: "ok", code: "ready" }), deployment(OWN_WORKLOAD, "platform", "1/1", { tone: "ok", code: "ready" })]),
  "GET /api/v2/deployments/detail": ({ query }) => ({ message: "ok", collection, data: deploymentDetail(query.get("name") ?? "", query.get("namespace") ?? "") }),
  "GET /api/v2/events": { collection, cards: { categoriesCount: 1, critical: 0, error: 0, info: 1, kindsCount: 1, totalAlerts: 1, totalEvents: 2, warning: 1 }, events: k8sEvents, source: "realtime", total: 2 },
  "GET /api/v2/events/by-resource": { collection, cards: { categoriesCount: 1, critical: 0, error: 0, info: 0, kindsCount: 1, totalAlerts: 1, totalEvents: 1, warning: 1 }, events: [k8sEvents[0]], source: "realtime", total: 1 },
  "GET /api/v2/capacity/forecasts": { nearLimit: { percent: 95, hours: 3, total: 1, items: [{ type: "statefulset", namespace: "data", name: "orders-db", pod: "orders-db-0", container: "postgres", pods: 1, limitBytes: GIB, nowBytes: GIB - 31 * 2 ** 20, leftBytes: 31 * 2 ** 20, usedPct: 97, since: ago(17 * HOUR), atLeast: false, rising: false }] }, items: forecasts, summary: { first: { key: forecasts[0].key, days: 12 }, requestedPct: 58.7, requestedBytes: 56 * GIB, allocatableBytes: 96 * GIB, overRequested: { bytes: 6 * GIB, services: 3 }, underRequested: { count: 2, items: [{ kind: "StatefulSet", namespace: "data", name: "orders-db", label: "orders-db" }, { kind: "Deployment", namespace: "shop", name: "checkout", label: "checkout" }] }, compared: 9, tooShort: 0 }, computedAt: ago(20 * MINUTE), dataDays: 30, params },
  "GET /api/v2/capacity/forecasts/{key}": ({ params: p }) => ({
    item: forecasts.find((f) => f.key === p.key) ?? forecasts[0], history: Array.from({ length: 30 }, (_, i) => ({ day: day(i - 29), value: 41 + i * 1.4 })), projection: Array.from({ length: 14 }, (_, i) => ({ day: day(i + 1), value: 82 + i * 1.4, low: 81 + i, high: 83 + i * 1.8 })), fullAt: day(12), alertLine: 80, computedAt: ago(20 * MINUTE),
    // 主控存着更早的只有节点内存与各分区；中间关过几天机
    ...(/^(node|machine)/.test(forecasts.find((f) => f.key === p.key)?.kind ?? "") && { earlier: { points: Array.from({ length: 200 }, (_, i) => ({ day: day(i - 229), value: 22 + i * 0.09 + 2 * Math.sin(i * 0.8) })).filter((_, i) => i < 150 || i > 157), dataFrom: ago(230 * DAY), unread: false } }),
  }),
  "GET /api/v2/capacity/rightsizing": {
    computedAt: ago(20 * MINUTE), params, plans: [], rest: { fine: 6, noData: 1, tooShort: 0 }, suggestionsUnavailable: null,
    items: [
      { workload: { kind: "StatefulSet", namespace: "data", name: "orders-db" }, pods: 1, containers: [{ name: "postgres", sidecar: false, cpu: { request: 0.5, limit: 1, p95: 0.41, max: 0.6, verdict: "fine", throttledPct: null }, memory: { request: 1.5 * GIB, limit: 2 * GIB, p95: 1.8 * GIB, max: 1.9 * GIB, verdict: "tight", throttledPct: null } }, { name: "exporter", sidecar: true, cpu: { request: 0.05, limit: null, p95: 0.02, max: 0.04, verdict: "over", throttledPct: null }, memory: { request: null, limit: null, p95: 0.0625 * GIB, max: 0.07 * GIB, verdict: "no_request", throttledPct: null } }], suggestion: { code: "raise_limit", container: "postgres", resource: "memory", from: 2 * GIB, to: 3 * GIB, savings: 0, throttledPct: null }, verdict: "tight", planable: true, planOpen: false, openPlanId: "", dataHours: 168, lowerHeld: null },
      { workload: { kind: "Deployment", namespace: "shop", name: "pricing" }, pods: 2, containers: [{ name: "api", sidecar: false, cpu: { request: 0.1, limit: 0.5, p95: 0.12, max: 0.31, verdict: "tight", throttledPct: 38.5 }, memory: { request: 0.25 * GIB, limit: 0.5 * GIB, p95: 0.2 * GIB, max: 0.24 * GIB, verdict: "fine", throttledPct: null } }], suggestion: { code: "raise_limit", container: "api", resource: "cpu", from: 0.5, to: 0.75, savings: 0, throttledPct: 38.5 }, verdict: "tight", planable: true, planOpen: false, openPlanId: "", dataHours: 168, lowerHeld: null },
      { workload: { kind: "Deployment", namespace: "shop", name: "recommendation-engine-worker" }, pods: 1, containers: [{ name: "worker", sidecar: false, cpu: { request: 2, limit: 4, p95: 0.3, max: 0.8, verdict: "over", throttledPct: null }, memory: { request: 8 * GIB, limit: 8 * GIB, p95: 2.1 * GIB, max: 2.6 * GIB, verdict: "over", throttledPct: null } }], suggestion: { code: "lower_request", container: "worker", resource: "memory", from: 8 * GIB, to: 3 * GIB, savings: 5 * GIB, throttledPct: null }, verdict: "over", planable: true, planOpen: false, openPlanId: "", dataHours: 168, lowerHeld: null },
    ],
  },
} satisfies Handlers;
