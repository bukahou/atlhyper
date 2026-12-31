import { describe, expect, it } from "vitest";
import type { Machine } from "@/api/machines";
import { getTranslations } from "@/i18n";
import { machineState } from "./state-text";

const now = new Date("2026-12-29T06:00:00Z");
const machine = (over: Partial<Machine>): Machine => ({
  id: "m1", name: "build-box", os: "", cpuCores: 0, memoryBytes: 0, cpuPct: null, memoryPct: null, diskPct: null, scripts: null, containers: null, docker: "waiting", state: "ok", status: { tone: "ok", code: "ok" },
  lastSeenAt: "2026-12-29T05:59:48Z", silentSince: null, model: "", lacks: { why: "", collect: [], measures: [] }, sometimesOff: false, collect: { logs: "warning", docker: true, files: [], apps: false, programs: true }, outdated: false, switching: false, oldInstall: false, officialPrograms: false, followsChanges: true, rerunCommand: "", program: { version: "v1", state: "current", why: "", canUpdate: false, update: null }, reads: [], createdAt: "", createdBy: "", tokenIssuedAt: "", ...over,
});

describe("机器现在怎样", () => {
  const t = getTranslations("zh");
  it.each<[string, Partial<Machine>, string, string]>([
    ["有数据", {}, "ok", "正常 · 12 秒前"],
    ["有数据、有要看的", { status: { tone: "warn", code: "memory_tight" } }, "warn", "内存吃紧 · 12 秒前"],
    ["没有声音", { state: "silent", lastSeenAt: "2026-12-29T05:42:00Z", silentSince: "2026-12-29T05:42:00Z" }, "crit", "18 分钟没有声音"],
    ["平时会关机", { state: "off", silentSince: "2026-12-29T01:00:00Z" }, "", "关着 · 平时会关机"],
    ["从来没有数据", { state: "waiting", lastSeenAt: null }, "", "还没有收到过数据"],
    ["Station 没有来取", { state: "unknown" }, "", "现在说不出"],
  ])("%s", (_name, over, tone, text) => {
    expect(machineState(machine(over), now, t)).toEqual({ tone, text });
  });
});
