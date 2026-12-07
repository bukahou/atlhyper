import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { beforeStartText, roundAxisText } from "./round";

const at = (h: number, m: number) => new Date(2026, 11, 7, h, m).toISOString();

describe("roundAxisText", () => {
  it("时间轴跨这一轮的几段：写出第几段到第几段与各段起止；还没恢复的写「起，还没恢复」", () => {
    const round = {
      firstEpisode: 2,
      lastEpisode: 3,
      segments: [
        { episode: 2, startedAt: at(11, 11), endedAt: at(11, 20) },
        { episode: 3, startedAt: at(11, 37), endedAt: null },
      ],
    };
    expect(roundAxisText(round, incidentsZh.chain)).toBe("时间轴是这一轮（第 2–3 段）：第 2 段 12-07 11:11–11:20 · 第 3 段 12-07 11:37 起，还没恢复");
    expect(roundAxisText(round, incidentsJa.chain)).toBe("時間軸はこの一連（第 2–3 区間）：第 2 区間 12-07 11:11–11:20 · 第 3 区間 12-07 11:37 から、まだ回復していません");
  });

  it("这一轮只有一段：写只看这一段", () => {
    const round = { firstEpisode: 8, lastEpisode: 8, segments: [{ episode: 8, startedAt: at(13, 30), endedAt: at(13, 36) }] };
    expect(roundAxisText(round, incidentsZh.chain)).toBe("时间轴只看这一轮（第 8 段）：第 8 段 12-07 13:30–13:36");
  });

  it("没复发过：不写", () => {
    expect(roundAxisText(null, incidentsZh.chain)).toBe("");
  });
});

describe("beforeStartText", () => {
  it("开始前多久：复发过的说「这一轮开始前」，没复发过的说「开始前」；开始之后的不写", () => {
    expect(beforeStartText(720, true, incidentsZh.chain, incidentsZh.duration)).toBe("这一轮开始前 12 分钟");
    expect(beforeStartText(300, false, incidentsZh.chain, incidentsZh.duration)).toBe("开始前 5 分钟");
    expect(beforeStartText(720, true, incidentsJa.chain, incidentsJa.duration)).toBe("この一連の開始 12 分前");
    expect(beforeStartText(undefined, true, incidentsZh.chain, incidentsZh.duration)).toBe("");
  });
});
