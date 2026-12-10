/**
 * 新界面文案的中日一致性：同一个键下两种语言的「{占位}」必须是同一组，
 * 否则某种语言下参数填不进去（页面上露出原样的 {name}），或填了却没写出来。
 */
import { describe, expect, it } from "vitest";
import { uiJa } from "./ui-ja";
import { uiZh } from "./ui-zh";

type Tree = { [key: string]: unknown };

/** 文案树里每个字符串叶子：路径 → 文字 */
function leaves(tree: unknown, prefix = "", out = new Map<string, string>()): Map<string, string> {
  if (typeof tree === "string") {
    out.set(prefix, tree);
  } else if (tree && typeof tree === "object") {
    for (const [key, value] of Object.entries(tree as Tree)) leaves(value, prefix ? `${prefix}.${key}` : key, out);
  }
  return out;
}

function placeholders(text: string): string {
  return [...new Set([...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1]))].sort().join(",");
}

describe("新界面文案", () => {
  const zh = leaves(uiZh);
  const ja = leaves(uiJa);

  it("中日两份的键一样", () => {
    expect([...ja.keys()].filter((k) => !zh.has(k))).toEqual([]);
    expect([...zh.keys()].filter((k) => !ja.has(k))).toEqual([]);
  });

  it("同一个键下中日的占位相同", () => {
    const mismatched = [...zh.entries()]
      .filter(([key, text]) => ja.has(key) && placeholders(text) !== placeholders(ja.get(key)!))
      .map(([key, text]) => `${key}: zh{${placeholders(text)}} ja{${placeholders(ja.get(key)!)}}`);
    expect(mismatched).toEqual([]);
  });

  it("日文里没有漏翻的中文（含简体专用字的句子）", () => {
    // 简体专用字（日文写作 這・們・個・過・還・讓・說・時・間・擊・請・應・該・現・發・問題・處 等，或根本不用）：出现在日文文案里基本就是漏翻
    const simplifiedOnly = /[这们么个过还没让说时间击请应该现发问题处吗呢]/;
    const suspicious = [...ja.entries()].filter(([, text]) => simplifiedOnly.test(text)).map(([key, text]) => `${key}: ${text}`);
    expect(suspicious).toEqual([]);
  });
});

describe("指向页面别处的说法", () => {
  it("证据栏提到调查卡时不写方向（调查卡的位置随布局变），改由链接带过去", () => {
    const zh = uiZh.incidents.evidence;
    const ja = uiJa.incidents.evidence;
    for (const text of [zh.investigationHeld, ja.investigationHeld]) expect(text).not.toMatch(/上面|下面|上の|下の/);
    expect(zh.investigationLink).toBeTruthy();
    expect(ja.investigationLink).toBeTruthy();
  });
});
