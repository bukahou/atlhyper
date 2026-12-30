import { describe, expect, it } from "vitest";
import { zh } from "@/i18n/locales/zh";
import { absentLines, gaugeFigure, gaugeLines, gaugeSize, type NodeGauge } from "./gauge-text";

const s = zh.ui.infra.node.gauges;
const gauge = (over: Partial<NodeGauge>): NodeGauge => ({ key: "cpu", value: 62, fill: 62, tone: "ok", of: 8, free: 0, mount: "", usual: null, ...over });
const usual = (against: "learning" | "same" | "higher" | "lower", delta = 42) => ({ against, value: 20, delta, samples: 40, learnAfter: 100 });

describe("仪表上的字", () => {
  it("与平时比：高低由后端说，还在学的照实写学了几个点", () => {
    expect(gaugeLines(gauge({ usual: usual("higher") }), s)).toEqual(["比平时高 42，平时 20%"]);
    expect(gaugeLines(gauge({ usual: usual("lower", -11.4) }), s)).toEqual(["比平时低 11，平时 20%"]);
    expect(gaugeLines(gauge({ usual: usual("same") }), s)).toEqual(["和平时差不多"]);
    expect(gaugeLines(gauge({ usual: usual("learning") }), s)).toEqual(["还在学平时的样子（40 / 100）"]);
    expect(gaugeLines(gauge({}), s)).toEqual([]);
  });
  it("数与单位：网络按位，读写按字节；网卡用得很少时不写 0%", () => {
    expect(gaugeFigure(gauge({ key: "network", value: 6.3e6 }))).toEqual({ num: "50", unit: "Mb/s" });
    expect(gaugeFigure(gauge({ key: "diskIO", value: 0 }))).toEqual({ num: "0", unit: "B/s" });
    expect(gaugeLines(gauge({ key: "network", fill: 0.2 }), s)).toEqual(["占网卡的 <1%"]);
    expect(gaugeSize(gauge({ key: "network", of: 125e6 }), s)).toBe("1 Gb/s");
  });
  it("不知道网卡多快：只写数，不说占几成", () => {
    const g = gauge({ key: "network", fill: null, of: 0 });
    expect([gaugeLines(g, s), gaugeSize(g, s)]).toEqual([[], ""]);
  });
  it("取不到的：同一个原因的收成一句", () => {
    const lines = absentLines([{ key: "cpu", reason: "pending" }, { key: "network", reason: "pending" }, { key: "temp", reason: "unavailable" }], s, "、");
    expect(lines).toEqual(["CPU、网络：刚接上，还算不出来", "这台机器没有给：温度"]);
  });
});
