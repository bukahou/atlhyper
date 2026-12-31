/**
 * 英文文案按词表来：同一个中文词在各处译法一致，不用词表里说了不用的叫法。
 */
import { describe, expect, it } from "vitest";
import { GLOSSARY, SPELLING_AVOID } from "./glossary";
import { copyLeaves } from "./locales/copy-leaves";
import { en } from "./locales/en";
import { zh } from "./locales/zh";

const enLeaves = copyLeaves(en);
const zhLeaves = copyLeaves(zh);

const escaped = (word: string) => word.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
/** 按整词比对，单复数与 -ed / -ing 都算 */
const mentions = (text: string, word: string) => new RegExp(`(?<![A-Za-z])${escaped(word)}`, "i").test(text);
const usesWord = (text: string, word: string) => new RegExp(`(?<![A-Za-z/._-])${escaped(word)}(?![A-Za-z/_-])`).test(text);

/** 中文用了这个词、英文换了说法也不会读错的句子（键 → 哪个词） */
const REPHRASED: Record<string, string[]> = {
  "ui.insight.codes.node.hardware": ["节点"], // 那一页说的就是这个节点
};

describe("中英词表", () => {
  it("没有重复的词条", () => {
    const seen = GLOSSARY.map((g) => g.zh);
    expect(seen.filter((x, i) => seen.indexOf(x) !== i)).toEqual([]);
  });

  it("中文里有这个词，英文里就是词表那个译法", () => {
    const wrong: string[] = [];
    for (const term of GLOSSARY.filter((g) => g.strict)) {
      for (const [key, text] of enLeaves) {
        const source = (term.except ?? []).reduce((s, word) => s.replaceAll(word, ""), zhLeaves.get(key) ?? "");
        if (!source.includes(term.zh) || REPHRASED[key]?.includes(term.zh)) continue;
        if (![term.en, ...(term.also ?? [])].some((word) => mentions(text, word))) wrong.push(`${term.zh} → ${term.en} | ${key}: ${text}`);
      }
    }
    expect(wrong).toEqual([]);
  });

  it("不用词表里说了不用的叫法", () => {
    const wrong: string[] = [];
    for (const [key, text] of enLeaves) {
      // 参数名与代码（proposals[0].change、安装包的设置 agent.diskHealth.enabled 这类）不算文字；单复数的两个词算
      const prose = text.replace(/\{\w+\|([^{}|]*)\|([^{}|]*)\}/g, "$1 $2").replace(/\w+\[[^\]]*\]\S*/g, "").replace(/\b\w+(?:\.\w+){2,}\b/g, "").replace(/\{\w+\}/g, "");
      for (const term of GLOSSARY) for (const word of term.avoid ?? []) if (new RegExp(`(?<![\\w.])${escaped(word)}`, "i").test(prose)) wrong.push(`${word} → ${term.en} | ${key}: ${text}`);
      for (const word of SPELLING_AVOID) if (usesWord(prose, word)) wrong.push(`${word} | ${key}: ${text}`);
    }
    expect(wrong).toEqual([]);
  });
});
