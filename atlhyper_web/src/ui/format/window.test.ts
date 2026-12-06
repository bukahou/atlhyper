import { describe, expect, it } from "vitest";
import { minutesBetween, windowText } from "./window";

const w = { last: "最近 {span}", now: "现在的读数", m: "{n} 分钟", h: "{n} 小时", d: "{n} 天", hm: "{h} 小时 {m} 分钟" };

describe("windowText", () => {
  it("按后端给的长度写：分钟、整小时（一天以内，与 SLO 的「最近 24 小时」同一种写法）、整天、小时加分钟", () => {
    expect(windowText({ minutes: 5 }, w)).toBe("最近 5 分钟");
    expect(windowText({ minutes: 60 }, w)).toBe("最近 1 小时");
    expect(windowText({ minutes: 1440 }, w)).toBe("最近 24 小时");
    expect(windowText({ minutes: 10080 }, w)).toBe("最近 7 天");
    expect(windowText({ minutes: 90 }, w)).toBe("最近 1 小时 30 分钟");
  });
  it("0 分钟 = 一个时刻的读数", () => {
    expect(windowText({ minutes: 0 }, w)).toBe("现在的读数");
  });
  it("只有起止时（后端给的 from / to）换成分钟", () => {
    expect(minutesBetween("2026-01-01T00:00:00Z", "2026-01-01T01:00:00Z")).toBe(60);
  });
});
