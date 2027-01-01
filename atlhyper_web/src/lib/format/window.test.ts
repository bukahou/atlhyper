import { describe, expect, it } from "vitest";
import { lastWindowText } from "./window";

const w = { last: "最近 {span}", now: "现在的读数", m: "{n} 分钟", h: "{n} 小时", d: "{n} 天", hm: "{h} 小时 {m} 分钟" };

describe("lastWindowText", () => {
  it("按后端给的长度写：分钟、整小时（一天以内，与 SLO 的「最近 24 小时」同一种写法）、整天、小时加分钟", () => {
    expect(lastWindowText({ minutes: 5 }, w)).toBe("最近 5 分钟");
    expect(lastWindowText({ minutes: 60 }, w)).toBe("最近 1 小时");
    expect(lastWindowText({ minutes: 1440 }, w)).toBe("最近 24 小时");
    expect(lastWindowText({ minutes: 10080 }, w)).toBe("最近 7 天");
    expect(lastWindowText({ minutes: 90 }, w)).toBe("最近 1 小时 30 分钟");
  });
  it("0 分钟 = 一个时刻的读数", () => {
    expect(lastWindowText({ minutes: 0 }, w)).toBe("现在的读数");
  });
});
