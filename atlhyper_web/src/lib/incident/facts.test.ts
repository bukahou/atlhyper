import { describe, expect, it } from "vitest";
import type { IncidentDetail } from "@/api/aiops";
import { zh } from "@/i18n/locales/zh";
import { shortDateTime } from "@/lib/format/time";
import { factsOf } from "./facts";

const now = new Date("2026-12-01T13:30:00Z");
const at = (iso: string) => shortDateTime(iso, now);
const incident = (x: Partial<IncidentDetail>) =>
  ({ startedAt: "2026-12-01T12:25:00Z", endedAt: null, activeSeconds: 1620, episodes: 1, state: "incident", clearing: null, endUnknown: false, impacted: [], impacts: [], ...x }) as unknown as IncidentDetail;
const times = (x: Partial<IncidentDetail>) => factsOf(incident(x), now, { names: zh.ui.what, copy: zh.ui.glance.facts, duration: zh.ui.incidents.duration, endUnknown: "{at} 起，不知道何时结束" }).times;

describe("标题下面那一行的起止与多久：照后端给的写", () => {
  it("还没好的不写结束", () => {
    expect(times({})).toEqual([`${at("2026-12-01T12:25:00Z")} 开始，还没好`, "已经 27 分钟"]);
  });
  it("好了的、正在确认的写起止与坏了多久", () => {
    const over = [`${at("2026-12-01T12:25:00Z")} 开始，${at("2026-12-01T12:52:00Z").slice(-5)} 好了`, "坏了 27 分钟"];
    expect(times({ state: "stable", endedAt: "2026-12-01T12:52:00Z" })).toEqual(over);
    expect(times({ endedAt: "2026-12-01T12:52:00Z", clearing: { since: "2026-12-01T12:52:00Z", confirmAt: "2026-12-01T13:02:00Z", remainingSeconds: 300 } })).toEqual(over);
  });
  it("中间好过又坏的写几次加起来多久；失联关闭的写不知道何时结束", () => {
    expect(times({ state: "stable", endedAt: "2026-12-01T12:52:00Z", episodes: 2, activeSeconds: 900 })[1]).toContain("15 分钟");
    expect(times({ state: "stable", endUnknown: true })).toEqual([`${at("2026-12-01T12:25:00Z")} 起，不知道何时结束`]);
  });
});
