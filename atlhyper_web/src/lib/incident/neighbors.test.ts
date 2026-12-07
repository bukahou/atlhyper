import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { neighborLines, followedByText } from "./neighbors";

const now = new Date(2026, 11, 7, 18, 0);
const at = (h: number, m: number) => new Date(2026, 11, 7, h, m).toISOString();
const dur = incidentsZh.duration;

describe("neighborLines", () => {
  it("接在前一起后面：写前一起的起止与稳定了多久；后面另开了一起：写稳定了多久与后一起的开始", () => {
    const lines = neighborLines(
      { previous: { id: "inc-1", startedAt: at(7, 3), endedAt: at(7, 10), gapSeconds: 4 * 3600 + 60 }, next: { id: "inc-3", startedAt: at(16, 0), endedAt: null, gapSeconds: 2 * 3600 } },
      zhIncidentDetail, dur, now,
    );
    expect(lines.previous).toEqual({ id: "inc-1", text: "同一对象的上一起在这一起开始前 4 小时 1 分钟恢复（12-07 07:03 开始，12-07 07:10 恢复）；恢复后稳定够久又出问题，另开了这一起" });
    expect(lines.next).toEqual({ id: "inc-3", text: "这一起恢复后稳定了 2 小时又出问题，另开了一起（12-07 16:00 开始），这一起到此结束" });
  });

  it("不知道稳定了多久时不编数；没有前后一起时为空", () => {
    const lines = neighborLines({ previous: { id: "inc-1", startedAt: at(7, 3), endedAt: null, gapSeconds: null }, next: null }, jaIncidentDetail, dur, now);
    expect(lines.previous?.text).toContain("12-07 07:03");
    expect(lines.previous?.text).not.toContain("{");
    expect(lines.next).toBeNull();
    expect(neighborLines({ previous: null, next: null }, zhIncidentDetail, dur, now)).toEqual({ previous: null, next: null });
  });
});

describe("followedByText", () => {
  it("恢复后稳定了多久、门槛多长，按后端给的秒数写", () => {
    expect(followedByText({ stableSeconds: 4 * 3600, recurWithinSeconds: 3600 }, zhIncidentDetail, dur)).toBe(
      "恢复后稳定了 4 小时又出问题（稳定超过 1 小时算新的一起），另开了一起，这一起到此结束",
    );
    expect(followedByText({ stableSeconds: 4 * 3600, recurWithinSeconds: 3600 }, jaIncidentDetail, incidentsJa.duration)).toContain("4 時間安定してから");
    expect(followedByText({ stableSeconds: 4 * 3600, recurWithinSeconds: 3600 }, jaIncidentDetail, incidentsJa.duration)).toContain("1 時間以上");
  });
});
