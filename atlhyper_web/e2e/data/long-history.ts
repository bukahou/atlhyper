/**
 * 主控存着的历史（90 天、1 年）：按天一格，今天只有 3 个小时。三种样子：存满了的、刚装上只有 7 天的、中间关过几天的。
 * 起伏不用随机数；三个月前有几天特别忙，看得出一年前是什么样。
 */
import type { Schemas } from "../support/routes";
import { DAY, HOUR, NOW } from "./time";

type Cell = Schemas["NMTimeSeriesPoint"];
type NodeHistory = Schemas["NMNodeMetricsHistoryResponse"];
type ServiceHistory = Schemas["APMServiceSeriesResponse"];

export type Kept = "full" | "week" | "gap";

export const now = Date.parse(NOW) / 1000;
export const iso = (s: number) => new Date(s * 1000).toISOString().replace(".000Z", "Z");
export const DATA_FROM: Record<Kept, number> = { full: now - 400 * DAY, week: now - 7 * DAY, gap: now - 60 * DAY };
/** 关过机的几天：20 到 12 天前 */
const off = (kept: Kept, day: number) => kept === "gap" && day > now - 20 * DAY && day < now - 12 * DAY;

/** 从选的起点到现在，有数的那几天（UTC 0 点）与每天有几个小时 */
export function daysOf(startIso: string, kept: Kept): { at: number; hours: number }[] {
  const from = Math.max(Date.parse(startIso) / 1000, DATA_FROM[kept]);
  const days: { at: number; hours: number }[] = [];
  for (let at = Math.floor(from / DAY) * DAY; at < now; at += DAY) {
    if (off(kept, at)) continue;
    days.push({ at, hours: Math.round((Math.min(at + DAY, now) - Math.max(at, DATA_FROM[kept])) / HOUR) });
  }
  return days;
}

const busy = (at: number) => (Math.abs(now - at - 95 * DAY) < 4 * DAY ? 1.7 : 1);
const partial = (hours: number) => (hours < 24 ? { hours } : {});
const round = (v: number) => Number(v.toFixed(2));

export function storedHardware(nodeName: string, startIso: string, kept: Kept, disks = 1): NodeHistory {
  const days = daysOf(startIso, kept);
  const line = (base: number, low: number, high: number, calm = false): Cell[] =>
    days.map(({ at, hours }, i) => {
      const value = base * (1 + (calm ? 0.04 : 0.12) * Math.sin(i * 0.9)) * (calm ? 1 : busy(at));
      return { timestamp: iso(at), value: round(value), min: round(value * low), max: round(value * (high + (calm ? 0.04 : 0.2) * Math.sin(i * 1.7))), ...partial(hours) };
    });
  const flat = (base: number, grow: number): Cell[] => days.map(({ at, hours }, i) => ({ timestamp: iso(at), value: round(base + grow * i), min: round(base + grow * (i - 0.5)), max: round(base + grow * (i + 0.5)), ...partial(hours) }));
  const sum = (a: Cell[], b: Cell[]): Cell[] => a.map((c, i) => ({ timestamp: c.timestamp, value: round(c.value + b[i].value), ...(c.hours !== undefined && { hours: c.hours }) }));
  const [rx, tx, read, write] = [line(2.2e6, 0.1, 4), line(4.1e6, 0.1, 3.2), line(9e5, 0, 6), line(2.6e6, 0.2, 4)];
  const temp = line(52, 0.8, 1.35, true);
  return {
    nodeName, start: iso(Math.floor(Date.parse(startIso) / 1000 / DAY) * DAY), end: NOW, source: "stored", stepSeconds: 86400, dataFrom: iso(DATA_FROM[kept]), nicDrops: [],
    data: {
      cpu: line(18, 0.25, 2.6), memory: line(55, 0.9, 1.2, true), load: line(1.8, 0.3, 2.5), temp, tempMax: temp.map((c) => ({ timestamp: c.timestamp, value: c.max ?? c.value })),
      netRx: rx, netTx: tx, network: sum(rx, tx), diskRead: read, diskWrite: write, diskIO: sum(read, write), disk: flat(31, 0.06),
    },
    mounts: [{ mount: "/", device: "/dev/nvme0n1p2", totalBytes: 512e9, used: flat(31, 0.06) }, ...(disks > 1 ? [{ mount: "/data", device: "/dev/sda1", totalBytes: 8e12, used: flat(44, 0.1) }] : [])],
    disks: [{ device: "nvme0n1", primary: true, read, write }, ...(disks > 1 ? [{ device: "sda", primary: false, read: line(4e6, 0, 5), write: line(1.2e6, 0, 5) }] : [])],
  };
}

/** 一个服务：第 40 天前坏了一小时（整天的 P95 看不出来），前面有一天没有人用 */
export function storedService(service: string, namespace: string, startIso: string, kept: Kept): ServiceHistory {
  const points: Schemas["APMTimePoint"][] = daysOf(startIso, kept).map(({ at, hours }, i) => {
    const ago = Math.round((now - at) / DAY);
    if (ago === 25) return { timestamp: iso(at), rps: 0, requests: 0, errorCount: 0, ...partial(hours) };
    const rps = 31 * (1 + 0.2 * Math.sin(i * 0.9)) * busy(at);
    const requests = Math.round(rps * hours * HOUR);
    const p95Ms = Math.round(210 + 40 * Math.sin(i * 0.8));
    const errorCount = Math.round(requests * (ago === 40 ? 0.034 : 0.002 + 0.001 * Math.sin(i)));
    return {
      timestamp: iso(at), rps: round(rps), requests, errorCount, successRate: 1 - errorCount / requests, avgMs: 88, p50Ms: Math.round(p95Ms * 0.3), p95Ms, p99Ms: Math.round(p95Ms * 1.7), ...partial(hours),
      requestsPerHour: { fewest: Math.round(rps * HOUR * 0.2), most: Math.round(rps * HOUR * 1.9) }, slowestHour: { at: iso(at + 2 * HOUR), p95Ms: ago === 40 ? 1840 : Math.round(p95Ms * 1.5), requests: 9000 },
    };
  });
  const [requests, errorCount] = [points.reduce((s, p) => s + (p.requests ?? 0), 0), points.reduce((s, p) => s + p.errorCount, 0)];
  return {
    message: "ok",
    data: {
      service, namespace, source: "stored", stepSeconds: 86400, start: iso(Math.floor(Date.parse(startIso) / 1000 / DAY) * DAY), end: NOW, dataFrom: iso(DATA_FROM[kept]), points,
      total: requests === 0 ? { requests, errorCount } : { requests, errorCount, successRate: 1 - errorCount / requests, avgMs: 88, p50Ms: 63, p95Ms: 224, p99Ms: 380 },
    },
  };
}

/** 起点早于 8 天的由主控存着的给 */
export const isStoredStart = (start: string | null): start is string => start !== null && Date.parse(start) / 1000 < now - 8 * DAY;
