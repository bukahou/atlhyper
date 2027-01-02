import { describe, expect, it } from "vitest";
import { zh } from "@/i18n/locales/zh";
import volumes from "../../../e2e/data/generated/machine-volumes.json";
import { outlookText, shownVolumes, type NodeVolume } from "./disk-text";
import { rowTroubles, type MachineRow } from "./row-text";

const now = new Date("2026-12-31T00:20:00Z");
const row = (over: Partial<MachineRow>): MachineRow => ({
  name: "vm-1", outside: true, role: "", tone: "ok", status: { tone: "ok", code: "ok" }, system: [], state: "ok", silentSince: null, lastSeenAt: "2026-12-31T00:19:50Z",
  gauges: { items: [], absent: [] }, namedVolume: null, health: null, tempC: null, issues: [], nic: null, pods: null, scripts: null, containers: null, docker: "off", ...over,
});
const said = (over: Partial<MachineRow>) => rowTroubles(row(over), now, zh).map((x) => `${x.tone} ${x.text}`);

describe("一台机器有没有事", () => {
  it("温度写是哪个探头、十分钟平均多少，另写 CPU 自带的那个", () => {
    const hot = { nodeName: "vm-1", part: "other_temp", status: "warn", value: 91, unit: "celsius", device: "board_sensors", probe: "CPU Temperature", aboveOthers: 16, cpuTempC: 70 } as const;
    expect(said({ issues: [hot] })).toEqual(["warn 温度：温度偏高：CPU Temperature（board_sensors） 十分钟平均 91 °C，比别的节点高 16 °C；这台 CPU 自带的探头 70 °C"]);
    expect(said({ issues: [{ ...hot, probe: "", aboveOthers: null, cpuTempC: null }] })).toEqual(["warn 温度：温度偏高：board_sensors 十分钟平均 91 °C"]);
  });

  it("连接跟踪表快满、没在对时各写一样，已经是状态的那一样不写两遍", () => {
    const full = { tone: "crit", code: "conntrack" } as const, clock = { tone: "warn", code: "clock_unsynced" } as const;
    expect(said({ status: full, system: [full, clock] })).toEqual(["crit 连接跟踪表快满", "warn 系统时钟没在对时"]);
    expect(said({ status: { tone: "warn", code: "memory_tight" }, system: [clock] })).toEqual(["warn 内存吃紧", "warn 系统时钟没在对时"]);
  });

  it("几样都有时一样一句，要紧的先说；没有事是空的", () => {
    expect(said({
      status: { tone: "warn", code: "memory_tight" }, nic: { state: "dropped", tone: "warn", drops: 2 }, scripts: { own: 3, failed: 1, late: 0 },
      issues: [{ nodeName: "vm-1", part: "disk_await", status: "warn", value: 124, unit: "ms", device: "vda", probe: "", cpuTempC: null, aboveOthers: null }],
    })).toEqual(["warn 内存吃紧", "warn 磁盘：响应变慢：平均 124 毫秒（vda）", "warn 网卡：断过 2 次", "crit 脚本：1 个失败"]);
    expect(said({ scripts: { own: 3, failed: 0, late: 0 } })).toEqual([]);
  });
  it("磁盘有事时说得出是哪一块：数据盘点名，系统盘写用了多少，两块都有事时都写", () => {
    const volume = (over: Partial<NodeVolume>): NodeVolume => ({ ...volumes["node-2"].find((v) => v.mount === "/data") as NodeVolume, ...over });
    const system = { key: "disk" as const, value: 85.4, fill: 85.4, tone: "warn" as const, of: 1, free: 1, mount: "/", usual: null };
    const status = { tone: "warn" as const, code: "disk" };
    expect(said({ status, namedVolume: volume({}) })).toEqual(["warn 数据盘 /data 还剩 310 GiB，约 12 天后满"]);
    expect(said({ status, namedVolume: volume({ tone: "crit", leftPct: 1.26, outlook: { state: "never", days: null, fullAt: "" } }) })).toEqual(["crit 数据盘 /data 只剩 310 GiB（1.3%）"]);
    expect(said({ status, gauges: { items: [system], absent: [] }, namedVolume: volume({ role: "boot", mount: "/boot", usagePct: 93 }) })).toEqual(["warn 系统盘用到 85%", "warn /boot 用到 93%"]);
    expect(said({ status })).toEqual(["warn 磁盘"]); // 系统盘忙、文件数快用完：说不出是用量
    expect(said({ status: { tone: "warn", code: "memory_tight" }, namedVolume: volume({}) })).toEqual(["warn 内存吃紧", "warn 数据盘 /data 还剩 310 GiB，约 12 天后满"]);
  });
  it("没有声音的只说这一样；平时会关机的不上色", () => {
    expect(said({ state: "silent", silentSince: "2026-12-31T00:02:00Z", scripts: { own: 3, failed: 1, late: 0 } })).toEqual(["crit 18 分钟没有声音"]);
    expect(rowTroubles(row({ state: "off", silentSince: "2026-12-31T00:02:00Z" }), now, zh)[0].tone).toBe("");
  });
});

describe("每块盘那一格", () => {
  const s = zh.ui.infra.node.disks;
  const of = (name: keyof typeof volumes) => volumes[name] as NodeVolume[];
  it("大约什么时候满：在涨的写几天后与哪天，太远的只写到月，其余写明为什么没有", () => {
    const outlook = (state: NodeVolume["outlook"]["state"], days: number | null = null, fullAt = "") => outlookText({ ...of("node-1")[0], outlook: { state, days, fullAt } }, s);
    expect(outlook("days", 12.4, "2027-02-14")).toBe("约 12 天后（02-14）");
    expect(outlook("days", 0.3, "2027-02-02")).toBe("约 1 天后（02-02）");
    expect(outlook("days", 400, "2028-03-08")).toBe("2028-03 前后");
    expect([outlook("never"), outlook("insufficient_data"), outlook("after_jump"), outlook("already")]).toEqual(["没有在涨", "历史不到一周，说不准", "刚涨了一截，再看一天", "已经满了"]);
  });
  it("启动分区平时不占一格，快满了才写", () => {
    expect(shownVolumes(of("node-1")).map((v) => v.mount)).toEqual(["/"]);
    expect(shownVolumes(of("lvm")).map((v) => v.mount)).toEqual(["/", "/boot/efi"]);
    expect(shownVolumes(of("node-3")).map((v) => [v.mount, v.otherMounts])).toEqual([["/", []], ["/mnt/data", ["/srv/share/data"]]]);
  });
});
