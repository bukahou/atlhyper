import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import { insightZh } from "@/i18n/locales/ui-insight-zh";
import { insightJa } from "@/i18n/locales/ui-insight-ja";
import { beforeStartText, recurRuleText, roundAxisText } from "./round";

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

describe("recurRuleText", () => {
  it("会另开的与一直并着的各一句；时长由后端给的门槛格式化", () => {
    expect(recurRuleText({ recurRule: "reopen", recurWithinSeconds: 3600, expected: null }, zhIncidentDetail, insightZh.span)).toBe(
      "恢复后稳定满 1 小时再出问题，会另开一起新事件；不到 1 小时算这一起的复发",
    );
    expect(recurRuleText({ recurRule: "same", recurWithinSeconds: 3600, expected: null }, zhIncidentDetail, insightZh.span)).toBe(
      "这起事件只到过警告：再出问题会一直记在这一起；升级到「事件中」之后才按 1 小时另开",
    );
    const planned = (kind: "window" | "rollout") => recurRuleText({ recurRule: "expected", recurWithinSeconds: 3600, expected: { kind } }, zhIncidentDetail, insightZh.span);
    expect(planned("rollout")).toBe("确认恢复就关闭，不另外观察；之后再出问题会另开一起新事件");
    expect(planned("window")).toBe("恢复后到时段结束就关闭，不另外观察；之后再出问题会另开一起新事件");
    expect(recurRuleText({ recurRule: "reopen", recurWithinSeconds: 1800, expected: null }, zhIncidentDetail, insightZh.span)).toBe(
      "恢复后稳定满 30 分钟再出问题，会另开一起新事件；不到 30 分钟算这一起的复发",
    );
    expect(recurRuleText({ recurRule: "same", recurWithinSeconds: 3600, expected: null }, jaIncidentDetail, insightJa.span)).toBe(
      "このインシデントは警告止まりです。再び問題が起きてもこのインシデントに記録し続けます。「インシデント中」に上がってからは 1 時間で区切って別のインシデントにします",
    );
  });
});
