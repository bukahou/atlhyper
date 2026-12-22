import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { skippedNoteText } from "./postmortem-skip";

const span = { minutes: "{n} 分钟", hours: "{n} 小时", days: "{n} 天" };

describe("skippedNoteText", () => {
  it("AtlHyper 自己标的按原因码写（门槛由后端给），人标的与不认识的原因照原来那一句", () => {
    const auto = { autoSkipped: { reason: "short_self_recovered" as const, limitSeconds: 300 } };
    expect(skippedNoteText(auto, incidentsZh.postmortem, span)).toBe("很快自己恢复了，AtlHyper 标了这次不需要复盘：累计异常不到 5 分钟、没人认领、没执行过方案。仍可以起草。");
    expect(skippedNoteText(auto, incidentsJa.postmortem, { minutes: "{n} 分", hours: "{n} 時間", days: "{n} 日" })).toContain("5 分");
    const grouped = { autoSkipped: { reason: "cogroup_representative" as const, limitSeconds: 0 } };
    expect(skippedNoteText(grouped, incidentsZh.postmortem, span)).toBe("复盘在同一组的代表那一起，AtlHyper 标了这一起不需要单独复盘。仍可以起草。");
    expect(skippedNoteText(grouped, incidentsJa.postmortem, span)).toContain("代表");
    const planned = { autoSkipped: { reason: "expected" as const, limitSeconds: 0 } };
    expect(skippedNoteText(planned, incidentsZh.postmortem, span)).toBe("计划内的中断，不需要复盘。仍可以起草。");
    expect(skippedNoteText(planned, incidentsJa.postmortem, span)).toContain("計画内の中断");
    expect(skippedNoteText({ autoSkipped: null }, incidentsZh.postmortem, span)).toBe(incidentsZh.postmortem.skippedNote);
    expect(skippedNoteText({ autoSkipped: { reason: "other" as never, limitSeconds: 1 } }, incidentsZh.postmortem, span)).toBe(incidentsZh.postmortem.skippedNote);
  });
});
