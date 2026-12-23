import { describe, expect, it } from "vitest";
import { getTranslations } from "./index";
import { LANGUAGES, resolveLanguage } from "./language-preference";

describe("resolveLanguage", () => {
  it("手动选过的语言优先于浏览器语言", () => {
    for (const chosen of LANGUAGES) for (const browser of ["zh-CN", "ja-JP", "en-US"]) expect(resolveLanguage(chosen, browser)).toBe(chosen);
  });

  it("没选过时按浏览器：中文用中文、日文用日文，其余用英文", () => {
    expect(resolveLanguage(null, "zh-CN")).toBe("zh");
    expect(resolveLanguage(null, "zh-Hant-TW")).toBe("zh");
    expect(resolveLanguage(null, "ja")).toBe("ja");
    expect(resolveLanguage(null, "JA-jp")).toBe("ja");
    expect(resolveLanguage(null, "en-US")).toBe("en");
    expect(resolveLanguage(null, "fr-FR")).toBe("en");
    expect(resolveLanguage(null, "")).toBe("en");
  });

  it("存着不认识的值时当作没选过", () => {
    expect(resolveLanguage("fr", "ja-JP")).toBe("ja");
    expect(resolveLanguage("undefined", "zh-CN")).toBe("zh");
  });
});

it("每种能选的语言都有自己的一套文案", () => {
  expect(new Set(LANGUAGES.map(getTranslations)).size).toBe(LANGUAGES.length);
});
