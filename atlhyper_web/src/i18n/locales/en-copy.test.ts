/**
 * 英文文案与中文对得上：键相同、参数相同、没有漏翻的中文；单复数、引号、省略号写法一致。
 */
import { describe, expect, it } from "vitest";
import { podReasonsEn, podReasonsZh } from "./pod-reasons";
import { copyLeaves, copyParams } from "./copy-leaves";
import { en } from "./en";
import { zh } from "./zh";

const enLeaves = copyLeaves({ ...en, podReasons: podReasonsEn });
const zhLeaves = copyLeaves({ ...zh, podReasons: podReasonsZh });

function bad(test: (text: string, key: string) => boolean): string[] {
  return [...enLeaves].filter(([key, text]) => test(text, key)).map(([key, text]) => `${key}: ${text}`);
}

describe("英文文案", () => {
  // 少一条的编译不过；多一条、或在 Record<string, …> 里少一条的靠这里
  it("键与中文一样", () => {
    expect([...enLeaves.keys()].filter((k) => !zhLeaves.has(k))).toEqual([]);
    expect([...zhLeaves.keys()].filter((k) => !enLeaves.has(k))).toEqual([]);
  });

  it("同一个键下参数与中文相同", () => {
    // 单位（天、轮）中文不分单复数，英文要看数：只有这种允许多一个 n
    const wanted = (key: string) => copyParams((zhLeaves.get(key) ?? "") + (/Unit$/.test(key) ? "{n}" : ""));
    const mismatched = [...enLeaves].filter(([key, text]) => copyParams(text) !== copyParams(zhLeaves.get(key) ?? "") && copyParams(text) !== wanted(key)).map(([key, text]) => `${key}: en{${copyParams(text)}} zh{${copyParams(zhLeaves.get(key) ?? "")}}`);
    expect(mismatched).toEqual([]);
  });

  it("没有漏翻的中文，也没有中文标点", () => {
    const nativeName = /^ui\.ai\.writing\.names\./; // 语言自己的名字，各写各的
    expect(bad((text, key) => !nativeName.test(key) && /[　-〿぀-ヿ㐀-䶿一-鿿＀-￯]/.test(text))).toEqual([]);
  });

  it("中文有字的地方英文也有字", () => {
    // 量词（次、条、种、起、个）英文不写；连接用的标点另算
    const optional = /[uU]nit|\.join\./;
    expect([...enLeaves].filter(([key, text]) => text === "" && zhLeaves.get(key) !== "" && !optional.test(key)).map(([key]) => key)).toEqual([]);
  });

  it("引号、撇号、省略号用排版字符（“ ” ’ …），不用直的", () => {
    expect(bad((text) => /["']|\.\.\.(?!\w)/.test(text))).toEqual([]);
  });

  it("单复数写成「{n|Pod|Pods}」，不写 Pod(s)；数字后面紧跟的复数名词要能变单数", () => {
    // 恒大于一的、与单位连用的不用变
    const counted = /\{(?:n|count|total|others|pods|nodes|services|spans|calls|kinds|requests|restarts|days)\} (?:more |other |failed |ongoing |public )?(Pods|nodes|services|incidents|errors|logs|calls|requests|restarts|times|replicas|containers|domains|spans|frames|commits|plans|changes|goroutines|members|objects)\b/;
    const alwaysMany = new Set([
      "ui.incidents.coGroup.head", // 一组至少两起
      "ui.incidents.coGroup.replicas.head",
      "ui.incidents.coGroup.release.head",
      "ui.errors.detail.now.many", // 一回的另有 once
      "ui.errors.detail.now.manyAtLeast",
      "ui.errors.detail.now.at.even_pods",
      "ui.errors.detail.now.at.several_pods",
      "ui.services.detail.releases.verdictFewSamples", // 门槛，配置里恒大于一
      "ui.services.detail.releases.verdictFewAfterSwitch",
      "ui.logs.list.capped",
      "ui.incidents.plans.minSamples",
      "ui.platform.words.platform.network.broken_more", // 一台的另有 broken
    ]);
    // 归成一组的至少两起
    const grouped = /^ui\.notify\.titles\.cogroup_/;
    expect(bad((text, key) => /\(s\)|\(es\)/.test(text) || (counted.test(text) && !alwaysMany.has(key) && !grouped.test(key)))).toEqual([]);
  });
});
