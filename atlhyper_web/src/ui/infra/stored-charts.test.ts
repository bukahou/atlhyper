import { describe, expect, it } from "vitest";
import type { StoredHistory, StoredPoint } from "@/types/node-metrics";
import { storedCharts } from "./stored-charts";

const at = (value: number): StoredPoint[] => [{ timestamp: "2030-01-01T00:00:00Z", value, min: value - 1, max: value + 1 }];
const history = (more: Partial<StoredHistory>): StoredHistory => ({ start: "", end: "", stepSeconds: 86400, data: {}, mounts: [], disks: [], ...more });
const shape = (h: StoredHistory) => storedCharts(h).map((c) => [c.id, c.name, c.lines.map((l) => `${l.key}=${l.cells[0].v}`).join(" ")]);

describe("90 天、1 年：机器的图画哪几张", () => {
  it("存着的几样各一张；内存压力、CPU 拆开的几层没有存，不出现", () => {
    const data = { cpu: at(10), memory: at(20), load: at(3), temp: at(50), tempMax: at(60), network: at(9), netRx: at(5), netTx: at(4) };
    expect(shape(history({ data }))).toEqual([["cpu", "", "cpu=10"], ["memory", "", "memory=20"], ["network", "", "netRx=5 netTx=4"], ["temp", "", "temp=50"], ["load", "", "load=3"]]);
  });

  it("几块盘、几个分区各画各的，写上名字；分区另写一共多大", () => {
    const charts = storedCharts(history({
      data: { diskIO: at(3), diskRead: at(1), diskWrite: at(2), disk: at(30) },
      disks: [{ device: "nvme0n1", primary: true, read: at(1), write: at(2) }, { device: "sda", primary: false, read: at(5), write: at(6) }],
      mounts: [{ mount: "/", device: "/dev/nvme0n1p2", totalBytes: 100, used: at(30) }, { mount: "/data", device: "/dev/sda1", totalBytes: 200, used: at(70) }],
    }));
    expect(charts.map((c) => [c.kind, c.name, c.totalBytes, c.lines.map((l) => l.cells[0].v)])).toEqual([["diskIO", "nvme0n1", undefined, [1, 2]], ["diskIO", "sda", undefined, [5, 6]], ["mount", "/", 100, [30]], ["mount", "/data", 200, [70]]]);
    expect(new Set(charts.map((c) => c.id)).size).toBe(4);
  });

  it("没有数的那几样不占一格", () => {
    expect(shape(history({ data: { cpu: at(1), temp: [] }, disks: [{ device: "sr0", primary: false, read: [], write: [] }], mounts: [{ mount: "/", device: "x", totalBytes: 0, used: [] }] }))).toEqual([["cpu", "", "cpu=1"]]);
  });
});
