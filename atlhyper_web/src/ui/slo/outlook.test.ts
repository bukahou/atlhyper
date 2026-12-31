import { describe, expect, it } from "vitest";
import { sloEn } from "@/i18n/locales/ui-slo-en";
import { sloZh } from "@/i18n/locales/ui-slo-zh";
import { zh } from "@/i18n/locales/zh";
import type { DomainSLOV2 } from "@/types/slo";
import { outlookText } from "./outlook";
import { splitQuiet } from "./quiet";

const units = zh.ui.incidents.chain.delay;
const entry = (outlook: Partial<DomainSLOV2["outlook"]>, rest: Partial<DomainSLOV2> = {}) =>
  ({ target: { windowDays: 7 }, targetSummary: { totalRequests: 41 }, partialData: null, probe: null, outlook: { left: 0, over: 0, seconds: 0, tone: "ok", ...outlook }, ...rest }) as DomainSLOV2;
const say = (o: Partial<DomainSLOV2["outlook"]>, rest?: Partial<DomainSLOV2>) => outlookText(entry(o, rest), sloZh, units);

describe("照现在的速度多久用完那一句", () => {
  it("没在烧、会用完、已经用完、没有请求各说各的", () => {
    expect(say({ code: "lasts", left: 1234 })).toBe("还能错 1,234 次。照现在的速度，7 天内用不完。");
    expect(say({ code: "exhausts", left: 6, seconds: 11520 })).toBe("还能错 6 次。照现在的速度，3 小时 12 分钟后用完。");
    expect(say({ code: "exhausted", over: 5 })).toBe("已经用完了，比允许的多错了 5 次。");
    expect(say({ code: "no_requests" })).toBe("最近 7 天没有请求，说不上达没达标。");
  });
  it("按 30 天、90 天判时能差出好几天：两天以上写天", () => {
    expect(say({ code: "exhausts", left: 6, seconds: 12.4 * 86400 })).toBe("还能错 6 次。照现在的速度，12 天后用完。");
  });
  it("刚好用完时没有多错，不写「多错了 0 次」", () => {
    expect(say({ code: "exhausted", over: 0 })).toBe("已经用完了，再错一次就没达标。");
  });
  it("请求太少写一共几个，数据太少写才多久", () => {
    expect(say({ code: "no_room" })).toContain("41 个");
    expect(say({ code: "too_early" }, { partialData: { spanSeconds: 600, enough: false } })).toBe("数据还太少（才 10 分钟），先不下结论。");
  });
  it("后端给的每一种都有话说，填完不剩占位", () => {
    for (const code of ["lasts", "exhausts", "exhausted", "no_room", "pace_unknown", "too_early", "no_requests", "not_collected"] as const) {
      for (const t of [sloZh, sloEn]) expect(outlookText(entry({ code, left: 2, over: 1, seconds: 3600 }), t, units)).not.toMatch(/[{}]|undefined/);
    }
  });
});

describe("splitQuiet", () => {
  it("只收起没有请求、也没有探测的；只有探测的、这一次没读到的照常列", () => {
    const probe = { host: "a.example.com" } as DomainSLOV2["probe"];
    const probed = entry({ code: "no_requests" }, { probe });
    const unread = entry({ code: "not_collected" });
    const idle = entry({ code: "no_requests" });
    expect(splitQuiet([probed, idle, unread])).toEqual({ busy: [probed, unread], quiet: [idle] });
  });
});
