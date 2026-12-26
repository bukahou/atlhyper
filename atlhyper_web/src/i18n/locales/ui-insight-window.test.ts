import { describe, expect, it } from "vitest";
import { insightEn } from "./ui-insight-en";
import { insightJa } from "./ui-insight-ja";
import { insightZh } from "./ui-insight-zh";

// 跟顶栏时间的几页（日志、链路、服务、依赖图、错误）：句子说的那段时间由后端给（{span}），模板里不能写死「最近 5 / 15 分钟」
const windowed = [
  "logs.none", "logs.ok", "logs.errors",
  "traces.none", "traces.ok", "traces.errors",
  "services.none", "map.none",
  "errors.none", "errors.some",
] as const;

const fixedWindow = /最近\s*\d+\s*分钟|直近|\d+\s*分間|这段时间|この期間|last \d+ min|this period/;

describe("跟顶栏时间的结论句", () => {
  for (const [lang, codes] of [["中文", insightZh.codes], ["日文", insightJa.codes], ["英文", insightEn.codes]] as const) {
    it(`${lang}：带 {span}，不写死时间窗`, () => {
      const bad = windowed.filter((c) => !codes[c].includes("{span}") || fixedWindow.test(codes[c]));
      expect(bad).toEqual([]);
    });
  }
  it("时间窗长度的写法三种语言都有", () => {
    expect(Object.keys(insightZh.span).sort()).toEqual(["days", "hours", "minutes"]);
    expect(Object.keys(insightJa.span).sort()).toEqual(["days", "hours", "minutes"]);
    expect(Object.keys(insightEn.span).sort()).toEqual(["days", "hours", "minutes"]);
  });
});

// 时间窗写成「6 小时」「6 時間」插进句子：后面紧跟中日文时不再隔空格（否则读成「这 6 小时 有」）
describe("{span} 后面紧跟中日文", () => {
  for (const [lang, codes] of [["中文", insightZh.codes], ["日文", insightJa.codes]] as const) {
    it(`${lang}：{span} 与后面的中日文之间没有空格`, () => {
      const bad = Object.entries(codes).filter(([, text]) => /\{span\} [぀-ヿ一-鿿]/.test(text)).map(([code]) => code);
      expect(bad).toEqual([]);
    });
  }
});

// 简报里成员重启那一句：累计次数是这些 Pod 起来以来的总数，⛔ 不写成「近 {span}内累计重启 N 次」那样读成窗口内的次数
describe("简报成员重启那一句", () => {
  it("中文、日文都写明是起来以来的次数", () => {
    expect(insightZh.codes["brief.incident_restarts"]).toBe("成员 Pod 里有 {pods} 个在近 {span}内重启过（这些 Pod 起来以来共重启 {count} 次）。");
    expect(insightJa.codes["brief.incident_restarts"]).toBe("メンバー Pod のうち {pods} 個が直近 {span}以内に再起動しています（これらの Pod の起動以来の再起動は計 {count} 回）。");
  });
});
