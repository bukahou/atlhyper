import { describe, expect, it } from "vitest";
import { en } from "@/i18n/locales/en";
import { ja } from "@/i18n/locales/ja";
import { zh } from "@/i18n/locales/zh";
import { reasonTextsOf } from "@/ui/incidents/reason-texts";
import samples from "./testdata/what-happened.json";
import { sayWhat, type IncidentWhat } from "./what";

const LOCALES = { zh, ja, en };
const texts = (t: typeof zh) => ({ copy: t.ui.what, reasons: reasonTextsOf(t), signals: t.aiops.detail.signalName as Record<string, string>, conditionValue: (v: number) => `${v} ms` });

describe("出了什么事：页面与通知说的是同一句", () => {
  for (const sample of samples) {
    for (const [lang, t] of Object.entries(LOCALES)) {
      it(`${sample.name} · ${lang}`, () => {
        const notice = sample.notice[lang as keyof typeof sample.notice];
        const said = sayWhat(sample.what as IncidentWhat | null, "checkout", false, texts(t as typeof zh));
        expect(said.title).toContain("checkout");
        if (sample.what) expect(said.clauses.length).toBeGreaterThan(0);
        // 页面上的每一段都能在通知的那一句里原样找到：字、数、位数都一样
        for (const clause of said.clauses) expect(notice.toLowerCase()).toContain(clause.replace(" · ", lang === "zh" ? "（" : lang === "ja" ? "（" : " (").toLowerCase());
      });
    }
  }
});

describe("标题", () => {
  const by = (name: string) => samples.find((s) => s.name.includes(name))!.what as IncidentWhat;
  it("还没好的说「在失败」，好了的不说", () => {
    expect(sayWhat(by("01 "), "checkout", true, texts(zh)).title).toBe("checkout 有 40% 的请求在失败");
    const past = sayWhat(by("01 "), "checkout", false, texts(zh));
    expect(past.title).toBe("checkout 有 40% 的请求失败");
    expect(past.notes).toEqual(["平时 0.12%"]);
  });
  it("变慢的带上平时多少，主要是哪个接口另写", () => {
    const said = sayWhat(by("04 "), "checkout", false, texts(zh));
    expect(said.title).toBe("checkout 变慢：P95 1.17 秒，平时最多 44 毫秒");
    expect(said.notes).toEqual(["主要是接口 GET /cart：现在 1.89 秒，平时 210 毫秒"]);
  });
  it("容器出问题的写断了几个副本", () => {
    expect(sayWhat(by("13 "), "checkout", false, texts(zh)).title).toBe("checkout 容器反复被终止，2 个副本全断了");
  });
  it("什么都没记下的旧事件不编", () => {
    expect(sayWhat(null, "checkout", false, texts(zh)).title).toBe("checkout 出了问题");
  });
});
