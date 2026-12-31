import { describe, expect, it } from "vitest";
import type { MiddlewareGauge, MiddlewareInstance } from "@/api/middleware";
import { uiZh } from "@/i18n/locales/ui-zh";
import { findingNote, gaugeFigure, gaugeLines, mainText, perSecond, primaryText, replicationText, statusText, systemName, workText } from "./texts";

const copy = uiZh.middleware;
const units = uiZh.services.units;
const GIB = 1024 ** 3;
const gauge = (over: Partial<MiddlewareGauge>): MiddlewareGauge => ({ key: "memory", pod: "cache-0", value: 1.7 * GIB, limit: 2 * GIB, fill: 85, tone: "warn", note: "refuses", ...over });
const instance = (over: Partial<MiddlewareInstance>): MiddlewareInstance => ({
  pod: "cache-0", role: "redis", version: "", status: { tone: "ok", code: "ok" }, lastSeenAt: null, startedAt: null,
  memory: null, connections: null, disk: null, redis: null, queries: null, database: null, replication: null, ...over,
});

describe("中间件页的字", () => {
  it("名字写全名；只从链路里看到的写地址，没有地址写在哪", () => {
    expect(systemName({ namespace: "shop", name: "cache" }, copy)).toBe("shop/cache");
    const traced = { why: "outside", address: "db.example.com:4000", candidates: [] } as const;
    expect(systemName({ namespace: "", name: "", tracesOnly: { ...traced, candidates: [] } }, copy)).toBe("db.example.com:4000");
    expect(systemName({ namespace: "", name: "", tracesOnly: { ...traced, candidates: [], address: "" } }, copy)).toBe("多半在集群外面");
  });
  it("状态照通知里的叫法；更新的主控多出来的一种当说不清，不当正常", () => {
    expect(statusText("memory_full", copy)).toBe(uiZh.what.middleware.problems.memory_full);
    expect(statusText("something_new", copy)).toBe(copy.status.unknown);
  });
  it("仪表：有上限写几成，没有上限只写数，写明没有设", () => {
    expect(gaugeFigure(gauge({}), units)).toEqual({ num: "85", unit: "%" });
    expect(gaugeLines(gauge({}), copy, units)).toEqual(["1.7 GiB · 上限 2 GiB", "cache-0", "满了再写就报错"]);
    const open = gauge({ limit: null, fill: null, note: "" });
    expect(gaugeFigure(open, units)).toEqual({ num: "1.7", unit: "GiB" });
    expect(gaugeLines(open, copy, units)).toEqual(["没有设上限", "cache-0"]);
    expect(gaugeFigure(gauge({ fill: 0.4 }), units).num).toBe("<1");
    expect(gaugeLines(gauge({ key: "size", limit: null, fill: null, note: "" }), copy, units)).toEqual(["cache-0"]);
    expect(gaugeLines(gauge({ note: "evicts_full" }), copy, units)[2]).toBe("满了会淘汰旧的，不算事");
    expect(gaugeLines(gauge({ key: "hitPct", value: 91, limit: null, fill: 91, note: "" }), copy, units)).toEqual(["cache-0"]);
  });
  it("清单上那一个数带上是什么", () => {
    expect(mainText(gauge({}), copy, units)).toEqual({ figure: "85%", note: "内存 1.7 GiB" });
    expect(mainText(gauge({ key: "storage", limit: null, fill: null }), copy, units)).toEqual({ figure: "1.7 GiB", note: "空间" });
  });
  it("哪里不对写数；连不上的不说「原来连得上」", () => {
    const said = uiZh.what.middleware;
    const none = { value: null, limit: null, pct: null, seconds: null };
    expect(findingNote({ code: "memory_full", tone: "warn", pod: "cache-0", value: 1.7 * GIB, limit: 2 * GIB, pct: 85, seconds: null }, copy, said)).toContain("1.7 GiB");
    expect(findingNote({ code: "lagging", tone: "warn", pod: "cache-1", ...none, seconds: 45 }, copy, said)).toContain("45 秒");
    const unreachable = findingNote({ code: "unreachable", tone: "warn", pod: "cache-1", ...none }, copy, said);
    expect(unreachable).toContain("cache-1");
    expect(unreachable).not.toContain("原来");
    expect(findingNote({ code: "not_running", tone: "crit", pod: "cache-1", ...none }, copy, said)).toBe("cache-1");
  });
  it("在忙什么：没有的不写，不写成 0；用得很少的也不写成 0", () => {
    expect(workText(instance({}), copy, units)).toEqual([]);
    expect(workText(instance({ redis: { primary: true, evictionPolicy: "", evicts: false, commandsPerSecond: 35.5, hitPct: 91.25, evictedPerMinute: 0, rejectedConnections: null } }), copy, units)).toEqual(["每秒 36 条命令", "命中 91.3%"]);
    expect(workText(instance({ role: "tidb", queries: { perSecond: 20, failedPct: 0.5, avgMs: 4.2, errors: [] } }), copy, units)).toEqual(["每秒 20 条语句", "平均 4 毫秒", "失败 0.5%"]);
    expect(perSecond(0.01)).toBe("0.01");
    const database = { primary: true, sizeBytes: null, commitsPerSecond: null, rollbacksPerSecond: null, hitPct: null, deadlocks: null, queriesPerSecond: null, slowPerMinute: null, buffer: null };
    expect(workText(instance({ database: { ...database, commitsPerSecond: 96, rollbacksPerSecond: 0, hitPct: 99.2, deadlocks: 2 } }), copy, units)).toEqual(["每秒提交 96 次", "命中 99.2%", "最近十分钟死锁 2 次"]);
    expect(workText(instance({ database: { ...database, queriesPerSecond: 230, slowPerMinute: 1.5 } }), copy, units)).toEqual(["每秒 230 条语句", "慢查询每分钟 1.5 条"]);
  });
  it("主从：没有问到不写；断了、落后多少", () => {
    const redis = { evictionPolicy: "", evicts: false, commandsPerSecond: null, hitPct: null, evictedPerMinute: null, rejectedConnections: null };
    expect(primaryText(instance({ redis: { ...redis, primary: null } }), copy)).toBe("");
    expect(primaryText(instance({ redis: { ...redis, primary: false } }), copy)).toBe("从");
    expect(replicationText(instance({ replication: { linkUp: false, lagBytes: null, silentSeconds: null } }), copy)).toBe("断了");
    expect(replicationText(instance({ replication: { linkUp: true, lagBytes: 80 * 1024 ** 2, silentSeconds: 1 } }), copy)).toBe("落后 80 MiB");
    expect(replicationText(instance({ replication: { linkUp: true, lagBytes: 0, silentSeconds: 1 } }), copy)).toBe("跟得上");
    expect(replicationText(instance({ replication: { linkUp: true, lagBytes: null, silentSeconds: null, lagSeconds: 412 } }), copy)).toBe("落后 412 秒");
    expect(replicationText(instance({ replication: { linkUp: true, lagBytes: null, silentSeconds: null, lagSeconds: 0 } }), copy)).toBe("跟得上");
  });
});
