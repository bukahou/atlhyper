import { describe, expect, it } from "vitest";
import { zh } from "@/i18n/locales/zh";
import { rowTroubles, type MachineRow } from "./row-text";

const now = new Date("2026-12-31T00:20:00Z");
const row = (over: Partial<MachineRow>): MachineRow => ({
  name: "vm-1", outside: true, role: "", tone: "ok", status: { tone: "ok", code: "ok" }, state: "ok", silentSince: null, lastSeenAt: "2026-12-31T00:19:50Z",
  gauges: { items: [], absent: [] }, tempC: null, issues: [], nic: null, pods: null, scripts: null, containers: null, docker: "off", ...over,
});
const said = (over: Partial<MachineRow>) => rowTroubles(row(over), now, zh).map((x) => `${x.tone} ${x.text}`);

describe("一台机器有没有事", () => {
  it("几样都有时一样一句，要紧的先说；没有事是空的", () => {
    expect(said({
      status: { tone: "warn", code: "memory_tight" }, nic: { state: "dropped", tone: "warn", drops: 2 }, scripts: { own: 3, failed: 1, late: 0 },
      issues: [{ nodeName: "vm-1", part: "disk_await", status: "warn", value: 124, unit: "ms", device: "vda", aboveOthers: null }],
    })).toEqual(["warn 内存吃紧", "warn 磁盘：响应变慢：平均 124 毫秒（vda）", "warn 网卡：断过 2 次", "crit 脚本：1 个失败"]);
    expect(said({ scripts: { own: 3, failed: 0, late: 0 } })).toEqual([]);
  });
  it("没有声音的只说这一样；平时会关机的不上色", () => {
    expect(said({ state: "silent", silentSince: "2026-12-31T00:02:00Z", scripts: { own: 3, failed: 1, late: 0 } })).toEqual(["crit 18 分钟没有声音"]);
    expect(rowTroubles(row({ state: "off", silentSince: "2026-12-31T00:02:00Z" }), now, zh)[0].tone).toBe("");
  });
});
